package form

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"orch/internal/config"
	"orch/internal/goal"
	"orch/internal/task"
)

var (
	everies = []Opt{{"Every day", "1", "One session a day."}, {"Every 2 days", "2", "One session every second day."},
		{"Every 3 days", "3", "One session every third day."}, {"Every week", "7", "One session a week, on today's weekday."}}
	planNow = []Opt{{"Yes", "yes", "Start the first session now: Claude reads the book and shows you the plan of parts."},
		{"No", "no", "Wait for the first scheduled session."}}
)

// GoalForm is the form for a new book goal.
type GoalForm struct {
	Vals  map[string]string
	model *Form // the model and effort rows are the task form's own
	start map[string]string
}

// Goal is what the form makes.
type Goal struct {
	Dir, PDF, Title, At, Model, Effort, Notes string
	Every                                     int
	PlanNow                                   bool
}

func NewGoal(cfg config.Config) *GoalForm {
	modelCfg := config.Config{Models: cfg.Models, AllowBypassPermissions: cfg.AllowBypassPermissions}
	f := &GoalForm{model: New(modelCfg, task.Task{}, nil)}
	f.Vals = f.model.Vals
	f.Vals["every"], f.Vals["at"], f.Vals["plan"] = "1", "08:00", "yes"
	f.start = map[string]string{}
	for k, v := range f.Vals {
		f.start[k] = v
	}
	return f
}

func (f *GoalForm) Fields() []Field {
	out := []Field{
		{ID: "title", Label: "Title", Kind: Text, Placeholder: "Clean Code", Hint: "The name of the goal and of its task."},
		{ID: "dir", Label: "Folder", Kind: Text, Placeholder: "~/goals/clean-code",
			Hint: "Every note, quiz and score of this book is saved here as Markdown."},
		{ID: "pdf", Label: "Book PDF", Kind: Text, Placeholder: "~/Downloads/clean-code.pdf",
			Hint: "It is copied into the folder as book.pdf."},
		{ID: "notes", Label: "Instructions", Kind: Area,
			Placeholder: "Optional. For example: I know SQL well, skip chapter 1. Focus on replication. Use Go in examples.",
			Hint:        "Tells the tutor how to plan and teach. Saved in GOAL.md under Notes for the tutor; you can change it there later."},
		{ID: "every", Label: "Sessions", Kind: Choice, Opts: everies},
		{ID: "at", Label: "Time", Kind: Text, Placeholder: "08:00", Hint: "When the session starts, hh:mm."},
	}
	for _, fl := range f.model.Fields() {
		switch fl.ID {
		case "model_family", "model", "model_custom", "effort":
			out = append(out, fl)
		}
	}
	return append(out, Field{ID: "plan", Label: "Plan now", Kind: Choice, Opts: planNow})
}

func (f *GoalForm) Val(id string) string         { return f.Vals[id] }
func (f *GoalForm) Selected(fl Field) (int, Opt) { return f.model.Selected(fl) }
func (f *GoalForm) Set(id, val string)           { f.model.Set(id, val) } // also sets Vals: they are shared
func (f *GoalForm) Do(id string) string          { return id }
func (f *GoalForm) text(id string) string        { return strings.TrimSpace(f.Vals[id]) }
func (f *GoalForm) path(id string) string        { return config.ExpandHome(f.text(id)) }
func (f *GoalForm) hasBook() bool                { return isFile(filepath.Join(f.path("dir"), "book.pdf")) }
func isFile(p string) bool                       { st, err := os.Stat(p); return err == nil && !st.IsDir() }
func (f *GoalForm) every() int                   { n, _ := strconv.Atoi(f.Vals["every"]); return n }
func (f *GoalForm) schedule() (string, error) {
	return goal.Schedule(f.every(), f.text("at"), time.Now())
}
func (f *GoalForm) model0() (model, effort string) { t := f.model.Build(); return t.Model, t.Effort }
func (f *GoalForm) Step(fl Field, d int) {
	if fl.ID == "model_family" || fl.ID == "model" || fl.ID == "effort" {
		f.model.Step(fl, d)
		return
	}
	i, _ := f.Selected(fl)
	f.Set(fl.ID, fl.Opts[(i+d+len(fl.Opts))%len(fl.Opts)].Value)
}

// HintFor checks the folder and the PDF on disk as you type.
func (f *GoalForm) HintFor(fl Field) string {
	switch {
	case fl.ID == "dir" && f.text("dir") != "":
		st, err := os.Stat(f.path("dir"))
		switch {
		case err == nil && !st.IsDir():
			return "✗ This is a file, not a folder."
		case err == nil && f.hasBook():
			return "✓ The folder has a book.pdf. It is kept, and so is GOAL.md."
		case err == nil:
			return "✓ Folder found. The PDF is copied into it."
		}
		return "The folder is made when you save."
	case fl.ID == "pdf" && f.text("pdf") != "":
		if !isFile(f.path("pdf")) {
			return "✗ No file here."
		}
		if !strings.EqualFold(filepath.Ext(f.text("pdf")), ".pdf") {
			return "▲ This file does not end in .pdf."
		}
		return "✓ File found."
	case fl.ID == "pdf" && f.hasBook():
		return "✓ Not needed: the folder has a book.pdf."
	case fl.ID == "at":
		if s, err := f.schedule(); err == nil {
			return "Sessions run " + goal.Describe(s) + "."
		}
	}
	if fl.Hint != "" {
		return fl.Hint
	}
	return f.model.HintFor(fl)
}

func (f *GoalForm) Check() error {
	switch {
	case f.text("title") == "":
		return problem("title", "the title is empty")
	case f.text("dir") == "":
		return problem("dir", "pick a folder for the goal")
	case !f.hasBook() && f.text("pdf") == "":
		return problem("pdf", "give the book's PDF")
	case !f.hasBook() && !isFile(f.path("pdf")):
		return problem("pdf", "there is no file at %s", f.text("pdf"))
	case f.Vals["model"] == other && strings.TrimSpace(f.Vals["model_custom"]) == "":
		return problem("model_custom", "type a model name, or pick another model")
	}
	if st, err := os.Stat(f.path("dir")); err == nil && !st.IsDir() {
		return problem("dir", "%s is a file, not a folder", f.text("dir"))
	}
	if _, err := f.schedule(); err != nil {
		return problem("at", "%s", strings.TrimPrefix(err.Error(), "--at "))
	}
	return nil
}

func (f *GoalForm) Dirty() bool {
	for k, v := range f.Vals {
		if f.start[k] != v {
			return true
		}
	}
	return false
}

// Build is the goal to make. Call Check first.
func (f *GoalForm) Build() Goal {
	dir, _ := filepath.Abs(f.path("dir"))
	model, effort := f.model0()
	g := Goal{Dir: dir, Title: f.text("title"), At: f.text("at"), Model: model, Effort: effort, Every: f.every(), PlanNow: f.Vals["plan"] == "yes",
		Notes: strings.TrimSpace(f.Vals["notes"])}
	if !f.hasBook() {
		g.PDF = f.path("pdf")
	}
	return g
}

// Summary says what Save will do.
func (f *GoalForm) Summary() []string {
	out := []string{"A goal is one folder and one task. Each session teaches one part of the book, then quizzes you. The next part opens only after you pass."}
	if s, err := f.schedule(); err == nil {
		out = append(out, "Sessions: "+goal.Describe(s)+".")
	}
	if model, _ := f.model0(); model != "" {
		out = append(out, "Model: "+model+".")
	}
	if f.text("notes") != "" {
		out = append(out, "Your instructions go into GOAL.md; the tutor reads them in every session.")
	}
	if f.Vals["plan"] == "yes" {
		out = append(out, "On save: the first session starts and shows you the plan.")
	}
	return out
}
