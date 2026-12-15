package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"orch/internal/runner"
	"orch/internal/sched"
	"orch/internal/task"
)

func table() *tabwriter.Writer { return tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0) }

func listTasks(*cobra.Command, []string) error {
	r, err := load()
	if err != nil {
		return err
	}
	tasks, bad, err := r.Store.List()
	if err != nil {
		return err
	}
	w := table()
	fmt.Fprintln(w, "ID\tSTATUS\tSESSIONS\tSCHEDULE\tTITLE")
	for _, t := range tasks {
		runs, _ := r.Store.ReadRuns(t.ID)
		sched := t.Schedule
		if t.At != "" {
			sched = "at " + t.At
		}
		if sched != "" && !t.Enabled {
			sched += " (off)"
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\n", t.ID, t.Status, len(runs), sched, t.Title)
	}
	for _, b := range bad {
		fmt.Fprintf(w, "ERROR\t\t\t\t%s: %v\n", b.Path, b.Err)
	}
	return w.Flush()
}

func sessions(r runner.Runner, t task.Task, _ []string) error {
	rows, err := r.Sessions(t)
	if err != nil {
		return err
	}
	w := table()
	fmt.Fprintln(w, "RUN\tSTATE\tSTARTED\tTRIGGER\tSESSION\tNAME")
	for _, x := range rows {
		run := fmt.Sprint(x.Run.Run)
		if x.Run.Run == 0 {
			run = "-"
		}
		at := x.At
		if ts, err := time.Parse(time.RFC3339, x.At); err == nil {
			at = ts.Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", run, x.State, at, x.Trigger, x.ShortID, x.Name)
	}
	return w.Flush()
}

func open(r runner.Runner, t task.Task, args []string) error {
	n, err := runArg(args)
	if err != nil {
		return err
	}
	run, err := r.Pick(t, n)
	if err != nil {
		return err
	}
	all, err := r.Claude.Agents()
	if err != nil {
		return err
	}
	cmdArgs := []string{"--resume", run.SessionID} // chat only: Claude no longer lists it
	for _, s := range all {
		if s.SessionID == run.SessionID {
			cmdArgs = []string{"attach", s.ID}
		}
	}
	cmd := r.Claude.Interactive(cmdArgs...)
	if run.Dir != "" {
		cmd.Dir = run.Dir
	} else if dir, err := r.Dir(t); err == nil {
		cmd.Dir = dir
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func logs(r runner.Runner, t task.Task, args []string) error {
	n, err := runArg(args)
	if err != nil {
		return err
	}
	run, err := r.Pick(t, n)
	if err != nil {
		return err
	}
	out, err := r.Claude.Logs(run.ShortID)
	fmt.Print(out)
	return err
}

func stop(r runner.Runner, t task.Task, args []string) error {
	n, err := runArg(args)
	if err != nil {
		return err
	}
	run, err := r.Pick(t, n)
	if err != nil {
		return err
	}
	if err := r.Claude.Stop(run.ShortID); err != nil {
		return err
	}
	fmt.Println("stopped", run.ShortID)
	return nil
}

func lsAll(*cobra.Command, []string) error {
	r, err := load()
	if err != nil {
		return err
	}
	all, err := r.Claude.Agents()
	if err != nil {
		return err
	}
	owner := map[string]string{} // session id -> "T12 r3"
	tasks, _, _ := r.Store.List()
	for _, t := range tasks {
		runs, _ := r.Store.ReadRuns(t.ID)
		for _, x := range runs {
			if x.SessionID != "" {
				owner[x.SessionID] = fmt.Sprintf("%s r%d", t.ID, x.Run)
			}
		}
	}
	w := table()
	fmt.Fprintln(w, "STATE\tKIND\tTASK\tSESSION\tNAME")
	for _, s := range all {
		state := s.State
		if state == "" {
			state = s.Status
		}
		who := owner[s.SessionID]
		if who == "" {
			who = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", state, s.Kind, who, s.ID, s.Name)
	}
	return w.Flush()
}

func doctor(*cobra.Command, []string) error {
	r, err := load()
	if err != nil {
		return err
	}
	failed := false
	check := func(ok bool, good, bad string) {
		if ok {
			fmt.Println("ok    ", good)
		} else {
			fmt.Println("FAIL  ", bad)
			failed = true
		}
	}
	warn := func(msg string) { fmt.Println("warn  ", msg) }

	bin := r.Cfg.ClaudePath
	if bin == "" {
		bin = "claude"
	}
	path, lookErr := exec.LookPath(bin)
	check(lookErr == nil, "claude found: "+path, "claude not found on PATH; set claude_path in config.yaml")
	if lookErr == nil {
		out, err := exec.Command(path, "--version").Output()
		check(err == nil, "claude --version: "+strings.TrimSpace(string(out)), "claude --version failed")
		_, err = r.Claude.Agents()
		check(err == nil, "claude agents --json works", fmt.Sprint("claude agents --json failed: ", err))
	}
	if os.Getenv("ANTHROPIC_API_KEY") != "" {
		warn("ANTHROPIC_API_KEY is set. orch removes it for every claude it starts.")
	}
	cd := os.Getenv("CLAUDE_CONFIG_DIR")
	if cd == "" {
		home, _ := os.UserHomeDir()
		cd = home + "/.claude"
	}
	fmt.Println("info   Claude folder:", cd)
	if data, err := os.ReadFile(cd + "/settings.json"); err != nil || !strings.Contains(string(data), "cleanupPeriodDays") {
		warn("cleanupPeriodDays is not set in " + cd + "/settings.json. Claude deletes chats after 30 days. Raise it to keep history.")
	}
	if sched.Running() {
		fmt.Println("ok    ", "scheduler is running")
	} else {
		warn("scheduler is not running. Scheduled tasks will not start. Run `orch daemon install`.")
	}
	good, msg := checkService()
	check(good, msg, msg)
	if len(r.Cfg.Projects) == 0 {
		warn("no projects in config.yaml. Every task will need its own folder.")
	}
	for _, name := range r.Cfg.ProjectNames() {
		p, _ := r.Cfg.Project(name)
		for _, repo := range p.RepoNames() {
			x := p.Repos[repo]
			if st, err := os.Stat(x.Path); err != nil || !st.IsDir() {
				check(false, "", fmt.Sprintf("project %s, repo %s: path %s does not exist", name, repo, x.Path))
				continue
			}
			layout := x.Layout
			if layout == "" {
				layout = runner.DetectLayout(x.Path)
			}
			fmt.Printf("info   project %s, repo %s: %s\n", name, repo, map[string]string{runner.LayoutBare: "bare repo (worktrees made with wt)", runner.LayoutClone: "normal clone", "": "not a git repo"}[layout])
		}
	}
	_, bad, _ := r.Store.List()
	for _, b := range bad {
		warn(fmt.Sprintf("bad task file %s: %v", b.Path, b.Err))
	}
	fmt.Println("info   tasks folder:", r.Cfg.TasksDir)
	fmt.Println("info   Folders must be trusted once: run `claude` in each project and accept the question.")
	if failed {
		return fmt.Errorf("doctor found problems")
	}
	return nil
}
