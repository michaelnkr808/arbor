package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

func TestBackendsTabSaysNotInstalledWhenNoCodexOnPath(t *testing.T) {
	old := common.CodexStatus
	common.CodexStatus = realCodexStatus
	t.Cleanup(func() { common.CodexStatus = old })
	t.Setenv("PATH", t.TempDir())
	e := newHomeEnv(t, true, keys.DefaultSettings())
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	goView(e.m, common.ViewAgents)
	feed(e.m, openSettings(e.m))
	goTab(t, e.m, settingsview.TabBackends)
	text := pageText(e.m)
	if !strings.Contains(text, "Codex: not installed") || strings.Contains(text, "not logged in") {
		t.Errorf("backends tab:\n%s", text)
	}
}
