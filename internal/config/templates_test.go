package config

import "testing"

func TestTemplates(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if n := Templates(); len(n) != 0 {
		t.Fatal(n)
	}
	written, err := InstallDefaultTemplates()
	if err != nil || len(written) != 2 {
		t.Fatalf("%v %v", written, err)
	}
	if again, _ := InstallDefaultTemplates(); len(again) != 0 {
		t.Errorf("must not overwrite: %v", again)
	}
	if text, err := Template("morning-brief"); err != nil || text == "" {
		t.Errorf("%q %v", text, err)
	}
	if _, err := Template("../../etc/passwd"); err == nil {
		t.Error("path escape must fail")
	}
}

func TestProjectRepos(t *testing.T) {
	cfg := Config{Projects: map[string]Project{
		"one": {Path: "/x/one"},
		"abc": {Repos: map[string]Repo{"fe": {Path: "/x/fe", Prefix: "fe"}, "be": {Path: "/x/be"}}},
	}}
	one, _ := cfg.Project("one")
	if names := one.RepoNames(); len(names) != 1 || names[0] != MainRepo || one.Repos[MainRepo].Path != "/x/one" {
		t.Errorf("path shorthand: repos = %+v", one.Repos)
	}
	abc, _ := cfg.Project("abc")
	if names := abc.RepoNames(); len(names) != 2 || names[0] != "be" || names[1] != "fe" {
		t.Errorf("RepoNames = %v, want [be fe]", names)
	}
}
