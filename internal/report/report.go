// Package report keeps what each finished run of a task did: a short behavior and design summary, its corner
// cases and its heads-up items.
// Claude writes them at the end of its last reply (Instructions); orch copies them into Markdown files
// in <tasks_dir>/reports. The rules are in docs/07-user-manual.md, "Reports and heads-up".
package report

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"orch/internal/task"
)

// Instructions are added to the system prompt of every task session (not goals).
const Instructions = `When you have finished the task, end your final reply with these three sections, exactly with these headings. Write them for a developer who will not read the code.

## Summary
3 to 6 short lines about behavior and design, not code. How the application behaved before and how it behaves now. Name any design change: a new pattern, component or responsibility, for example "a new PaymentAdapter now owns talking to Stripe". Never list files, functions or line changes.

## Corner cases
One "- " line per edge case: what the change handles, and what it does not. Write "- None" when there is nothing.

## Heads up
One "- " line per thing I must know: risks, follow-up work, what you did not check. Write "- None" when there is nothing.`

var recorded sync.Map // marker -> true, so a run is not read again in this process

// Paths are the report file and the heads-up file of task id in tasksDir.
func Paths(tasksDir, id string) (reportFile, headsUpFile string) {
	dir := filepath.Join(tasksDir, "reports")
	return filepath.Join(dir, id+".md"), filepath.Join(dir, id+"-heads-up.md")
}

// Record adds run r of task t to its files, once. reply gives Claude's last reply of a session.
func Record(tasksDir string, t task.Task, r task.Run, reply func(sessionID string) string) error {
	if t.Kind == "goal" || r.SessionID == "" {
		return nil
	}
	reportFile, headsFile := Paths(tasksDir, t.ID)
	marker := fmt.Sprintf("<!-- session %s run %d -->", r.SessionID, r.Run)
	if _, done := recorded.Load(reportFile + marker); done {
		return nil
	}
	if old, _ := os.ReadFile(reportFile); strings.Contains(string(old), marker) {
		recorded.Store(reportFile+marker, true)
		return nil
	}
	text := strings.TrimSpace(reply(r.SessionID))
	if text == "" {
		return nil // the transcript is not written yet: the next look tries again
	}
	summary, corners, heads := Parse(text)
	if summary == "" {
		summary = "Claude wrote no summary. Its last reply:\n\n" + text
	}
	when := time.Now().Format("2006-01-02 15:04")
	if at, err := time.Parse(time.RFC3339, r.At); err == nil {
		when = at.Local().Format("2006-01-02 15:04")
	}
	head := fmt.Sprintf("## Run %d · %s\n%s\n\n", r.Run, when, marker)
	entry := head + "### Summary\n\n" + summary + "\n\n### Corner cases\n\n" + or(corners, "- None") +
		"\n\n### Heads up\n\n" + or(heads, "- None") + "\n\n"
	if err := add(reportFile, "# "+t.ID+" · "+t.Title+" · reports\n\nNewest last. One section per finished run.\n\n", entry); err != nil {
		return err
	}
	if heads != "" && heads != "- None" {
		err := add(headsFile, "# "+t.ID+" · "+t.Title+" · heads up\n\nEvery heads-up item, newest last.\n\n",
			fmt.Sprintf("## Run %d · %s\n\n%s\n\n", r.Run, when, heads))
		if err != nil {
			return err
		}
	}
	recorded.Store(reportFile+marker, true)
	return nil
}

// Parse cuts the Summary, Corner cases and Heads up sections out of a reply.
func Parse(reply string) (summary, corners, headsUp string) {
	return section(reply, "summary"), section(reply, "corner cases"), section(reply, "heads up")
}

// section is the text under the last heading called name, up to the next heading of the same or higher level.
func section(text, name string) string {
	lines := strings.Split(text, "\n")
	start, level := -1, 0
	for i, l := range lines {
		t := strings.TrimSpace(l)
		n := len(t) - len(strings.TrimLeft(t, "#"))
		if n > 0 && strings.EqualFold(strings.TrimSpace(strings.Trim(t[n:], " *:")), name) {
			start, level = i+1, n
		}
	}
	if start < 0 {
		return ""
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if n := len(t) - len(strings.TrimLeft(t, "#")); n > 0 && n <= level {
			end = i
			break
		}
	}
	return strings.TrimSpace(strings.Join(lines[start:end], "\n"))
}

// add appends entry to file, and writes title first when the file is new.
func add(file, title, entry string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(file); os.IsNotExist(err) {
		entry = title + entry
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(entry)
	return err
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
