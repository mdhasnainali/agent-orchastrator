// The starter config parses to exactly the defaults, and Init never overwrites a file.
package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestStarterMatchesDefaults(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	made, err := Init()
	if err != nil || !made {
		t.Fatalf("made=%v err=%v", made, err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := defaults(); !reflect.DeepEqual(got, want) {
		t.Fatalf("starter gives\n%+v\nwant the defaults\n%+v", got, want)
	}
	os.WriteFile(Path(), []byte("max_live_sessions: 5\n"), 0o644)
	if made, err := Init(); made || err != nil {
		t.Fatalf("second Init: made=%v err=%v", made, err)
	}
	if data, _ := os.ReadFile(Path()); string(data) != "max_live_sessions: 5\n" {
		t.Fatalf("Init overwrote the file: %q", data)
	}
}

// A project saved from the Projects tab lands in the starter file, and the notes stay.
func TestSaveProjectIntoStarter(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := t.TempDir()
	if _, err := Init(); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveProject("", "shop", Project{Path: repo}); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if _, ok := cfg.Projects["shop"]; err != nil || !ok || cfg.MaxLiveSessions != 3 {
		t.Fatalf("err=%v projects=%v", err, cfg.Projects)
	}
	if data, _ := os.ReadFile(Path()); !strings.Contains(string(data), "# orch's own sessions that may work") {
		t.Fatalf("the notes are gone:\n%s", data)
	}
}
