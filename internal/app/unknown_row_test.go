package app

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

const unknownWhy = "Arbor doesn't know this program, so it does nothing with it"

func unknownRowEnv(t *testing.T, alive bool) (*pauseEnv, string) {
	t.Helper()
	p := newPauseEnv(t)
	n := p.node("solo")
	n.AgentRuntime = "zzz"
	if alive {
		n.Process.TmuxPID, n.Process.ClaudeStart, n.Process.AgentPID = p.node("boss").Process.TmuxPID, listedStart, 0
	}
	p.list(map[string]string{"solo": "gone"})
	p.poll(t)
	p.m.showViewRaw(common.ViewAgents)
	p.m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	key := agentsview.NodeRowKey(p.a.ID, n.ID)
	p.m.agents.SetCursorKey(key)
	_ = oneScreenText(p.m)
	return p, key
}

func TestARunningUnknownRecordHasARowWithItsNameWordAndState(t *testing.T) {
	p, key := unknownRowEnv(t, true)
	line := ""
	for _, l := range strings.Split(oneScreenText(p.m), "\n") {
		if strings.Contains(l, "solo") {
			line = l
		}
	}
	if !strings.Contains(line, "solo zzz · unknown program") || !strings.Contains(line, "unknown") {
		t.Errorf("line %q", line)
	}
	p.m.notice = ""
	screen := strings.Split(oneScreenText(p.m), "\n")
	bar := screen[len(screen)-1]
	for _, offer := range []string{"   w ", "   P ", "   d ", "   r ", "   b ", "   u ", "   A "} {
		if strings.Contains(bar, offer) {
			t.Errorf("the bar offers %q: %q", offer, bar)
		}
	}
	row, _ := p.m.agents.CursorRow()
	if row.Key != key || row.State != agentsview.UnseenWords || !row.Dim || row.NeedsYou() {
		t.Errorf("row %+v", row)
	}
}

func TestEveryKeyOnARunningUnknownRecordRefusesWithTheTablesReason(t *testing.T) {
	for k, want := range map[string]string{
		"enter":       unknownWhy + ". Arbor can't see whether it runs: quit it in its pane, then d forgets it",
		"d":           unknownWhy + ". It still runs: quit it in its pane, then d forgets it",
		"w":           unknownWhy,
		"P":           unknownWhy,
		"b":           unknownWhy,
		"u":           unknownWhy,
		"r":           unknownWhy,
		"A":           unknownWhy,
		":close":      "Not closed: solo: " + unknownWhy,
		":lead":       unknownWhy,
		":specialist": unknownWhy,
		"m":           unknownWhy,
	} {
		p, key := unknownRowEnv(t, true)
		n := p.node("solo")
		before, _ := json.Marshal(n)
		projBefore, _, _ := p.m.ws.ProjectByID(p.a.ID)
		projects, _ := json.Marshal(projBefore)
		switch {
		case strings.HasPrefix(k, ":"):
			command(p.m, k[1:])
		case k == "d":
			pressAndDeliver(p.m, k)
		default:
			press(p.m, k)
		}
		if p.m.notice != want {
			t.Errorf("%s: %q, want %q", k, p.m.notice, want)
		}
		if row, _ := p.m.agents.CursorRow(); row.Key != key {
			t.Errorf("%s: the cursor moved to %q", k, row.Key)
		}
		after, _ := json.Marshal(p.m.tree.Get(n.ID))
		if !bytes.Equal(before, after) {
			t.Errorf("%s: the record changed:\n%s\n%s", k, before, after)
		}
		projAfter, _, _ := p.m.ws.ProjectByID(p.a.ID)
		if now, _ := json.Marshal(projAfter); !bytes.Equal(projects, now) {
			t.Errorf("%s: projects.json changed", k)
		}
		if len(p.paused) != 0 {
			t.Errorf("%s: paused %v", k, p.paused)
		}
	}
}

func pressAndDeliver(m *Model, name string) {
	for _, msg := range messages(pressCmd(m, name)) {
		m.Update(msg)
		m.View()
	}
}

func dropPanesOf(t *testing.T, p *pauseEnv, session string) {
	t.Helper()
	data, err := os.ReadFile(p.panes)
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if f := strings.Split(l, "\t"); l != "" && (len(f) < 2 || f[1] != session) {
			keep = append(keep, l)
		}
	}
	p.setPanes(keep...)
}

func TestDOnARunningUnknownRecordWithNoProcessIdIsRefusedWhileItsPaneIsOpen(t *testing.T) {
	p, key := unknownRowEnv(t, false)
	n := p.node("solo")
	n.Process.TmuxPID, n.Process.AgentPID, n.Process.ClaudePID = 0, 0, 0
	pressAndDeliver(p.m, "d")
	if want := unknownWhy + ". Its tmux pane is still open: quit it there, then d forgets it"; p.m.notice != want {
		t.Errorf("notice %q, want %q", p.m.notice, want)
	}
	if n.EndedByYou || strings.Contains(oneScreenText(p.m), "y/n") {
		t.Fatal("it was forgotten or asked about while its pane is open")
	}
	dropPanesOf(t, p, "solo")
	pressAndDeliver(p.m, "d")
	pressAndDeliver(p.m, "y")
	if !n.EndedByYou {
		t.Errorf("not forgotten once its pane is gone; notice %q", p.m.notice)
	}
	if row, _ := p.m.agents.CursorRow(); row.Key == key {
		t.Error("the cursor is still on its row")
	}
}

func TestDForgetsARunningUnknownRecordOnlyOnceItsProcessIsGone(t *testing.T) {
	p, key := unknownRowEnv(t, false)
	dropPanesOf(t, p, "solo")
	pressAndDeliver(p.m, "d")
	if q := oneScreenText(p.m); !strings.Contains(q, "Delete solo? y/n (it is not running; this only forgets it)") {
		t.Fatalf("no forget question; notice %q", p.m.notice)
	}
	pressAndDeliver(p.m, "y")
	n := p.node("solo")
	if !n.EndedByYou {
		t.Errorf("not forgotten: %+v", n)
	}
	for _, r := range rowNames(p.m) {
		if strings.Contains(r, "solo") && strings.Contains(r, "unknown") {
			t.Errorf("its row stays: %v", rowNames(p.m))
		}
	}
	if row, _ := p.m.agents.CursorRow(); row.Key == key {
		t.Error("the cursor is still on its row")
	}
}

func TestWOnAHeadingLeavesARunningUnknownRecordOut(t *testing.T) {
	p, _ := unknownRowEnv(t, true)
	p.onHeading()
	b := p.m.pauseAll
	if b == nil {
		t.Fatalf("no pane; notice %q", p.m.notice)
	}
	for _, it := range b.items {
		if it.name == "solo" {
			t.Errorf("items %+v", b.items)
		}
	}
	if text := strings.Join(strings.Fields(p.m.pauseAllText(120, 40)), " "); !strings.Contains(text, "solo: "+unknownWhy) {
		t.Errorf("the pane does not name it:\n%s", text)
	}
}

func TestBringingBackAHeadingLeavesARunningUnknownRecordOut(t *testing.T) {
	p, _ := unknownRowEnv(t, true)
	p.node("boss").Paused, p.node("spec").Paused = true, true
	p.listing(fakeSession{ID: "ag000099", Name: "elsewhere", Cwd: t.TempDir(), State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-elsewhere"})
	p.poll(t)
	p.onHeading()
	b := p.m.pauseAll
	if b == nil || !b.resume {
		t.Fatalf("no bring-back pane; notice %q\n%s", p.m.notice, oneScreenText(p.m))
	}
	for _, it := range b.items {
		if it.name == "solo" {
			t.Errorf("items %+v", b.items)
		}
	}
	if text := strings.Join(strings.Fields(p.m.pauseAllText(120, 40)), " "); !strings.Contains(text, "solo: "+unknownWhy) {
		t.Errorf("the pane does not name it:\n%s", text)
	}
}

func TestAutopilotAndRestartNeverTakeARunningUnknownRecord(t *testing.T) {
	p, key := unknownRowEnv(t, true)
	found := false
	for _, r := range p.m.agents.RestartRows() {
		if r.Key != key {
			continue
		}
		found = true
		if _, why := autopilotUsable(r, ""); why != "\"solo\" can't be handed to autopilot: Arbor doesn't know this program, so it does nothing with it" {
			t.Errorf("autopilot: %q", why)
		}
		if r.State != agentsview.UnseenWords || r.Runtime != "zzz" || !r.NodeRow {
			t.Errorf("restart row %+v", r)
		}
	}
	if !found {
		t.Fatal("no restart row")
	}
}
