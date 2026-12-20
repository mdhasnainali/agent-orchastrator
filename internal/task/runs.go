package task

import (
	"bufio"
	"encoding/json"
	"os"
	"time"
)

// Run is one line of the runs file. It holds ids, never chat text; a tweak run also keeps the prompt you typed.
type Run struct {
	At        string `json:"at"`
	Run       int    `json:"run,omitempty"`
	Trigger   string `json:"trigger"`
	SessionID string `json:"session_id,omitempty"`
	ShortID   string `json:"short_id,omitempty"`
	Repo      string `json:"repo,omitempty"` // repo name; empty for a task with no project
	Name      string `json:"name,omitempty"` // session name, also the branch name
	Dir       string `json:"dir,omitempty"`  // folder the session runs in (a worktree for project tasks)
	Skipped   string `json:"skipped,omitempty"`
	Prompt    string `json:"prompt,omitempty"` // tweak runs only: the new prompt; other runs got the task prompt
}

// ReadRuns returns all lines of the runs file. A missing file gives none.
func (s Store) ReadRuns(id string) ([]Run, error) {
	f, err := os.Open(s.RunsPath(id))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var runs []Run
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r Run
		if json.Unmarshal(sc.Bytes(), &r) == nil {
			runs = append(runs, r)
		}
	}
	return runs, sc.Err()
}

// NextRun is the highest run number plus one.
func (s Store) NextRun(id string) int {
	runs, _ := s.ReadRuns(id)
	max := 0
	for _, r := range runs {
		if r.Run > max {
			max = r.Run
		}
	}
	return max + 1
}

// DropRun removes the lines of run n, for a run that failed part way.
func (s Store) DropRun(id string, n int) error {
	runs, err := s.ReadRuns(id)
	if err != nil {
		return err
	}
	var keep []byte
	for _, r := range runs {
		if r.Run != n {
			line, err := json.Marshal(r)
			if err != nil {
				return err
			}
			keep = append(append(keep, line...), '\n')
		}
	}
	path := s.RunsPath(id)
	if err := os.WriteFile(path+".tmp", keep, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// AppendRun adds one line.
func (s Store) AppendRun(id string, r Run) error {
	if r.At == "" {
		r.At = time.Now().Format(time.RFC3339)
	}
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(s.RunsPath(id), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}
