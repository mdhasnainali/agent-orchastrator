package form

import (
	"errors"
	"strings"
	"testing"

	"orch/internal/config"
)

func projectCfg() config.Config {
	return config.Config{Models: []string{"sonnet", "claude-sonnet-5-5"}, Projects: map[string]config.Project{
		"abc": {Model: "sonnet", Repos: map[string]config.Repo{
			"be": {Path: "/x/be"}, "fe": {Path: "/x/fe", Prefix: "fe", Remote: "git@h:o/fe.git", Layout: "bare"}}},
	}}
}

func fieldOf(err error) string {
	var p *Problem
	if errors.As(err, &p) {
		return p.Field
	}
	return ""
}

func TestProjectFormLoadsAndBuilds(t *testing.T) {
	f := NewProject(projectCfg(), "abc", nil)
	f.Demo = true
	if f.Repos != 2 || f.Dirty() {
		t.Fatalf("repos=%d dirty=%v", f.Repos, f.Dirty())
	}
	name, p := f.Build()
	if name != "abc" || p.Model != "sonnet" || p.Repos["fe"].Remote != "git@h:o/fe.git" || p.Repos["fe"].Layout != "bare" || p.Repos["be"].Remote != "" {
		t.Fatalf("build = %q %+v", name, p)
	}
	// local source drops the URL, even if one was typed before
	f.Set(RepoID(1, "source"), "local")
	if _, p = f.Build(); p.Repos["fe"].Remote != "" {
		t.Error("a local repo has no remote")
	}
	// remote repos show a URL row, local ones do not
	has := func(id string) bool {
		for _, fl := range f.Fields() {
			if fl.ID == id {
				return true
			}
		}
		return false
	}
	if has(RepoID(1, "remote")) || !has(RepoID(1, "layout")) {
		t.Error("URL row must follow the Source choice")
	}
	f.Set(RepoID(1, "source"), "remote")
	if !has(RepoID(1, "remote")) {
		t.Error("remote source needs a URL row")
	}
}

func TestProjectFormAddRemoveRepos(t *testing.T) {
	f := NewProject(projectCfg(), "abc", nil)
	if id := f.Do(addRepo); id != RepoID(2, "name") || f.Repos != 3 || !f.Dirty() {
		t.Fatalf("add: id=%s repos=%d", id, f.Repos)
	}
	f.Set(RepoID(2, "name"), "ops")
	f.Do(RepoID(0, "remove")) // be goes away, fe and ops move up
	_, p := f.Build()
	if f.Repos != 2 || p.Repos["be"].Path != "" || p.Repos["fe"].Prefix != "fe" || len(p.Repos) != 2 {
		t.Fatalf("after remove: %d repos %+v", f.Repos, p.Repos)
	}
	if _, ok := f.Vals[RepoID(2, "name")]; ok {
		t.Error("the last repo's values must be gone")
	}
	f.Do(RepoID(0, "remove"))
	f.Do(RepoID(0, "remove")) // the last repo cannot be removed
	if f.Repos != 1 {
		t.Errorf("repos=%d, want 1", f.Repos)
	}
	for _, fl := range f.Fields() {
		if strings.HasSuffix(fl.ID, ".remove") {
			t.Error("a single repo has no Remove button")
		}
	}
}

func TestProjectFormChecks(t *testing.T) {
	dir := t.TempDir()
	f := NewProject(config.Config{Models: []string{"sonnet"}}, "", nil)
	// one repo, no repo name: it is called main
	f.Set("name", "app")
	f.Set(RepoID(0, "path"), dir)
	if err := f.Check(); err != nil {
		t.Fatal(err)
	}
	if _, p := f.Build(); p.Repos[config.MainRepo].Path != dir {
		t.Errorf("repos = %+v", p.Repos)
	}
	cases := []struct {
		set   map[string]string
		field string
	}{
		{map[string]string{"name": "bad name"}, "name"},
		{map[string]string{RepoID(0, "path"): "/nope/none"}, RepoID(0, "path")},
		{map[string]string{RepoID(0, "source"): "remote"}, RepoID(0, "remote")},
		{map[string]string{RepoID(0, "source"): "remote", RepoID(0, "remote"): "-oProxy=x"}, RepoID(0, "remote")},
		{map[string]string{RepoID(0, "prefix"): "a b"}, RepoID(0, "prefix")},
		{map[string]string{"model_family": "__other"}, "model_custom"},
	}
	for _, c := range cases {
		g := NewProject(config.Config{Models: []string{"sonnet"}}, "", nil)
		g.Set("name", "app")
		g.Set(RepoID(0, "path"), dir)
		for k, v := range c.set {
			g.Set(k, v)
		}
		if got := fieldOf(g.Check()); got != c.field {
			t.Errorf("%v: problem on %q, want %q (%v)", c.set, got, c.field, g.Check())
		}
	}
	// a remote repo with a missing folder is fine: the clone makes the folder
	g := NewProject(config.Config{Models: []string{"sonnet"}}, "", nil)
	g.Set("name", "app")
	g.Set(RepoID(0, "source"), "remote")
	g.Set(RepoID(0, "remote"), "git@github.com:you/app.git")
	g.Set(RepoID(0, "path"), dir+"/new")
	if err := g.Check(); err != nil {
		t.Errorf("remote with a new folder: %v", err)
	}
	// two repos with one name point at the second one
	g.AddRepo()
	g.Set(RepoID(0, "name"), "be")
	g.Set(RepoID(1, "name"), "be")
	if got := fieldOf(g.Check()); got != RepoID(1, "name") {
		t.Errorf("duplicate name: problem on %q", got)
	}
}

func TestProjectFormWorktrunkQuestion(t *testing.T) {
	// be has no layout in the config: the detect function answers for it. fe says bare.
	f := NewProject(projectCfg(), "abc", func(folder string) string { return map[string]string{"/x/be": "bare"}[folder] })
	if f.Vals[RepoID(0, "layout")] != "bare" || f.Vals[RepoID(1, "layout")] != "bare" {
		t.Fatalf("loaded layouts = %q, %q", f.Vals[RepoID(0, "layout")], f.Vals[RepoID(1, "layout")])
	}
	if g := NewProject(projectCfg(), "abc", nil); g.Vals[RepoID(0, "layout")] != "clone" {
		t.Errorf("no layout and nothing detected means No, got %q", g.Vals[RepoID(0, "layout")])
	}
	f.AddRepo()
	if f.Vals[RepoID(2, "layout")] != "clone" {
		t.Errorf("a new repo starts at No, got %q", f.Vals[RepoID(2, "layout")])
	}
	for _, fl := range f.Fields() {
		if fl.ID == RepoID(2, "layout") {
			if fl.Label != "Worktrunk" || len(fl.Opts) != 2 || fl.Opts[0].Label != "Yes" || fl.Opts[1].Label != "No" {
				t.Fatalf("worktrunk row = %+v", fl)
			}
			f.Step(fl, -1)
			if got := f.Vals[fl.ID]; got != "bare" {
				t.Errorf("Yes must mean the bare layout, got %q", got)
			}
			f.Step(fl, 1)
			if got := f.Vals[fl.ID]; got != "clone" {
				t.Errorf("No must mean the clone layout, got %q", got)
			}
			return
		}
	}
	t.Fatal("every repo asks the Worktrunk question")
}
