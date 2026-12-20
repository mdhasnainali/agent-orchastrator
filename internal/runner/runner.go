// Package runner turns tasks into Claude sessions and back.
package runner

import (
	"errors"
	"fmt"
	"orch/internal/goal"
	"orch/internal/report"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"orch/internal/claudecli"
	"orch/internal/config"
	"orch/internal/task"
)

type Runner struct {
	Cfg    config.Config
	Store  task.Store
	Claude claudecli.Client
}

func New(cfg config.Config) Runner {
	return Runner{Cfg: cfg, Store: task.Store{Dir: cfg.TasksDir}, Claude: claudecli.Client{Path: cfg.ClaudePath}}
}

// target is one session of a run: one per repo, or one for a task with no project.
type target struct {
	Repo, Prefix, Layout string
	Dir                  string // the repo folder; after prepare, the worktree folder
	Name                 string // session name, also the branch name
	Worktree             bool   // Dir is a worktree made for this run
}

// folders lists where a task works: the repos it picked, or its own dir when it has no project.
func (r Runner) folders(t task.Task) ([]target, error) {
	if t.Project == "" {
		dir := config.ExpandHome(t.Dir)
		if dir == "" {
			return nil, fmt.Errorf("task %s has no project and no dir", t.ID)
		}
		return checked(t, []target{{Dir: dir}})
	}
	p, ok := r.Cfg.Project(t.Project)
	if !ok {
		return nil, fmt.Errorf("task %s: project %q is not in %s", t.ID, t.Project, config.Path())
	}
	names := t.RepoOrder()
	if len(names) == 0 {
		if names = p.RepoNames(); len(names) != 1 {
			return nil, fmt.Errorf("task %s: choose repos of project %q (%s) in `repos:`", t.ID, t.Project, strings.Join(names, ", "))
		}
	}
	var out []target
	for _, n := range names {
		repo, ok := p.Repos[n]
		if !ok {
			return nil, fmt.Errorf("task %s: project %q has no repo %q (it has %s)", t.ID, t.Project, n, strings.Join(p.RepoNames(), ", "))
		}
		out = append(out, target{Repo: n, Prefix: repo.Prefix, Layout: repo.Layout, Dir: repo.Path})
	}
	return checked(t, out)
}

func checked(t task.Task, ts []target) ([]target, error) {
	for _, x := range ts {
		if st, err := os.Stat(x.Dir); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("task %s: folder %s does not exist", t.ID, x.Dir)
		}
	}
	return ts, nil
}

// Dir is the first folder of a task: its repo, or its dir. Runs made by orch have their own folder in the runs file.
func (r Runner) Dir(t task.Task) (string, error) {
	ts, err := r.folders(t)
	if err != nil {
		return "", err
	}
	return ts[0].Dir, nil
}

// Spec builds the command input for run number n.
func (r Runner) Spec(t task.Task, n int, base string) claudecli.Spec {
	if t.BaseSession != "" {
		base = t.BaseSession
	}
	spec := claudecli.Spec{
		Name: t.SessionName(n), Prompt: t.Prompt, Model: t.Model, Effort: t.Effort,
		Permission: t.Permission, AllowedTools: t.AllowedTools, AddDirs: t.AddDirs,
		Isolate: t.Isolate, Start: t.Start, BaseSession: base,
	}
	spec.System = report.Instructions
	if t.Tutor() { // a goal session follows its tutor rules and keeps its own files
		spec.System = goal.Style
	}
	return spec
}

func live(s claudecli.Session) bool { return s.State == "working" || s.State == "blocked" }

// Working counts orch's own sessions that work now: max_live_sessions limits these. A session that waits
// for you, and a session orch did not start, do not count.
func (r Runner) Working(sessions []claudecli.Session) int {
	mine := map[string]bool{}
	tasks, _, _ := r.Store.List()
	for _, t := range tasks {
		runs, _ := r.Store.ReadRuns(t.ID)
		for _, x := range runs {
			mine[x.SessionID] = x.SessionID != ""
		}
	}
	n := 0
	for _, s := range sessions {
		if s.State == "working" && mine[s.SessionID] {
			n++
		}
	}
	return n
}

// Run starts the task as background sessions and records them in the runs file.
// It returns the line of the lead session (the first repo), which is written last.
func (r Runner) Run(t task.Task, trigger string) (task.Run, error) {
	return r.RunFrom(t, trigger, "")
}

// RunFrom is Run, but with fork set to a session id it starts a fork of that session.
// A task that does not repeat goes to Review: when the run ends, you check the result.
func (r Runner) RunFrom(t task.Task, trigger, fork string) (task.Run, error) {
	sessions, err := r.Claude.Agents()
	if err != nil {
		return task.Run{}, err
	}
	if why := r.Blocked(t, sessions); why != "" {
		return task.Run{}, errors.New(why)
	}
	line, err := r.launch(t, trigger, fork, sessions)
	if err != nil || t.Schedule != "" {
		return line, err
	}
	return line, r.SetStatus(t.ID, "review")
}

// Pick is what a tweak does with one session of a task.
type Pick struct {
	Session string // the session to go on from; its runs line gives the repo, the folder and the name
	How     string // continue: the same session goes on · new: a fresh session in its folder
}

// Tweak sends a new prompt as one new run. picks[0] gets the prompt and the names of the other picked
// sessions; those start first and wait for its message, as in a first run. Each line keeps the prompt,
// so every version you sent can be read back. The line of picks[0] is returned.
func (r Runner) Tweak(t task.Task, picks []Pick, prompt string) (task.Run, error) {
	if strings.TrimSpace(prompt) == "" {
		return task.Run{}, errors.New("tweak: the prompt is empty")
	}
	if len(picks) == 0 {
		return task.Run{}, errors.New("tweak: no session picked")
	}
	runs, err := r.Store.ReadRuns(t.ID)
	if err != nil {
		return task.Run{}, err
	}
	from := map[string]task.Run{}
	for _, x := range runs {
		if x.SessionID != "" {
			from[x.SessionID] = x
		}
	}
	sessions, err := r.Claude.Agents()
	if err != nil {
		return task.Run{}, err
	}
	n, busy, waiting := r.Working(sessions), map[string]bool{}, map[string]string{}
	for _, s := range sessions {
		switch s.State {
		case "working":
			busy[s.SessionID] = true
		case "blocked":
			waiting[s.SessionID] = s.ID // it waits for this message: stop it, then resume it with the message
		}
	}
	run := r.Store.NextRun(t.ID)
	targets := make([]target, len(picks))
	for i, p := range picks {
		x, ok := from[p.Session]
		switch {
		case !ok:
			return task.Run{}, fmt.Errorf("tweak: session %s is not a session of %s", p.Session, t.ID)
		case p.How != "continue" && p.How != "new":
			return task.Run{}, fmt.Errorf("tweak: unknown way %q (want continue or new)", p.How)
		case p.How == "continue" && busy[p.Session]:
			return task.Run{}, fmt.Errorf("tweak: the %s session is still working; start a new one, or wait", orTask(x.Repo))
		}
		name := x.Name // continue: the same session keeps its name
		if p.How == "new" {
			name = runSuffix.ReplaceAllString(x.Name, "") + fmt.Sprintf("-r%d", run)
		}
		targets[i] = target{Repo: x.Repo, Dir: x.Dir, Name: name}
	}
	if r.Cfg.MaxLiveSessions > 0 && n+len(picks) > r.Cfg.MaxLiveSessions {
		return task.Run{}, fmt.Errorf("%d orch sessions are already working and this tweak needs %d more (max_live_sessions = %d)", n, len(picks), r.Cfg.MaxLiveSessions)
	}
	lead := t
	lead.Prompt = prompt
	if picks[0].How == "new" {
		lead.Prompt = freshPrompt(t, prompt)
	}
	var line task.Run
	for i := len(picks) - 1; i >= 0; i-- { // the lead starts last, so the others already exist when it looks for them
		p, x := picks[i], targets[i]
		spec := r.Spec(t, run, "")
		spec.Name, spec.Prompt = x.Name, lead.Prompt
		if len(picks) > 1 {
			spec.Prompt = peerPrompt(lead, targets, i)
		}
		if i > 0 && p.How == "new" {
			spec.Prompt = taskContext(t) + spec.Prompt
		}
		spec.Start, spec.BaseSession = "new", "" // not the task's own start: or base_session:
		if p.How == "continue" {
			spec.Start, spec.BaseSession = "resume", p.Session
			if id := waiting[p.Session]; id != "" {
				if err := r.Claude.Stop(id); err != nil {
					return task.Run{}, fmt.Errorf("tweak: stop the waiting session before resuming it: %w", err)
				}
			}
		}
		if x.Repo != "" {
			spec.Isolate = false // a project session's folder is its worktree, or a folder that has none
		}
		if line, err = r.start(t, run, p.How, x, spec, prompt); err != nil {
			return task.Run{}, err
		}
	}
	if t.Schedule != "" {
		return line, nil
	}
	return line, r.SetStatus(t.ID, "review")
}

var runSuffix = regexp.MustCompile(`-r\d+$`)

func orTask(repo string) string {
	if repo == "" {
		return "task's"
	}
	return repo
}

// taskContext tells a new session which task it joins, and that the folder has the earlier work.
func taskContext(t task.Task) string {
	return fmt.Sprintf("You take over task %s (%s). Its first prompt was:\n\n%s\n\n"+
		"Earlier sessions already worked on it in this folder.\n\n", t.ID, t.Title, t.Prompt)
}

// freshPrompt is what a new session that gets the tweak is told: the task, then the change.
func freshPrompt(t task.Task, tweak string) string {
	return taskContext(t) + "Look at what is there first. Then do this:\n\n" + tweak
}

// FinishPlans marks a plan task done once its goal folder has a PLAN.md: you approved the plan.
func (r Runner) FinishPlans(tasks []task.Task) {
	for i, t := range tasks {
		if t.Kind == "plan" && t.Status != "done" && goal.Read(config.ExpandHome(t.Dir)).Planned {
			if r.SetStatus(t.ID, "done") == nil {
				tasks[i].Status = "done"
			}
		}
	}
}

// Blocked says why a goal or plan task must not start a new session now, or "". Two sessions of one goal
// would write the same progress files.
func (r Runner) Blocked(t task.Task, sessions []claudecli.Session) string {
	if !t.Tutor() {
		return ""
	}
	if t.Kind == "plan" && goal.Read(config.ExpandHome(t.Dir)).Planned {
		return fmt.Sprintf("%s: the plan is already made. To change it, send \"replan\" in a goal session", t.ID)
	}
	if t.Kind == "goal" {
		if p, ok := r.PlanOf(t); ok && p.Status != "done" {
			return fmt.Sprintf("%s has no plan yet: finish its plan task %s first", t.ID, p.ID)
		}
	}
	state := map[string]string{}
	for _, s := range sessions {
		state[s.SessionID] = s.State
	}
	runs, _ := r.Store.ReadRuns(t.ID)
	for i := len(runs) - 1; i >= 0; i-- {
		st := state[runs[i].SessionID]
		// a plan that waits for your "approve" is done with its turn, but still the plan you are making
		if st == "working" || st == "blocked" || t.Kind == "plan" && st == "done" {
			return fmt.Sprintf("%s run %d is still open: answer it, or stop it first", t.ID, runs[i].Run)
		}
	}
	return ""
}

// PlanOf is the plan task of goal t, if it has one.
func (r Runner) PlanOf(t task.Task) (task.Task, bool) {
	tasks, _, _ := r.Store.List()
	for _, p := range tasks {
		if p.Kind == "plan" && p.Goal == t.ID {
			return p, true
		}
	}
	return task.Task{}, false
}

// Delete removes task t for good: its sessions are stopped and leave Claude's list, then its runs, reports
// and file go. A goal takes its plan task with it; the goal folder stays. kept counts the sessions Claude
// would not remove (a worktree with unpushed work); their chats stay in Claude.
func (r Runner) Delete(t task.Task) (kept int, err error) {
	all := []task.Task{t}
	if t.Kind == "goal" {
		if p, ok := r.PlanOf(t); ok {
			all = append(all, p)
		}
	}
	sessions, err := r.Claude.Agents()
	if err != nil {
		return 0, err
	}
	for _, x := range all {
		runs, _ := r.Store.ReadRuns(x.ID)
		mine := map[string]bool{}
		for _, run := range runs {
			mine[run.SessionID] = run.SessionID != ""
		}
		for _, s := range sessions {
			if !mine[s.SessionID] {
				continue
			}
			if live(s) {
				r.Claude.Stop(s.ID) // rm below says if this failed
			}
			if r.Claude.Rm(s.ID) != nil {
				kept++
			}
		}
		reportFile, headsUp := report.Paths(r.Cfg.TasksDir, x.ID)
		for _, f := range []string{reportFile, headsUp} {
			if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
				return kept, err
			}
		}
		if err := r.Store.Delete(x); err != nil {
			return kept, err
		}
	}
	return kept, nil
}

// SetStatus writes the status of a task. It reads the file again, so changes made since are kept.
func (r Runner) SetStatus(id, status string) error {
	t, err := r.Store.Get(id)
	if err != nil || t.Status == status {
		return err
	}
	t.Status = status
	return r.Store.Save(&t)
}

func (r Runner) launch(t task.Task, trigger, fork string, sessions []claudecli.Session) (task.Run, error) {
	targets, err := r.folders(t)
	if err != nil {
		return task.Run{}, err
	}
	runs, _ := r.Store.ReadRuns(t.ID)
	base := ""
	for _, x := range runs {
		if x.SessionID != "" {
			base = x.SessionID
		}
	}
	if fork != "" {
		t.Start, base, t.BaseSession = "fork", fork, ""
	}
	if t.BaseSession != "" {
		base = t.BaseSession
	}
	resuming := t.Start == "resume" || t.Start == "fork"
	if resuming {
		targets = targets[:1] // a resume or a fork is one session
	}
	n := r.Working(sessions)
	for _, s := range sessions {
		if s.SessionID == base && live(s) && t.Start == "resume" {
			return task.Run{}, errors.New("the base session is still working; use start: fork or wait")
		}
	}
	if r.Cfg.MaxLiveSessions > 0 && n+len(targets) > r.Cfg.MaxLiveSessions {
		return task.Run{}, fmt.Errorf("%d orch sessions are already working and this run needs %d more (max_live_sessions = %d)", n, len(targets), r.Cfg.MaxLiveSessions)
	}
	run := r.Store.NextRun(t.ID)
	if resuming {
		spec := r.Spec(t, run, base)
		for _, x := range runs {
			if x.SessionID == base && x.Dir != "" {
				if x.Dir != targets[0].Dir {
					spec.Isolate = false // the run's folder is a worktree orch made; isolation would make another
				}
				targets[0].Dir = x.Dir // continue in the same worktree
			}
		}
		return r.start(t, run, trigger, target{Dir: targets[0].Dir, Name: spec.Name, Repo: targets[0].Repo}, spec, "")
	}
	return r.startAll(t, run, trigger, targets)
}

// startAll names the targets, makes their worktrees, then starts the sessions. The lead (the first target)
// starts last, so the others already exist when it looks for them. A failure part way undoes the whole run.
func (r Runner) startAll(t task.Task, run int, trigger string, targets []target) (task.Run, error) {
	h := hash()
	var made []target // worktrees made for this run, with their repo folder in Repo
	seen := map[string]bool{}
	for i := range targets {
		x := &targets[i]
		x.Name = t.SessionName(run)
		if x.Repo != "" {
			x.Name = strings.Join(slices.DeleteFunc([]string{x.Prefix, task.Slug(t.Title), h}, func(s string) bool { return s == "" }), "-")
		}
		if seen[x.Name] { // two repos with no prefix: sessions find each other by name, so names must differ
			x.Name = x.Repo + "-" + x.Name
		}
		seen[x.Name] = true
		if x.Repo != "" {
			if x.Layout == "" {
				x.Layout = DetectLayout(x.Dir)
			}
			// layout "clone" on a folder that is not a git repo (a notes folder) runs in place
			if x.Layout == LayoutBare || (x.Layout == LayoutClone && t.Isolate && DetectLayout(x.Dir) != "") {
				dir, err := NewWorktree(x.Layout, x.Dir, x.Name)
				if err != nil {
					return task.Run{}, r.undo(t, run, targets, made, err)
				}
				made = append(made, target{Repo: x.Dir, Dir: dir, Name: x.Name})
				x.Dir, x.Worktree = dir, true
			}
		}
	}
	var lead task.Run
	for i := len(targets) - 1; i >= 0; i-- {
		x := targets[i]
		spec := r.Spec(t, run, "")
		spec.Name = x.Name
		if x.Worktree {
			spec.Isolate = false // the folder already is its own worktree
		}
		if len(targets) > 1 {
			spec.Prompt = peerPrompt(t, targets, i)
		}
		line, err := r.start(t, run, trigger, x, spec, "")
		if err != nil {
			return task.Run{}, r.undo(t, run, targets, made, err)
		}
		lead = line
	}
	return lead, nil
}

// undo closes a run that failed part way: the sessions it started stop and leave Claude's list, its lines
// leave the runs file, and the new worktrees and their branches are removed. They hold no work yet.
// Sessions are found by name, so one that started but was not recorded is caught too.
func (r Runner) undo(t task.Task, run int, targets []target, made []target, cause error) error {
	if len(targets) < 2 && len(made) == 0 {
		return cause // one session: nothing else was started
	}
	names := map[string]bool{}
	for _, x := range targets {
		names[x.Name] = x.Name != ""
	}
	var left []string
	sessions, _ := r.Claude.Agents()
	for _, s := range sessions {
		if !names[s.Name] {
			continue
		}
		if live(s) {
			r.Claude.Stop(s.ID)
		}
		if err := r.Claude.Rm(s.ID); err != nil {
			left = append(left, "session "+s.ID)
		}
	}
	if err := r.Store.DropRun(t.ID, run); err != nil {
		left = append(left, "runs file: "+err.Error())
	}
	for _, w := range made {
		if _, err := sh(w.Repo, time.Minute, "git", "worktree", "remove", "--force", w.Dir); err != nil {
			left = append(left, "worktree "+w.Dir)
			continue
		}
		sh(w.Repo, 10*time.Second, "git", "branch", "-D", w.Name)
	}
	if len(left) > 0 {
		return fmt.Errorf("%w. The run was undone, except: %s", cause, strings.Join(left, ", "))
	}
	return fmt.Errorf("%w. The run was undone: its other sessions were stopped and its worktrees removed", cause)
}

// peerPrompt is what session i of a multi-repo run is told. The lead gets the task prompt and the names of the others.
func peerPrompt(t task.Task, targets []target, i int) string {
	lead := targets[0]
	if i != 0 {
		return fmt.Sprintf("You are the %s session of task %s (%s). The lead session is %s. "+
			"Do nothing until it sends you a message. Then do what it asks, in this folder only.", targets[i].Repo, t.ID, t.Title, lead.Name)
	}
	var b strings.Builder
	b.WriteString(t.Prompt + "\n\nThis task has more sessions, one per repo, each in its own folder. Send each one its instructions by session name. They wait for you:\n")
	for _, x := range targets[1:] {
		fmt.Fprintf(&b, "- %s (repo %s, folder %s)\n", x.Name, x.Repo, x.Dir)
	}
	return b.String()
}

// start runs one session and writes its line to the runs file, with the tweak prompt when there is one.
func (r Runner) start(t task.Task, run int, trigger string, x target, spec claudecli.Spec, tweak string) (task.Run, error) {
	started := time.Now().Add(-2 * time.Second)
	if err := r.Claude.StartBackground(x.Dir, spec); err != nil {
		return task.Run{}, err
	}
	id := "" // a resume goes on under the same session id
	if spec.Start == "resume" {
		id = spec.BaseSession
	}
	s, err := r.find(spec.Name, x.Dir, id, started)
	if err != nil {
		return task.Run{}, err
	}
	line := task.Run{Run: run, Trigger: trigger, SessionID: s.SessionID, ShortID: s.ID, Repo: x.Repo, Name: spec.Name, Dir: x.Dir, Prompt: tweak}
	return line, r.Store.AppendRun(t.ID, line)
}

// find looks for the session by id (a resume), then by name, then by newest in the same folder.
func (r Runner) find(name, dir, id string, since time.Time) (claudecli.Session, error) {
	var found claudecli.Session
	for i := 0; i < 5; i++ {
		sessions, err := r.Claude.Agents()
		if err != nil {
			return found, err
		}
		for _, s := range sessions {
			if id != "" && s.SessionID == id || s.Name == name {
				return s, nil
			}
			if s.Kind == "background" && s.Cwd == dir && s.StartedAt >= since.UnixMilli() && s.StartedAt > found.StartedAt {
				found = s
			}
		}
		if found.ID != "" {
			return found, nil
		}
		time.Sleep(time.Second)
	}
	return found, errors.New("session started, but it is not in `claude agents --json`; the run was not recorded")
}

// SessionRow is a run joined with the live state.
type SessionRow struct {
	task.Run
	State string // working | blocked | done | failed | stopped | "chat only"
}

// Sessions joins the runs file with `claude agents --json --all`.
func (r Runner) Sessions(t task.Task) ([]SessionRow, error) {
	runs, err := r.Store.ReadRuns(t.ID)
	if err != nil {
		return nil, err
	}
	all, err := r.Claude.Agents()
	if err != nil {
		return nil, err
	}
	state := map[string]string{}
	for _, s := range all {
		state[s.SessionID] = s.State
	}
	var rows []SessionRow
	for _, x := range runs {
		row := SessionRow{Run: x}
		switch {
		case x.Skipped != "":
			row.State = "skipped"
		case state[x.SessionID] != "":
			row.State = state[x.SessionID]
		default:
			row.State = "chat only"
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// Pick finds the run to use: run number, or the latest one with a session.
func (r Runner) Pick(t task.Task, run int) (task.Run, error) {
	runs, err := r.Store.ReadRuns(t.ID)
	if err != nil {
		return task.Run{}, err
	}
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].SessionID != "" && (run == 0 || runs[i].Run == run) {
			return runs[i], nil
		}
	}
	return task.Run{}, fmt.Errorf("task %s has no matching session; run it first", t.ID)
}
