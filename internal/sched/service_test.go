package sched

import (
	"strings"
	"testing"
)

func TestServiceFiles(t *testing.T) {
	unit := ServiceFile("linux", "/home/u/.local/bin/orch", "/a:/b", "/cfg")
	for _, want := range []string{"ExecStart=/home/u/.local/bin/orch daemon", `PATH=/a:/b"`, "CLAUDE_CONFIG_DIR=/cfg", "KillMode=process"} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit missing %q", want)
		}
	}
	plist := ServiceFile("darwin", "/x/orch", "/a:/b&c", "")
	for _, want := range []string{"<string>daemon</string>", "AbandonProcessGroup", "/a:/b&amp;c"} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist missing %q", want)
		}
	}
	if SavedPath(unit) != "/a:/b" || SavedPath(plist) != "/a:/b&amp;c" {
		t.Errorf("SavedPath: %q %q", SavedPath(unit), SavedPath(plist))
	}
}
