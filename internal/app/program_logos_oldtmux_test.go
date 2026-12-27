package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestATmuxTooOldForLogosSaysWhichVersionIsNeeded(t *testing.T) {
	p := &logoPane{unknown: true, clients: []string{kittyOnArbor}}
	m, _ := logoPaneModel(t, p)
	_, msg := logoLookOnce(t, m)
	logoShows(t, m, msg)
	const want = "logos in tmux need 3.3 or later"
	if ui.LogoNote() != want || !strings.Contains(m.startNotice, want) {
		t.Errorf("note %q, notice %q", ui.LogoNote(), m.startNotice)
	}
}
