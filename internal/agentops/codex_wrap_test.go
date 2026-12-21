package agentops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A start for a person with a notify of their own at the top of Codex's
// config.toml gives the agent a report Arbor's desk made for it (the desk's
// own choice, tmuxdesk Desk.StartReport), so in a shared folder w pauses it
// and resumes it in its own conversation.
func TestAPersonsOwnNotifyLeavesPauseAndResumeWorkingInASharedFolder(t *testing.T) {
	r, _, b := pausedInTheFolder(t)
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		t.Fatal("the rig gave Codex no folder of its own")
	}
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte("notify = [\"/opt/notify me\", \"--done\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	desk := &tmuxdesk.Desk{ReportExe: filepath.Join(t.TempDir(), "arbor"), ReportHome: r.h.ws.Home()}
	given, words, _ := desk.StartReport(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Dir: r.repo}, filepath.Join(t.TempDir(), "codex"))
	if given.Own || given.Name == "" || len(words) != 2 || !strings.Contains(words[1], "\"--\",\"/opt/notify me\",\"--done\"]") {
		t.Fatalf("the desk gave %+v %q for a person with a notify of their own", given, words)
	}
	if _, _, ok := workspace.Open(r.h.ws.Home()).TurnReportOf(given.Name); ok {
		t.Fatal("a report before any turn")
	}
	r.st.host = &reportingHost{fakeHost: r.h, next: given}
	r.h.cursor = b.ID
	drain(t, r.st, r.st.PauseOrResume())
	if b.Paused || b.ReportAs != given.Name || b.ReportOwn {
		t.Fatalf("resumed: paused %v, report %q own %v (%q)", b.Paused, b.ReportAs, b.ReportOwn, r.h.notice)
	}
	if why := tracking.SharedFolderRefusal(b); why != "" {
		t.Errorf("refused in the shared folder: %q", why)
	}
	if _, why := r.st.planPause(b, false); why != "" {
		t.Errorf("w: %q", why)
	}
	if n := len(r.h.resumes); n != 1 || r.h.resumes[0].Runtime != "codex" {
		t.Errorf("starts %+v", r.h.resumes)
	}
}
