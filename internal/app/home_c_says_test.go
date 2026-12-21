package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestCOnHomeSaysWhereCWorks(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	if e.m.one.overlay != ovHome {
		t.Fatalf("a launch should open Home, got %q", e.m.one.overlay.name())
	}
	pressDrawn(e.m, "c")
	s := screenText(e.m)
	if e.m.one.overlay != ovHome || e.m.line.open() || !strings.Contains(s, "c starts an agent on the list: Enter on agents, or Esc") {
		t.Fatalf("c on Home: overlay %q, notice %q\n%s", e.m.one.overlay.name(), e.m.notice, s)
	}
}
