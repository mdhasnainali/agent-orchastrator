package form

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"orch/internal/config"
	"orch/internal/task"
)

// Action is a button row: enter runs it. Its Label is the text on the button.
const Action Kind = Multi + 1

var (
	sources = []Opt{
		{"Local folder", "local", "The repo is already on this machine. Type its folder."},
		{"Remote URL", "remote", "Type a git URL. When you save, git clones it into the folder if the folder is missing or empty."},
	}
	// The Worktrunk question of a repo. Yes is the bare layout, No is a normal clone.
	layouts = []Opt{
		{"Yes", "bare", "Worktrunk: a .git folder with one folder per branch next to it. Every run uses wt to make its worktree. A new remote is cloned this way."},
		{"No", "clone", "A normal repo with one checkout. A task with Git worktree on makes its worktree in .claude/worktrees. A plain folder that is not a git repo runs in place."},
	}
	repoKeys = []string{"name", "source", "path", "remote", "layout", "prefix", "was"} // was: the name when the form opened
)

const addRepo = "repo.add"

// RepoID is the field id of one value of repo number i, for example repo.0.path.
func RepoID(i int, key string) string { return fmt.Sprintf("repo.%d.%s", i, key) }

// ProjectForm is the logic of the project form: a name, defaults for new tasks, and a list of repos.
// Each repo is a local folder or a remote git URL. The screen that draws it is in internal/tui.
type ProjectForm struct {
	Cfg   config.Config
	Old   string            // the name when the form opened; "" for a new project
	Demo  bool              // the demo has no real folders, so folders are not checked
	Vals  map[string]string // field id -> text, or the value of the chosen option
	Repos int               // how many repos the form shows
	model *Form             // the model, effort and permission rows are the task form's own
	start map[string]string
	n0    int
}

// NewProject fills the form from the project old, or empty for a new project. A repo with no layout in
// config.yaml gets the answer of detect(folder): "bare" or "clone". detect may be nil.
func NewProject(cfg config.Config, old string, detect func(folder string) string) *ProjectForm {
	p, _ := cfg.Project(old)
	// No projects here, so the model rows start from this project and not from the first one.
	modelCfg := config.Config{Models: cfg.Models, AllowBypassPermissions: cfg.AllowBypassPermissions}
	f := &ProjectForm{Cfg: cfg, Old: old, model: New(modelCfg, task.Task{Model: p.Model, Effort: p.Effort, Permission: p.Permission}, nil)}
	f.Vals = f.model.Vals
	f.Vals["name"] = old
	for _, n := range p.RepoNames() {
		r := p.Repos[n]
		i := f.Repos
		f.Repos++
		f.Vals[RepoID(i, "name")], f.Vals[RepoID(i, "path")], f.Vals[RepoID(i, "was")] = n, config.Tilde(r.Path), n
		f.Vals[RepoID(i, "source")], f.Vals[RepoID(i, "remote")] = "local", r.Remote
		if r.Remote != "" {
			f.Vals[RepoID(i, "source")] = "remote"
		}
		layout := r.Layout
		if layout == "" && detect != nil {
			layout = detect(r.Path)
		}
		f.Vals[RepoID(i, "layout")], f.Vals[RepoID(i, "prefix")] = pick(layout, "clone"), r.Prefix
	}
	if f.Repos == 0 {
		f.AddRepo()
	}
	f.start, f.n0 = map[string]string{}, f.Repos
	for k, v := range f.Vals {
		f.start[k] = v
	}
	return f
}

// AddRepo adds an empty repo at the end.
func (f *ProjectForm) AddRepo() {
	i := f.Repos
	f.Repos++
	for _, k := range repoKeys {
		f.Vals[RepoID(i, k)] = ""
	}
	f.Vals[RepoID(i, "source")], f.Vals[RepoID(i, "layout")] = "local", "clone"
}

// RemoveRepo removes repo i. The ones after it move up by one.
func (f *ProjectForm) RemoveRepo(i int) {
	if f.Repos <= 1 || i < 0 || i >= f.Repos {
		return
	}
	for j := i; j < f.Repos-1; j++ {
		for _, k := range repoKeys {
			f.Vals[RepoID(j, k)] = f.Vals[RepoID(j+1, k)]
		}
	}
	f.Repos--
	for _, k := range repoKeys {
		delete(f.Vals, RepoID(f.Repos, k))
	}
}

// Do runs an Action field. It returns the field that should have the cursor afterwards.
func (f *ProjectForm) Do(id string) string {
	if id == addRepo {
		f.AddRepo()
		return RepoID(f.Repos-1, "name")
	}
	var i int
	if _, err := fmt.Sscanf(id, "repo.%d.remove", &i); err == nil {
		f.RemoveRepo(i)
		return RepoID(min(i, f.Repos-1), "name")
	}
	return id
}

// Dirty is true when a value differs from what the form started with.
func (f *ProjectForm) Dirty() bool {
	if f.Repos != f.n0 {
		return true
	}
	for k, v := range f.Vals {
		if f.start[k] != v {
			return true
		}
	}
	return false
}

// Fields are the rows to show now. A remote repo has a URL row; a local one does not.
func (f *ProjectForm) Fields() []Field {
	out := []Field{{ID: "name", Label: "Name", Kind: Text, Placeholder: "myapp",
		Hint: "What a task calls this project. Letters, digits, . _ - and no spaces."}}
	for _, fl := range f.model.Fields() {
		switch fl.ID {
		case "model_family", "model", "model_custom", "effort", "permission":
			out = append(out, fl)
		}
	}
	for i := 0; i < f.Repos; i++ {
		remote := f.Vals[RepoID(i, "source")] == "remote"
		folder := Field{ID: RepoID(i, "path"), Label: "Folder", Kind: Text, Placeholder: "~/work/myapp/be",
			Hint: "The session starts in this folder."}
		if remote {
			folder.Label, folder.Hint = "Clone into", "The folder for the clone."
		}
		out = append(out,
			Field{ID: RepoID(i, "name"), Label: "Repo name", Kind: Text, Placeholder: "be",
				Hint: "A task picks repos by this name. Letters, digits, . _ - and no spaces."},
			Field{ID: RepoID(i, "source"), Label: "Source", Kind: Choice, Opts: sources})
		if remote {
			out = append(out, Field{ID: RepoID(i, "remote"), Label: "Git URL", Kind: Text, Placeholder: "git@github.com:you/be.git",
				Hint: "https://…, ssh://… or user@host:path."})
		}
		out = append(out, folder,
			Field{ID: RepoID(i, "layout"), Label: "Worktrunk", Kind: Choice, Opts: layouts},
			Field{ID: RepoID(i, "prefix"), Label: "Prefix", Kind: Text, Placeholder: "none",
				Hint: "Branch and session names start with it, like fe-add-login-a1b2. Leave it empty for no prefix."})
		if f.Repos > 1 {
			out = append(out, Field{ID: RepoID(i, "remove"), Label: "Remove this repo", Kind: Action})
		}
	}
	return append(out, Field{ID: addRepo, Label: "+ Add repo", Kind: Action, Hint: "One more git repo in this project."})
}

// Val is the text or chosen value of a field.
func (f *ProjectForm) Val(id string) string { return f.Vals[id] }

// Selected is the option of a choice field that is chosen now.
func (f *ProjectForm) Selected(fl Field) (int, Opt) { return f.model.Selected(fl) }

// Step moves a choice field by d options.
func (f *ProjectForm) Step(fl Field, d int) {
	if fl.ID == "model_family" || fl.ID == "model" || fl.ID == "effort" || fl.ID == "permission" {
		f.model.Step(fl, d)
		return
	}
	if fl.Kind != Choice {
		return
	}
	i, _ := f.Selected(fl)
	f.Set(fl.ID, fl.Opts[(i+d+len(fl.Opts))%len(fl.Opts)].Value)
}

// Set stores a value.
func (f *ProjectForm) Set(id, val string) { f.model.Set(id, val) }

// HintFor is the help text under a field. A folder row says what the disk has.
func (f *ProjectForm) HintFor(fl Field) string {
	i, key, ok := f.repoField(fl.ID)
	if ok && key == "path" && !f.Demo && strings.TrimSpace(f.Vals[fl.ID]) != "" {
		remote := f.Vals[RepoID(i, "source")] == "remote"
		st, err := os.Stat(config.ExpandHome(strings.TrimSpace(f.Vals[fl.ID])))
		switch {
		case err == nil && !st.IsDir():
			return "✗ This is a file, not a folder."
		case err == nil && remote:
			return "✓ The folder is there. If it has files, it is used as it is and nothing is cloned."
		case err == nil:
			return "✓ Folder found."
		case remote:
			return "The folder is made when you save: git clones the URL into it."
		}
		return "✗ This folder does not exist. To make it from a git URL, set Source to Remote URL."
	}
	if ok && key == "layout" && f.Vals[fl.ID] == "bare" && !f.Demo {
		if _, err := exec.LookPath("wt"); err != nil {
			return "▲ The wt program is not on your PATH. Install worktrunk before you run a task here. " + f.model.HintFor(fl)
		}
	}
	return f.model.HintFor(fl)
}

// repoField splits an id like repo.1.path into 1 and path.
func (f *ProjectForm) repoField(id string) (i int, key string, ok bool) {
	var rest string
	if n, err := fmt.Sscanf(id, "repo.%d.%s", &i, &rest); err != nil || n != 2 {
		return 0, "", false
	}
	return i, rest, true
}

// repoName is the name of repo i. A project with one repo and no name uses "main".
func (f *ProjectForm) repoName(i int) string {
	n := strings.TrimSpace(f.Vals[RepoID(i, "name")])
	if n == "" && f.Repos == 1 {
		return config.MainRepo
	}
	return n
}

// Renames maps the old name of each renamed repo to its new name, so tasks can follow.
func (f *ProjectForm) Renames() map[string]string {
	out := map[string]string{}
	for i := 0; i < f.Repos; i++ {
		if was := f.Vals[RepoID(i, "was")]; was != "" && was != f.repoName(i) {
			out[was] = f.repoName(i)
		}
	}
	return out
}

// Build makes the project from the values.
func (f *ProjectForm) Build() (string, config.Project) {
	t := f.model.Build()
	p := config.Project{Model: t.Model, Effort: t.Effort, Permission: t.Permission, Repos: map[string]config.Repo{},
		DiscordChannel: f.Cfg.Projects[f.Old].DiscordChannel} // the form has no field for it; keep it
	for i := 0; i < f.Repos; i++ {
		get := func(k string) string { return strings.TrimSpace(f.Vals[RepoID(i, k)]) }
		r := config.Repo{Path: get("path"), Prefix: get("prefix"), Layout: get("layout")}
		if get("source") == "remote" {
			r.Remote = get("remote")
		}
		p.Repos[f.repoName(i)] = r
	}
	return strings.TrimSpace(f.Vals["name"]), p
}

// Check finds the first problem. The error is a *Problem that points at the field to fix.
func (f *ProjectForm) Check() error {
	if f.Vals["model"] == other && strings.TrimSpace(f.Vals["model_custom"]) == "" {
		return problem("model_custom", "type a model name, or pick another model")
	}
	if strings.ContainsAny(f.Vals["model_custom"], " \t") {
		return problem("model_custom", "the model name must not contain spaces")
	}
	seen := map[string]bool{}
	for i := 0; i < f.Repos; i++ {
		n := f.repoName(i)
		if seen[n] {
			return problem(RepoID(i, "name"), "two repos are called %q", n)
		}
		seen[n] = true
		if f.Vals[RepoID(i, "source")] == "remote" && strings.TrimSpace(f.Vals[RepoID(i, "remote")]) == "" {
			return problem(RepoID(i, "remote"), "repo %s: type the git URL, or set Source to Local folder", n)
		}
	}
	name, p := f.Build()
	err := config.ValidateProject(name, p, !f.Demo)
	var bad *config.ProjectProblem
	if !errors.As(err, &bad) {
		return err
	}
	if bad.Repo == "" {
		return problem(bad.Field, "%s", bad.Msg)
	}
	return problem(f.RepoField(bad.Repo, bad.Field), "%s", bad.Msg)
}

// RepoField is the id of one value of the repo with this name, or "" when there is no such repo.
func (f *ProjectForm) RepoField(repo, key string) string {
	for i := 0; i < f.Repos; i++ {
		if f.repoName(i) == repo {
			return RepoID(i, key)
		}
	}
	return ""
}

// Summary describes the project in plain words, one sentence per line.
func (f *ProjectForm) Summary() []string {
	name, p := f.Build()
	if name == "" {
		name = "(no name yet)"
	}
	out := []string{fmt.Sprintf("Project %s has %d repo(s).", name, f.Repos)}
	for _, n := range p.RepoNames() {
		r := p.Repos[n]
		line := n + ": "
		switch {
		case r.Remote == "":
			line += "the folder " + r.Path + "."
		case f.Demo || !r.NeedsClone():
			line += "the folder " + r.Path + ", from " + r.Remote + ". The folder is there, so nothing is cloned."
		default:
			line += "git clones " + r.Remote + " into " + r.Path + " when you save."
		}
		switch r.Layout {
		case "bare":
			line += " Uses worktrunk."
		case "clone":
			line += " No worktrunk."
		}
		out = append(out, line)
	}
	if p.Model == "" && p.Effort == "" && p.Permission == "" {
		return append(out, "New tasks use Claude Code's own model, effort and permission settings.")
	}
	var set []string
	for _, kv := range [][2]string{{"model", p.Model}, {"effort", p.Effort}, {"permission", p.Permission}} {
		if kv[1] != "" {
			set = append(set, kv[0]+" "+kv[1])
		}
	}
	return append(out, "New tasks start with "+strings.Join(set, ", ")+".")
}
