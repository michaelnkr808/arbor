package agentops

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tracking"
)

func TestRNamesTheConversationsAnAntigravityAgentMayHaveBeenIn(t *testing.T) {
	since := sessionBegan.Add(time.Minute)
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	paneStarted(r)
	r.child.StoppedByRestart = true
	agyWrite(t, filepath.Join(agy, "cache", "last_conversations.json"), `{"/elsewhere": "`+agyOther+`"}`, since)
	for _, id := range []string{agyConv, agyOther} {
		agyWrite(t, filepath.Join(agy, "conversations", id+".db"), "", since)
	}
	drain(t, r.st, r.st.beginRestoreAll())
	r.h.restoreRes = &RestoreResult{Pane: tracking.Pane{Session: r.child.Process.TmuxSession, ID: "%88", First: tracking.Proc{PID: 8888}}, Fresh: true}
	drain(t, r.st, r.st.RestoreKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}))
	checkStartedNew(t, r)
	log := strings.Join(r.h.events, "\n")
	if !strings.Contains(log, "one may be its own: "+agyConv+" (agy --conversation ID") || strings.Contains(log, agyOther) {
		t.Errorf("log %q", log)
	}
}
