package task

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	in := Task{ID: "T1", Title: "Fix flaky test", Model: "sonnet", Permission: "dontAsk",
		AllowedTools: []string{"Read", "Bash(git *)"}, Isolate: true, Enabled: true, Prompt: "line one\n\nline two"}
	data, err := in.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Parse(data)
	if err != nil || !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip differs:\n%+v\n%+v\n%v", in, out, err)
	}
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{"no frontmatter", "---\nid: T1\n", "---\ntitle: x\n---\nbody\n", "---\nid: [\n---\n"} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestStoreIDsAndRuns(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	a := Task{Title: "First one", Prompt: "p"}
	b := Task{Title: "Second", Prompt: "p"}
	if err := s.Save(&a); err != nil || a.ID != "T1" {
		t.Fatalf("a: %v %+v", err, a)
	}
	if err := s.Save(&b); err != nil || b.ID != "T2" {
		t.Fatalf("b: %v %+v", err, b)
	}
	// A broken file still holds its number, so the id is not reused.
	os.WriteFile(filepath.Join(s.Dir, "t9-broken.md"), []byte("garbage"), 0o644)
	if id := s.NextID(); id != "T10" {
		t.Errorf("NextID = %s, want T10", id)
	}
	tasks, bad, _ := s.List()
	if len(tasks) != 2 || len(bad) != 1 {
		t.Errorf("tasks=%d bad=%d", len(tasks), len(bad))
	}
	if got, err := s.Get("t2"); err != nil || got.Title != "Second" {
		t.Errorf("Get: %v %+v", err, got)
	}
	// A new title renames the file and removes the old one.
	a.Title = "Renamed"
	if err := s.Save(&a); err != nil {
		t.Fatal(err)
	}
	if tasks, _, _ := s.List(); len(tasks) != 2 {
		t.Errorf("rename left %d tasks", len(tasks))
	}
	if n := s.NextRun("T1"); n != 1 {
		t.Errorf("NextRun = %d", n)
	}
	s.AppendRun("T1", Run{Run: 1, Trigger: "manual", SessionID: "x", ShortID: "x"})
	s.AppendRun("T1", Run{Trigger: "schedule", Skipped: "busy"})
	if n := s.NextRun("T1"); n != 2 {
		t.Errorf("NextRun = %d, want 2", n)
	}
}

// Delete removes the task file and its runs file, and its id is not used again.
func TestDeleteRemoves(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	keep, tk := Task{Title: "Keep", Prompt: "p"}, Task{Title: "Book", Prompt: "p"}
	s.Save(&keep)
	s.Save(&tk)
	s.AppendRun(tk.ID, Run{Run: 1, Trigger: "manual"})
	if err := s.Delete(tk); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{tk.Path, s.RunsPath(tk.ID)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s must be gone, stat err = %v", p, err)
		}
	}
	if tasks, _, _ := s.List(); len(tasks) != 1 || tasks[0].ID != keep.ID {
		t.Errorf("only the other task must stay: %+v", tasks)
	}
	if got := s.NextID(); got != "T3" {
		t.Errorf("NextID = %s, want T3: the id of a deleted task must not be used again", got)
	}
}

// A file an old version marked deleted stays hidden.
func TestOldSoftDeleteHidden(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	tk := Task{Title: "Old", Prompt: "p", Deleted: "2026-01-01"}
	s.Save(&tk)
	if tasks, _, _ := s.List(); len(tasks) != 0 {
		t.Errorf("a soft-deleted file must stay hidden: %+v", tasks)
	}
}
