package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestALeadOfAnotherProgramIsSeenThroughItsRowsFigure(t *testing.T) {
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{programs.IDCodex, programs.IDOpenCode} {
		k := programs.ByID(id)
		r := agentsview.RestartRow{Key: k.RowKey("cx"), Name: "cx", TmuxName: "cx", Runtime: k.Runtime, ProjectID: "p1", Cwd: "/w", SessionID: "s1"}
		s := leadSeenOf(r, "cx", "proj", tokens.Figure{Tokens: 85000, Window: 100000, LastActive: at})
		if s.Runtime != k.Runtime || !s.Seen.Equal(at) || !s.HasUsed || s.Used != 0.85 || s.Key != r.Key || s.Project != "proj" {
			t.Errorf("%s: %+v", k.Name, s)
		}
	}
	s := leadSeenOf(agentsview.RestartRow{Name: "boss"}, "boss", "proj", tokens.Figure{Tokens: 38000, LastActive: at})
	if s.HasUsed || !s.Seen.Equal(at) {
		t.Errorf("Claude Code's figure has no window: %+v", s)
	}
}

func TestTheBriefNudgeGoesToALeadOfAnyProgram(t *testing.T) {
	now := time.Now()
	for _, id := range []string{programs.IDCodex, programs.IDOpenCode} {
		k := programs.ByID(id)
		ws := workspace.Open(t.TempDir())
		brief := ws.BriefPath("p1")
		if err := os.MkdirAll(filepath.Dir(brief), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(brief, []byte("# Brief\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := now.Add(-3 * 24 * time.Hour)
		if err := os.Chtimes(brief, old, old); err != nil {
			t.Fatal(err)
		}
		r := agentsview.RestartRow{Key: k.RowKey("cx"), Name: "cx", TmuxName: "cx", Runtime: k.Runtime, ProjectID: "p1", Cwd: "/w", Pane: "%7", PID: 4242, ListID: "cx", State: "idle"}
		seen := []inboxview.LeadSeen{leadSeenOf(r, "cx", "proj", tokens.Figure{Tokens: 1000, Window: 100000, LastActive: now.Add(-time.Hour)})}
		tg, why := autopilotTargetOf(r, "")
		if why != "" {
			t.Fatalf("%s: %s", k.Name, why)
		}
		send := &fakeSend{}
		out := leadKeepRun(ws, seen, map[string]leadTarget{r.Key: {target: tg, usable: true, idle: true}}, nil, "", now, 2, send.send)
		got := send.all()
		if len(got) != 1 || got[0].pane != "%7" || got[0].text != inboxview.NudgeText(brief, 3) {
			t.Fatalf("%s: typed %+v", k.Name, got)
		}
		if len(out.events) != 1 || !strings.Contains(out.events[0].text, "nudged \"cx\"") {
			t.Errorf("%s: log %+v", k.Name, out.events)
		}
		if tg.Kind().Name != k.Name {
			t.Errorf("%s: the nudge's target is %s", k.Name, tg.Kind().Name)
		}
		quiet := []inboxview.LeadSeen{leadSeenOf(r, "cx", "proj", tokens.Figure{})}
		send2 := &fakeSend{}
		ws2 := workspace.Open(t.TempDir())
		_ = leadKeepRun(ws2, quiet, map[string]leadTarget{r.Key: {target: tg, usable: true, idle: true}}, nil, "", now, 2, send2.send)
		if len(send2.all()) != 0 {
			t.Errorf("%s: a lead never seen at work was nudged", k.Name)
		}
	}
}
