package vault

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local)

func fixture(t *testing.T) string {
	root := t.TempDir()
	daily := filepath.Join(root, DailyDir)
	tracks := filepath.Join(root, TracksDir)
	os.MkdirAll(daily, 0o755)
	os.MkdirAll(tracks, 0o755)
	os.WriteFile(filepath.Join(daily, "2026-12-14.md"), []byte("---\ntype: daily\n---\n## 🎯 Plan\n- [ ] one #task 📅 2026-12-15\n- [x] two\n\n## 💼 Job\n- [ ] not mine\n"), 0o644)
	for name, body := range map[string]string{
		"Learn Go":   "---\ntrack: active\nnext: \"Warm-up quiz, then lesson 4\"\n---\nbody\n",
		"Learn Rust": "---\ntrack: parked\nnext: later\n---\n- [ ] dated 📅 2026-12-16\n",
		"A Note":     "---\ntitle: no track\n---\n",
	} {
		os.WriteFile(filepath.Join(tracks, name+".md"), []byte(body), 0o644)
	}
	return root
}

func TestTracksAndItems(t *testing.T) {
	root := fixture(t)
	tr := Tracks(root)
	if len(tr) != 2 || tr[0].Name != "Learn Go" || tr[0].Next != "Warm-up quiz, then lesson 4" {
		t.Fatalf("tracks = %+v", tr)
	}
	open := Open(Items(root, now))
	dated := 0
	for _, it := range open {
		if !it.Due.IsZero() {
			dated++
		}
	}
	if len(open) != 3 || dated != 2 {
		t.Errorf("open = %d dated = %d", len(open), dated)
	}
}

func TestAddAndTick(t *testing.T) {
	root := fixture(t)
	if err := AddPersonal(root, "call the bank", time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local), now); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(root, DailyDir, "2026-12-14.md"))
	want := "- [x] two\n- [ ] call the bank #task 📅 2026-12-20\n\n## 💼 Job"
	if !strings.Contains(string(data), want) {
		t.Fatalf("note:\n%s", data)
	}
	var target Item
	for _, it := range Items(root, now) {
		if strings.HasPrefix(it.Text, "call the bank") {
			target = it
		}
	}
	if err := Tick(target, now); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(target.File)
	if !strings.Contains(string(data), "- [x] call the bank #task 📅 2026-12-20 ✅ 2026-12-14") {
		t.Fatalf("not ticked:\n%s", data)
	}
	if err := Tick(target, now); err == nil {
		t.Error("ticking a changed line must fail")
	}
	if err := AddPersonal(root, "x", time.Time{}, now.AddDate(0, 0, 1)); err == nil {
		t.Error("missing note must fail")
	}
}

func TestWarnings(t *testing.T) {
	root := fixture(t)
	if w := Warnings(root, now); len(w) != 0 {
		t.Errorf("warnings = %v", w)
	}
	for i := 0; i < 3; i++ {
		AddPersonal(root, "x", time.Time{}, now)
	}
	if w := Warnings(root, now); len(w) != 1 || !strings.Contains(w[0], "at most 3") {
		t.Errorf("warnings = %v", w)
	}
}
