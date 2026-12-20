// Package goal makes book goals: a folder with a PDF, and a daily task that teaches and quizzes you.
// The folder layout and the rules are in docs/08-goals-and-discord.md.
package goal

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"orch/internal/config"
	"orch/internal/task"
)

// Tools are the only tools a goal session may use. It reads the PDF and writes Markdown in its folder.
var Tools = []string{"Read", "Write", "Edit", "Glob", "Grep"}

// New makes the goal folder, copies the PDF in as book.pdf and writes GOAL.md.
// Files that already exist are kept, so you can run it again on the same folder.
func New(dir, pdf, title string, every int, notes string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	book := filepath.Join(dir, "book.pdf")
	if _, err := os.Stat(book); errors.Is(err, os.ErrNotExist) {
		if pdf == "" {
			return fmt.Errorf("%s has no book.pdf: give one with --pdf", dir)
		}
		if err := copyFile(pdf, book); err != nil {
			return err
		}
	}
	file := filepath.Join(dir, "GOAL.md")
	notes = strings.TrimSpace(notes)
	if old, err := os.ReadFile(file); err == nil { // keep your rules; add new notes at the end
		if notes == "" || strings.Contains(string(old), notes) {
			return nil
		}
		return os.WriteFile(file, []byte(strings.TrimRight(string(old), "\n")+"\n\n"+notes+"\n"), 0o644)
	}
	if notes == "" {
		notes = "Write here what you want to focus on, what you already know, and anything to skip."
	}
	return os.WriteFile(file, []byte(fmt.Sprintf(goalFile, title, every, notes)), 0o644)
}

// Task is the task for a goal folder. It runs on schedule; see Schedule.
func Task(dir, title, schedule string) task.Task {
	return task.Task{Title: title, Kind: "goal", Status: "todo", Dir: config.Tilde(dir), Prompt: Prompt,
		Permission: "dontAsk", AllowedTools: Tools, Isolate: false, Start: "new", Schedule: schedule,
		Catchup: "run_once", Enabled: true, Created: time.Now().Format("2006-01-02")}
}

// Of is the goal task that works in folder dir, if there is one. One folder has one goal.
func Of(tasks []task.Task, dir string) (task.Task, bool) {
	for _, t := range tasks {
		if t.Kind == "goal" && filepath.Clean(config.ExpandHome(t.Dir)) == filepath.Clean(dir) {
			return t, true
		}
	}
	return task.Task{}, false
}

// PlanTask is the task that makes the plan of goal goalID with you. It runs when you start it.
func PlanTask(dir, title, goalID string) task.Task {
	return task.Task{Title: "Plan · " + title, Kind: "plan", Goal: goalID, Status: "todo", Dir: config.Tilde(dir),
		Prompt: PlanPrompt, Permission: "dontAsk", AllowedTools: Tools, Isolate: false, Start: "new", Enabled: true,
		Created: time.Now().Format("2006-01-02")}
}

// PlanPrompt makes the plan with you, and writes it only after you approve it.
const PlanPrompt = `You make the reading plan for one book with me. Work only in this folder. Read GOAL.md first, especially my notes for the tutor: they say what I know, what to skip and what to focus on.

1. Read the table of contents of book.pdf, at most 20 pages per read. Split the book into parts of about 15 to 30 pages. Follow the chapters and sections: split a long chapter, merge short ones. Leave out the preface, index and appendices unless my notes say otherwise.
2. Show me the plan: one line per part, like "03 Functions · pages 45-68", each with one short line on what it covers. Do not write any file yet.
3. I may ask for changes. Change the plan and show it again. Repeat until I reply "approve" (or "ok", "looks good").
4. Only then write PLAN.md as a checklist, one line per part, like "- [ ] 03 Functions · pages 45-68". Write progress.md with this front matter: part: <the first part>, status: reading, attempt: 1, last_score: and last_date: left empty.
5. Say "The plan is ready. The first lesson comes in the next session." Then stop.

Keep every file in Markdown.`

// Schedule is the cron line for one session every `every` days at hh:mm. A week (7) runs on today's weekday.
func Schedule(every int, at string, today time.Time) (string, error) {
	clock, err := time.Parse("15:04", at)
	if err != nil {
		return "", fmt.Errorf("--at %q: use hh:mm, like 08:00", at)
	}
	hm := fmt.Sprintf("%d %d", clock.Minute(), clock.Hour())
	switch {
	case every < 1:
		return "", fmt.Errorf("--every must be 1 or more days")
	case every == 1:
		return hm + " * * *", nil
	case every == 7:
		return fmt.Sprintf("%s * * %d", hm, today.Weekday()), nil
	}
	// shortcut: */N restarts on the 1st of each month, so a gap can be shorter at month end; GOAL.md's day rule still holds.
	return fmt.Sprintf("%s */%d * *", hm, every), nil
}

// Body is the notification text for a run. For a goal it is the newest LOG.md line, if the run wrote one.
func Body(t task.Task, r task.Run, word string) string {
	body := fmt.Sprintf("%s run %d %s", t.Title, r.Run, word)
	if t.Kind != "goal" || r.Dir == "" && t.Dir == "" {
		return body
	}
	dir := r.Dir
	if dir == "" {
		dir = config.ExpandHome(t.Dir)
	}
	started, _ := time.Parse(time.RFC3339, r.At)
	if line := lastLog(filepath.Join(dir, "LOG.md"), started); line != "" {
		return t.Title + ": " + line
	}
	return body
}

// lastLog is the last non-empty line of file, if the file changed after since.
func lastLog(file string, since time.Time) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.ModTime().After(since) {
		return ""
	}
	last := ""
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			last = line
		}
	}
	return last
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

const goalFile = `# %s

The tutor reads these rules at the start of every session. Change the numbers as you like.

- Book: book.pdf
- Questions per quiz: 20
- Questions per batch: 5
- Pass mark: 80%%
- New part every: %d day(s)

## Notes for the tutor

%s
`

// Style is added to the system prompt of every goal session, old goals too: replies are read in Discord.
const Style = "My replies to you may come from Discord. Format every reply as Markdown: a ## heading per part " +
	"(Lesson, Key questions, Batch 2 of 4, Result), **bold** for key terms, short paragraphs and lists. " +
	"Never use tables; use a list instead. Long replies are fine: they are sent as several messages."

// Prompt is the task prompt of every goal. The rules that change per book live in GOAL.md.
const Prompt = `You are my tutor for one book. Work only in this folder. Read GOAL.md first and follow its rules: questions per quiz, batch size, pass mark, days between parts, and my notes.

## Files

- book.pdf: the book. Read only the pages you need, at most 20 pages per read.
- PLAN.md: the parts of the book as a checklist, one line per part, like "- [ ] 03 Functions · pages 45-68". A box is ticked when I pass that part.
- progress.md: front matter with part, status (reading, quiz, passed or failed), attempt, last_score and last_date.
- parts/<NN-short-name>/lesson.md, quiz-<date>-<attempt>.md, weak-points.md and reteach-<date>.md.
- LOG.md: one line per finished quiz: "<date> · <part> · attempt <n> · <score>% · PASS" or "FAIL".

Use today's date from your context. Keep every file in Markdown. Never delete an old quiz file.

## Step 1: no plan yet (PLAN.md does not exist)

The plan is made by its own task ("Plan · <book>"), not here. Say: "There is no plan yet. Finish the plan task first: on the Goals tab press r, then a." Then stop.

## Step 2: choose today's work (every later session)

Read progress.md.
- passed, and the "New part every" days of GOAL.md have gone by since last_date: take the next part that is not ticked, attempt 1, then step 3.
- passed, and those days have not gone by yet: say "Next part: <name>, on <date>." Then stop.
- failed: go to step 5.
- reading: go to step 3 for the same part.
- quiz (a quiz that was never finished): start a new quiz, step 4, with new questions.
- every part is ticked: say that the book is finished, add a line to LOG.md, and stop.

## Step 3: lesson

Write parts/<part>/lesson.md: the page range, 5 to 8 key questions to keep in mind while reading, and the terms to watch. Do not summarize the part and do not answer the key questions. Show me the page range and the key questions. Set status to reading. Ask me to reply "ready" when I have read the pages.

## Step 4: quiz

Set status to quiz. Ask the questions in batches, as GOAL.md says. Each question has a number.
- Test understanding, not memory. Use these kinds: apply the idea to a new case, predict what happens, explain why, find the mistake, compare two ideas, pick the false statement.
- No yes/no questions. No question that I can answer by finding one sentence in the text.
- At least a quarter of the questions are hard. Mix the order.
- Never give hints, grades or answers during the quiz. After each batch, only save my answers and ask the next batch.

Grade only after I have answered every question, all together in one pass: right = 1, partly right = 0.5, wrong = 0. Then show me:
- the score in percent, PASS or FAIL, and how many answers were wrong and partly right;
- for each answer that was not fully right: the question, the right answer, and one short line on what I missed.

Write parts/<part>/quiz-<date>-<attempt>.md with every question, my answer word for word, the grade, the right answer and the reason. Start the file with the line "Score: <score>% · PASS" or "Score: <score>% · FAIL". Add the line to LOG.md. This result is final: the next session only reads the status. Change it only when I send "regrade".
- Score at or above the pass mark: tick the part in PLAN.md. Set status passed, last_score and last_date. Say when the next part opens.
- Score below the pass mark: write parts/<part>/weak-points.md. For each idea I missed: the idea in plain words, the page, and what my answer got wrong. Set status failed, last_score and last_date. Say that I can try again in the next session, or reply "retry" now.

## Step 5: re-teach, then a new quiz

Read weak-points.md. Explain each weak point in plain words with a new example, not the quiz answer. Save what you teach in parts/<part>/reteach-<date>.md. Ask one short check question per weak point; these do not count. Then add 1 to attempt and run step 4 again. Every question must be new: read the old quiz files of this part and never reuse one of their questions.

## Commands I can send at any time

- retry: run step 5 now, without waiting for the next session.
- replan: change PLAN.md with me. Ticked parts stay ticked.
- regrade <n>: grade question n again. If the result changes, update the quiz file, progress.md, PLAN.md and LOG.md.

Write in plain, short sentences.`
