package form

import (
	"strings"
	"testing"

	"charm.land/huh/v2"
)

func TestCancelHintInFooter(t *testing.T) {
	var s string
	f := cancelable(huh.NewForm(huh.NewGroup(huh.NewInput().Value(&s))))
	f.Init()
	if v := f.View(); !strings.Contains(v, "esc cancel") {
		t.Fatalf("footer has no cancel hint:\n%s", v)
	}
}
