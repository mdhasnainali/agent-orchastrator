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
