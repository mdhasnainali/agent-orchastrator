package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T, file string) (string, string) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	os.MkdirAll(ConfigDir(), 0o755)
	if file != "" {
		os.WriteFile(Path(), []byte(file), 0o644)
	}
	return t.TempDir(), t.TempDir()
}

func TestSaveEditDeleteProject(t *testing.T) {
	be, fe := setup(t, "# my config\nmax_live_sessions: 5 # keep\nprojects:\n  old:\n    path: /tmp\n")
	p := Project{Model: "sonnet", Repos: map[string]Repo{
		"be": {Path: be},
		"fe": {Path: fe, Prefix: "fe", Remote: "git@github.com:you/fe.git"},
	}}
	name, err := SaveProject("", "abc", p)
	if err != nil || name != "abc" {
		t.Fatalf("SaveProject = %q, %v", name, err)
	}
	data, _ := os.ReadFile(Path())
	if !strings.Contains(string(data), "# my config") || !strings.Contains(string(data), "max_live_sessions: 5 # keep") {
		t.Errorf("comments or other keys lost:\n%s", data)
	}
	cfg, err := Load()
	abc, ok := cfg.Project("abc")
	if err != nil || !ok || abc.Repos["fe"].Prefix != "fe" || abc.Repos["fe"].Remote != "git@github.com:you/fe.git" || abc.Model != "sonnet" || len(cfg.Projects) != 2 {
		t.Fatalf("after save: %+v, %v", cfg.Projects, err)
	}

	// rename: the old name goes away
	if _, err := SaveProject("abc", "xyz", abc); err != nil {
		t.Fatal(err)
	}
	if cfg, _ = Load(); len(cfg.Projects) != 2 || cfg.Projects["abc"].Repos != nil || cfg.Projects["xyz"].Repos == nil {
		t.Errorf("rename: %+v", cfg.Projects)
	}

	if err := DeleteProject("xyz"); err != nil {
		t.Fatal(err)
	}
	if cfg, _ = Load(); len(cfg.Projects) != 1 {
		t.Errorf("delete: %+v", cfg.Projects)
	}
	if data, _ := os.ReadFile(Path()); strings.Contains(string(data), "xyz") || !strings.Contains(string(data), "# my config") {
		t.Errorf("delete must remove the entry and keep the rest:\n%s", data)
	}
	if DeleteProject("xyz") == nil {
		t.Error("a deleted project cannot be deleted again")
	}
	if _, err := SaveProject("", "xyz", abc); err != nil { // the name is free again
		t.Fatal(err)
	}
	if cfg, _ = Load(); len(cfg.Projects) != 2 {
		t.Errorf("save over a deleted project: %+v", cfg.Projects)
	}
}

// The tasks folder moves once from the data folder to the config folder.
func TestMoveOldTasks(t *testing.T) {
	setup(t, "")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	old := filepath.Join(DataDir(), "tasks")
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "t1-a.md"), []byte("x"), 0o644)
	cfg, err := Load()
	if err != nil || cfg.TasksDir != filepath.Join(ConfigDir(), "tasks") {
		t.Fatalf("tasks dir %s, %v", cfg.TasksDir, err)
	}
	if _, err := os.Stat(filepath.Join(cfg.TasksDir, "t1-a.md")); err != nil {
		t.Fatal("the task file did not move:", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("the old folder must be gone")
	}
}

func TestValidateProjectProblems(t *testing.T) {
	dir, _ := setup(t, "projects:\n  taken:\n    path: /tmp\n")
	repo := func(r Repo) Project { return Project{Repos: map[string]Repo{"a": r}} }
	cases := []struct {
		name         string
		p            Project
		want, repo   string
		field        string
		saveNotCheck bool
	}{
		{"bad name", repo(Repo{Path: dir}), "name:", "", "name", false},
		{"x", Project{}, "add a path", "", "", false},
		{"x", repo(Repo{Path: "/nope/not/here"}), "does not exist", "a", "path", false},
		{"x", repo(Repo{Path: ""}), "path is empty", "a", "path", false},
		{"x", Project{Path: dir, Repos: repo(Repo{Path: dir}).Repos}, "either path or repos", "", "", false},
		{"x", repo(Repo{Path: dir, Layout: "weird"}), "layout", "a", "layout", false},
		{"x", repo(Repo{Path: dir, Prefix: "a b"}), "prefix", "a", "prefix", false},
		{"x", repo(Repo{Path: "/nope", Remote: "--upload-pack=x"}), "git URL", "a", "remote", false},
		{"x", repo(Repo{Path: "/nope", Remote: "a b"}), "git URL", "a", "remote", false},
		{"taken", repo(Repo{Path: dir}), "already exists", "", "", true},
	}
	for _, c := range cases {
		var err error
		if c.saveNotCheck {
			_, err = SaveProject("", c.name, c.p)
		} else {
			err = ValidateProject(c.name, c.p, true)
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want %q", c.name, err, c.want)
			continue
		}
		var pp *ProjectProblem
		if c.field != "" && (!errors.As(err, &pp) || pp.Repo != c.repo || pp.Field != c.field) {
			t.Errorf("%s: problem = %+v, want repo %q field %q", c.name, pp, c.repo, c.field)
		}
	}
	// A remote makes a missing folder fine (a clone makes it), and the disk check can be off.
	if err := ValidateProject("x", repo(Repo{Path: "/nope/new", Remote: "git@github.com:you/a.git"}), true); err != nil {
		t.Errorf("remote with a missing folder: %v", err)
	}
	if err := ValidateProject("x", repo(Repo{Path: "/nope/new"}), false); err != nil {
		t.Errorf("disk check off: %v", err)
	}
}

func TestNeedsClone(t *testing.T) {
	full, empty := t.TempDir(), t.TempDir()
	os.WriteFile(full+"/f", nil, 0o644)
	for _, c := range []struct {
		r    Repo
		want bool
	}{
		{Repo{Path: full, Remote: "u"}, false},
		{Repo{Path: empty, Remote: "u"}, true},
		{Repo{Path: full + "/new", Remote: "u"}, true},
		{Repo{Path: empty}, false},
	} {
		if got := c.r.NeedsClone(); got != c.want {
			t.Errorf("%+v: NeedsClone = %v, want %v", c.r, got, c.want)
		}
	}
}

func TestSaveCreatesFile(t *testing.T) {
	dir, _ := setup(t, "")
	os.Remove(Path())
	if _, err := SaveProject("", "first", Project{Repos: map[string]Repo{"main": {Path: dir}}}); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := Load(); len(cfg.Projects) != 1 {
		t.Errorf("projects = %+v", cfg.Projects)
	}
}
