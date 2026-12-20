// Package chat reads your Discord messages and acts on them. In a task thread, text goes to the task's
// last session and "!" lines are commands; in a channel, only "!" lines count. Rules: docs/08-goals-and-discord.md.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"orch/internal/config"
	"orch/internal/discord"
	"orch/internal/form"
	"orch/internal/runner"
	"orch/internal/task"
)

const (
	pollEvery  = 5 * time.Second
	threadDays = 7 // threads of tasks that ran this many days ago are still read
	logLines   = 25
)

// Chat polls Discord. Each tick reads config.yaml again, so new project channels count at once.
type Chat struct {
	Bot    *discord.Bot
	Load   func() (config.Config, error)
	Log    func(format string, args ...any)
	Ask    func(r runner.Runner, system, input string) (string, error) // nil: a one-shot claude call
	drafts map[string]task.Task                                        // channel id -> the !new draft that waits for !yes
	warned map[string]bool
}

// Loop polls until ctx ends.
func (c *Chat) Loop(ctx context.Context) {
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.Tick()
		}
	}
}

// Tick reads every channel and recent task thread once and answers each message.
func (c *Chat) Tick() {
	if c.drafts == nil {
		c.drafts, c.warned = map[string]task.Task{}, map[string]bool{}
	}
	cfg, err := c.Load()
	if err != nil {
		c.Log("discord: cannot read the config: %v", err)
		return
	}
	user := cfg.Discord.UserID
	if user == "" {
		c.once("no-user", "", "discord.user_id is not set, so orch reads no Discord messages.")
		return
	}
	r := runner.New(cfg)
	channels := map[string]string{} // channel id -> its project; "" = every task
	for name, p := range cfg.Projects {
		if p.DiscordChannel != "" {
			channels[p.DiscordChannel] = name
		}
	}
	if def := cfg.Discord.DefaultChannel; def != "" {
		channels[def] = ""
	}
	made := c.Bot.Made()
	replies := []discord.Thread{} // goal channels and threads: plain text goes to a session
	for own, id := range made {
		if name, ok := strings.CutPrefix(own, "project:"); ok {
			channels[id] = name
		} else if tk, ok := strings.CutPrefix(own, "goal:"); ok {
			replies = append(replies, discord.Thread{ID: id, Task: tk})
		}
	}
	for _, ch := range sortedKeys(channels) {
		for _, text := range c.read(ch, user) {
			if answer := c.command(r, ch, channels[ch], text); answer != "" {
				c.send(ch, answer)
			}
		}
	}
	for _, th := range c.Bot.Threads() {
		if th.Session == "" || time.Since(th.Made) < threadDays*24*time.Hour { // old session threads are not read
			replies = append(replies, th)
		}
	}
	sort.Slice(replies, func(i, j int) bool { return replies[i].ID < replies[j].ID })
	for _, th := range replies {
		if !recent(r, th.Task) {
			continue
		}
		for _, text := range c.read(th.ID, user) {
			if answer := c.inThread(r, th, text); answer != "" {
				c.send(th.ID, answer)
			}
		}
	}
}

// read returns the text of your new messages in ch. Bots and other people are skipped.
func (c *Chat) read(ch, user string) []string {
	msgs, err := c.Bot.Poll(ch)
	if err != nil {
		c.Log("discord: read %s: %v", ch, err)
		return nil
	}
	var out []string
	for _, m := range msgs {
		if m.Author.Bot || m.Author.ID != user {
			continue
		}
		if strings.TrimSpace(m.Content) == "" {
			c.once("intent", ch, "Your message reached me with no text. Turn on Message Content Intent on the Bot page of the Discord Developer Portal.")
			continue
		}
		out = append(out, strings.TrimSpace(m.Content))
	}
	return out
}

func (c *Chat) send(ch, text string) {
	if _, err := c.Bot.Send(ch, text); err != nil {
		c.Log("discord: send to %s: %v", ch, err)
	}
}

// once logs a problem, and posts it to ch when ch is set, one time per daemon start.
func (c *Chat) once(key, ch, text string) {
	if c.warned[key] {
		return
	}
	c.warned[key] = true
	c.Log("discord: %s", text)
	if ch != "" {
		c.send(ch, text)
	}
}

// command answers a line in a channel. project limits !tasks and !running to one project.
func (c *Chat) command(r runner.Runner, ch, project, text string) string {
	if !strings.HasPrefix(text, "!") {
		return ""
	}
	word, rest, _ := strings.Cut(text, " ")
	rest = strings.TrimSpace(rest)
	switch word {
	case "!help":
		return channelHelp
	case "!tasks":
		return listTasks(r, project, rest)
	case "!running":
		return running(r, project)
	case "!run", "!stop", "!status", "!logs":
		if rest == "" {
			return "Which task? For example: " + word + " T12"
		}
		t, err := r.Store.Get(strings.ToUpper(rest))
		if err != nil {
			return err.Error()
		}
		return act(r, t, word)
	case "!new":
		if rest == "" {
			return "Say what the task should do. For example: !new fix the flaky login test, every weekday at 9"
		}
		return c.draft(r, ch, project, rest)
	case "!yes":
		t, ok := c.drafts[ch]
		if !ok {
			return "There is no draft here. Make one with !new."
		}
		if err := r.Store.Save(&t); err != nil {
			return "Could not save: " + err.Error()
		}
		delete(c.drafts, ch)
		return fmt.Sprintf("Saved %s · %s. Start it with !run %s.", t.ID, t.Title, t.ID)
	case "!no":
		delete(c.drafts, ch)
		return "Draft dropped."
	}
	return "I do not know " + word + ". !help lists the commands."
}

// inThread answers a line in the thread of task id. Text that is not a command goes to the task's last session.
func (c *Chat) inThread(r runner.Runner, th discord.Thread, text string) string {
	t, err := r.Store.Get(th.Task)
	if err != nil {
		return "This task is gone: " + err.Error()
	}
	switch text {
	case "!help":
		return threadHelp
	case "!run", "!stop", "!status", "!logs":
		return act(r, t, text)
	case "!retry":
		text = "retry"
	default:
		if strings.HasPrefix(text, "!") {
			return "I do not know " + text + ". !help lists the commands."
		}
	}
	session := th.Session // a goal session's thread answers that session
	if session == "" {
		last, err := r.Pick(t, 0)
		if err != nil {
			return "This task has no session yet. Start it with !run."
		}
		session = last.SessionID
	}
	run, err := r.Tweak(t, []runner.Pick{{Session: session, How: "continue"}}, text)
	if err != nil {
		return "Not sent: " + err.Error()
	}
	return fmt.Sprintf("Sent to the session (run %d). Its answer comes here.", run.Run)
}

// act runs one task command: !run, !stop, !status or !logs.
func act(r runner.Runner, t task.Task, word string) string {
	switch word {
	case "!run":
		run, err := r.Run(t, "manual")
		if err != nil {
			return "Not started: " + err.Error()
		}
		return fmt.Sprintf("Started %s run %d. News comes in its thread.", t.ID, run.Run)
	case "!status":
		return status(r, t)
	}
	last, err := r.Pick(t, 0)
	if err != nil {
		return err.Error()
	}
	if word == "!stop" {
		if err := r.Claude.Stop(last.ShortID); err != nil {
			return "Not stopped: " + err.Error()
		}
		return fmt.Sprintf("Stopped %s run %d.", t.ID, last.Run)
	}
	out, err := r.Claude.Logs(last.ShortID)
	if err != nil {
		return "No logs: " + err.Error()
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) > logLines {
		lines = lines[len(lines)-logLines:]
	}
	text := strings.ReplaceAll(strings.Join(lines, "\n"), "```", "'''")
	if r := []rune(text); len(r) > 1800 {
		text = string(r[len(r)-1800:])
	}
	return fmt.Sprintf("%s run %d, last lines:\n```\n%s\n```", t.ID, last.Run, text)
}

func status(r runner.Runner, t task.Task) string {
	lines := []string{fmt.Sprintf("%s · %s · %s", t.ID, t.Title, or(t.Status, "todo"))}
	if t.Schedule != "" {
		on := map[bool]string{true: "", false: " (off)"}[t.Enabled]
		lines = append(lines, "Schedule: "+t.Schedule+on)
	}
	rows := newest(r, t)
	if len(rows) == 0 {
		return strings.Join(append(lines, "No runs yet."), "\n")
	}
	if len(rows) > 5 {
		rows = rows[len(rows)-5:]
	}
	for _, x := range rows {
		when := x.At
		if at, err := time.Parse(time.RFC3339, x.At); err == nil {
			when = at.Local().Format("2006-01-02 15:04")
		}
		lines = append(lines, fmt.Sprintf("run %d · %s · %s", x.Run.Run, when, x.State))
	}
	return strings.Join(lines, "\n")
}

// listTasks lists open tasks (status not done), done tasks, or all.
func listTasks(r runner.Runner, project, which string) string {
	if which != "" && which != "done" && which != "all" {
		return "Use !tasks, !tasks done or !tasks all."
	}
	tasks, _, err := r.Store.List()
	if err != nil {
		return err.Error()
	}
	var lines []string
	for _, t := range tasks {
		done := t.Status == "done"
		if project != "" && t.Project != project || which == "" && done || which == "done" && !done {
			continue
		}
		line := fmt.Sprintf("%s · %s · %s", t.ID, or(t.Status, "todo"), t.Title)
		if t.Schedule != "" {
			line += " · " + t.Schedule
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "No tasks."
	}
	return strings.Join(lines, "\n")
}

// running lists sessions of tasks that work or wait for you now.
func running(r runner.Runner, project string) string {
	tasks, _, err := r.Store.List()
	if err != nil {
		return err.Error()
	}
	var lines []string
	for _, t := range tasks {
		if project != "" && t.Project != project {
			continue
		}
		for _, x := range newest(r, t) {
			if x.State == "working" || x.State == "blocked" {
				word := map[string]string{"working": "working", "blocked": "needs you"}[x.State]
				lines = append(lines, fmt.Sprintf("%s run %d · %s · %s", t.ID, x.Run.Run, word, t.Title))
			}
		}
	}
	if len(lines) == 0 {
		return "Nothing is running."
	}
	return strings.Join(lines, "\n")
}

// newest is the task's sessions, each one only under its newest run: a reply continues a session as a new run.
func newest(r runner.Runner, t task.Task) []runner.SessionRow {
	rows, _ := r.Sessions(t)
	seen := map[string]bool{}
	var out []runner.SessionRow
	for i := len(rows) - 1; i >= 0; i-- {
		if id := rows[i].SessionID; id == "" || !seen[id] {
			seen[id] = id != ""
			out = append([]runner.SessionRow{rows[i]}, out...)
		}
	}
	return out
}

// recent is true when the task ran in the last threadDays days.
func recent(r runner.Runner, id string) bool {
	runs, _ := r.Store.ReadRuns(id)
	if len(runs) == 0 {
		return false
	}
	at, err := time.Parse(time.RFC3339, runs[len(runs)-1].At)
	return err == nil && time.Since(at) < threadDays*24*time.Hour
}

// draft asks Claude to turn your words into a whole task: project, repos, lead, model, effort, schedule and
// prompt. orch checks every value against config.yaml, shows the task, and keeps it until !yes.
func (c *Chat) draft(r runner.Runner, ch, project, words string) string {
	ask := c.Ask
	if ask == nil {
		ask = func(r runner.Runner, system, input string) (string, error) {
			return r.Claude.Ask(r.Cfg.OptimizerModel, system, input)
		}
	}
	out, err := ask(r, draftText, draftInput(r.Cfg, project, words))
	if err != nil {
		return "Claude could not make a draft: " + err.Error()
	}
	t, notes, err := parseDraft(r.Cfg, project, out)
	if err != nil {
		return "Claude's draft was not usable: " + err.Error()
	}
	hint, err := form.Validate(r.Cfg, t)
	if err != nil {
		return fmt.Sprintf("The draft has a problem: %v. Send !new again with more detail.", err)
	}
	c.drafts[ch] = t
	if hint != "" {
		notes = append(notes, hint)
	}
	return showDraft(t, notes)
}

// draftInput tells Claude what it may choose from: the projects with their repos and defaults, the models.
func draftInput(cfg config.Config, project, words string) string {
	var b strings.Builder
	names := cfg.ProjectNames()
	if project != "" {
		names = []string{project}
		fmt.Fprintf(&b, "Use project %s.\n", project)
	}
	b.WriteString("Projects:\n")
	if len(names) == 0 {
		b.WriteString("(none)\n")
	}
	for _, n := range names {
		p, _ := cfg.Project(n)
		fmt.Fprintf(&b, "- %s (default model %s, effort %s)\n", n, or(p.Model, "Claude's own"), or(p.Effort, "Claude's own"))
		for _, repo := range p.RepoNames() {
			fmt.Fprintf(&b, "  - repo %s: %s\n", repo, p.Repos[repo].Path)
		}
	}
	if len(cfg.Models) > 0 {
		fmt.Fprintf(&b, "Models: %s\n", strings.Join(cfg.Models, ", "))
	}
	fmt.Fprintf(&b, "Efforts: %s\nRequest: %s", strings.Join(draftEfforts, ", "), words)
	return b.String()
}

var draftEfforts = []string{"low", "medium", "high", "xhigh", "max"}

// parseDraft reads Claude's JSON into a task with the form's defaults. In a project channel the project is
// that channel's. A value that config.yaml does not allow is replaced by the default, and notes say so.
// It never takes bypassPermissions.
func parseDraft(cfg config.Config, project, out string) (task.Task, []string, error) {
	start, end := strings.Index(out, "{"), strings.LastIndex(out, "}")
	if start < 0 || end < start {
		return task.Task{}, nil, errors.New("no JSON object in the answer")
	}
	var d struct {
		Title, Project, Dir, Prompt, Schedule, Lead, Model, Effort string
		Repos                                                      []string
	}
	if err := json.Unmarshal([]byte(out[start:end+1]), &d); err != nil {
		return task.Task{}, nil, err
	}
	if project != "" {
		d.Project = project
	}
	t := task.Task{Title: strings.TrimSpace(d.Title), Project: d.Project, Prompt: strings.TrimSpace(d.Prompt),
		Schedule: strings.TrimSpace(d.Schedule), Kind: "code", Status: "todo", Start: "new", Catchup: "skip",
		Enabled: true, Created: time.Now().Format("2006-01-02")}
	var notes []string
	p, ok := cfg.Project(d.Project)
	if !ok {
		t.Project, t.Dir = "", d.Dir
		return t, notes, nil
	}
	t.Model, t.Effort, t.Permission, t.Isolate = p.Model, p.Effort, p.Permission, true
	if t.Permission == "bypassPermissions" {
		t.Permission = ""
	}
	if m := strings.TrimSpace(d.Model); m != "" && (len(cfg.Models) == 0 || slices.Contains(cfg.Models, m)) {
		t.Model = m
	}
	if e := strings.TrimSpace(d.Effort); slices.Contains(draftEfforts, e) {
		t.Effort = e
	}
	if all := p.RepoNames(); len(all) > 1 {
		for _, n := range d.Repos {
			if _, ok := p.Repos[n]; ok && !slices.Contains(t.Repos, n) {
				t.Repos = append(t.Repos, n)
			}
		}
		if len(t.Repos) == 0 {
			t.Repos = all
			notes = append(notes, "Claude picked no repo of "+t.Project+", so every repo is in.")
		}
		if len(t.Repos) > 1 && slices.Contains(t.Repos, d.Lead) {
			t.Lead = d.Lead
		}
	}
	return t, notes, nil
}

// showDraft is the whole task as it would be saved, so you can check it before !yes.
func showDraft(t task.Task, notes []string) string {
	lines := []string{"## Draft task", "Reply **!yes** to save it, **!no** to drop it, or **!new** to try again.", "",
		"- Title: " + t.Title}
	if t.Project == "" {
		lines = append(lines, "- Folder: "+t.Dir)
	} else {
		lines = append(lines, "- Project: "+t.Project)
		if len(t.Repos) > 0 {
			lines = append(lines, "- Repos: "+strings.Join(t.RepoOrder(), ", ")+" (one session each; the first gets the prompt)")
		}
	}
	lines = append(lines, "- Model: "+or(t.Model, "Claude's own"), "- Effort: "+or(t.Effort, "Claude's own"),
		"- Permission: "+or(t.Permission, "Claude's own settings"),
		"- Schedule: "+or(t.Schedule, "none, you start it with !run"), "", "## Prompt", t.Prompt)
	for _, n := range notes {
		lines = append(lines, "", "Note: "+n)
	}
	return strings.Join(lines, "\n")
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

const channelHelp = "Commands:\n" +
	"!tasks · !tasks done · !tasks all: list tasks\n" +
	"!running: sessions that work or need you\n" +
	"!run T12 · !stop T12 · !status T12 · !logs T12\n" +
	"!new <what you want>: Claude drafts a task; !yes saves it, !no drops it\n" +
	"In a project channel, lists show only that project."

const threadHelp = "In this thread:\n" +
	"Plain text goes to the task's last session.\n" +
	"!run · !stop · !status · !logs\n" +
	"!retry: the same as sending \"retry\""

const draftText = "You turn a short request into a task for a coding agent. Answer with one JSON object and nothing else: " +
	`{"title": "...", "project": "...", "repos": ["..."], "lead": "...", "dir": "...", "prompt": "...", "schedule": "...", "model": "...", "effort": "..."}. ` +
	"title: under 60 characters. project: one of the given project names, or \"\" when none fits. " +
	"repos: only the repos of that project the work needs to touch; [] when the project has one repo. " +
	"lead: the repo whose session gets the prompt and tells the others what to do; \"\" for one repo. " +
	"dir: an absolute folder only when project is \"\" and the request names one, else \"\". " +
	"prompt: the instructions for the agent: the goal, where to look, what not to change, and how to check that the work is done; " +
	"keep every constraint of the request and add no new requirements. " +
	"schedule: a 5-field cron line when the request asks for a repeat or a time, else \"\". " +
	"model and effort: \"\" to keep the project's default; set them only when the request asks, or the work is clearly much bigger or smaller, from the given lists."
