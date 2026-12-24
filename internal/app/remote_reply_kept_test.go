package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	keptReplyText = "line one\nline two"
	zedRow        = "remote:studio:claude:z"
)

func onOneLine(screen string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(screen), "│", " ")), " ")
}

func refusedThere(why string) func(machines.ActRequest) (machines.ActResult, error) {
	return func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Said: "nothing sent to alpha: " + why}, nil
	}
}

func (g *guardScene) replyTo(t *testing.T, row, text string) {
	t.Helper()
	g.pressOn(t, row, "r")
	g.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	g.pressOn(t, row, "enter")
}

func TestARemoteReplyThatDidNotGoThroughIsKeptForR(t *testing.T) {
	lost := &machines.ActError{Phase: machines.Unreachable, Dest: "studio.local", Reason: "no answer within 45s"}
	for name, c := range map[string]struct {
		said  string
		err   error
		maybe bool
		want  string
	}{
		"refused there":         {said: tmuxdesk.ErrBoxNotEmpty.Error(), want: "nothing sent to alpha: " + tmuxdesk.ErrBoxNotEmpty.Error()},
		"an older Arbor there":  {err: &machines.ActError{Phase: machines.VersionMismatch, Dest: "studio.local"}, want: "Not sent to alpha on studio"},
		"no Arbor there":        {err: &machines.ActError{Phase: machines.NotInstalled, Dest: "studio.local"}, want: "Not sent to alpha on studio"},
		"ssh wants a login":     {err: &machines.ActError{Phase: machines.NeedsLogin, Dest: "studio.local"}, want: "Not sent to alpha on studio"},
		"no answer":             {err: lost, maybe: true, want: "No answer from studio: your reply to alpha may have arrived"},
		"timed out there":       {said: "tmux load-buffer timed out", maybe: true, want: "your reply to alpha may have arrived"},
		"left in the box there": {said: tmuxdesk.ErrLeftInBox.Error() + ": the screen changed; look again", maybe: true, want: "your reply to alpha may have arrived"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGuardScene(t, false)
			stub := stubAct(t, func(r machines.ActRequest) (machines.ActResult, error) {
				if c.err != nil {
					return machines.ActResult{}, c.err
				}
				return refusedThere(c.said)(r)
			})
			g.replyTo(t, alphaRow, keptReplyText)
			if len(stub.sent()) != 1 || g.m.remote.open() {
				t.Fatalf("sent %d, open %v", len(stub.sent()), g.m.remote.open())
			}
			if !strings.Contains(g.m.notice, c.want) || c.maybe && strings.Contains(strings.ToLower(g.m.notice), "not sent") {
				t.Errorf("notice %q", g.m.notice)
			}
			if s := onOneLine(g.m.View()); !strings.Contains(s, "press r on alpha to get it back") {
				t.Errorf("the hint is not on screen: %q", s[max(0, len(s)-400):])
			}
			g.pressOn(t, alphaRow, "r")
			if !g.m.remote.open() || g.m.remote.area().Value() != keptReplyText {
				t.Fatalf("r: open %v, box %q", g.m.remote.open(), g.m.remote.area().Value())
			}
			if said := strings.Contains(onOneLine(g.m.View()), "This may have arrived already"); said != c.maybe {
				t.Errorf("the box says it may have arrived: %v", said)
			}
			g.pressOn(t, alphaRow, "esc", "r")
			if said := strings.Contains(onOneLine(g.m.View()), "This may have arrived already"); said != c.maybe {
				t.Errorf("after Esc and r the box says it may have arrived: %v", said)
			}
		})
	}
}

func TestARefusedRemoteReplyTakesNoKeysFromWhatIsOpen(t *testing.T) {
	for name, open := range map[string][]string{
		"nothing":           nil,
		"the key list":      {"?"},
		"the Projects page": typed("projects"),
		"the : line":        {":"},
		"a quit question":   {"q"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGuardScene(t, false)
			stubAct(t, refusedThere("the screen changed"))
			g.pressOn(t, alphaRow, "r", "x")
			_, send := g.m.Update(keyOf("enter"))
			for _, k := range open {
				_, cmd := g.m.Update(keyOf(k))
				settleKey(g.m, cmd, 0)
			}
			before := g.m.View()
			g.m.Update(send())
			if g.m.remote.open() || g.m.remote.area().Value() != "" {
				t.Fatalf("the box opened by itself over:\n%s", ansi.Strip(before))
			}
		})
	}
}

func TestRemoteDraftsAreKeptPerAgentUntilTheyAreSent(t *testing.T) {
	g := newGuardScene(t, false)
	answer := refusedThere("the screen changed")
	stubAct(t, func(r machines.ActRequest) (machines.ActResult, error) { return answer(r) })
	box := func(row string) string {
		t.Helper()
		g.pressOn(t, row, "r")
		return g.m.remote.area().Value()
	}
	g.replyTo(t, alphaRow, "for alpha")
	g.replyTo(t, zedRow, "for zed")
	if got := box(alphaRow); got != "for alpha" {
		t.Fatalf("alpha's box: %q", got)
	}
	g.pressOn(t, alphaRow, "!", "esc")
	if s := onOneLine(g.m.View()); !strings.Contains(s, "Nothing sent") || !strings.Contains(s, "press r on alpha to get it back") {
		t.Errorf("after Esc: %q", s[max(0, len(s)-300):])
	}
	if got := box(zedRow); got != "for zed" {
		t.Fatalf("zed's box: %q", got)
	}
	g.pressOn(t, zedRow, "esc")
	if got := box(alphaRow); got != "for alpha!" {
		t.Fatalf("alpha's box after Esc: %q", got)
	}
	answer = func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "sent to alpha"}, nil
	}
	g.pressOn(t, alphaRow, "enter")
	if got := box(alphaRow); got != "" {
		t.Fatalf("a sent reply came back: %q", got)
	}
	g.pressOn(t, alphaRow, "esc")
	if got := box(zedRow); got != "for zed" {
		t.Fatalf("zed's box after alpha's went: %q", got)
	}
}

func remoteRows(change func(*machines.Row)) []machines.Row {
	rows := studioRows("another project")
	for i := range rows {
		if rows[i].ID == "claude:a" {
			change(&rows[i])
		}
	}
	return rows
}

func TestAKeptRemoteReplyIsNeverOfferedToAnotherAgent(t *testing.T) {
	for name, c := range map[string]struct {
		change  func(*machines.Row)
		row     string
		offered bool
	}{
		"same name in another project": {func(r *machines.Row) { r.ID, r.Project = "claude:new", "project two" }, "remote:studio:claude:new", false},
		"restarted with a new id":      {func(r *machines.Row) { r.ID, r.Pane = "claude:new", "%777" }, "remote:studio:claude:new", false},
		"the same record after /clear": {func(r *machines.Row) { r.ID, r.Ident = "claude:new", "process 1" }, "remote:studio:claude:new", true},
		"renamed there":                {func(r *machines.Row) { r.Name = "beta" }, alphaRow, true},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGuardScene(t, false)
			stubAct(t, refusedThere("the screen changed"))
			withStatuses(g.m, connectedTo("studio", remoteRows(func(r *machines.Row) { r.Ident = "process 1" })...))
			g.replyTo(t, alphaRow, "for alpha")
			withStatuses(g.m, connectedTo("studio", remoteRows(c.change)...))
			g.pressOn(t, c.row, "r")
			box, notice := g.m.remote.area().Value(), g.m.notice
			if c.offered {
				if box != "for alpha" || strings.Contains(notice, "not listed") {
					t.Fatalf("box %q, notice %q", box, notice)
				}
				return
			}
			if !g.m.remote.open() || box != "" {
				t.Fatalf("open %v, box %q", g.m.remote.open(), box)
			}
			if !strings.Contains(notice, "is not listed on studio any more") {
				t.Errorf("notice %q", notice)
			}
			_, path, _ := strings.Cut(notice, "its text is in ")
			data, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(data), "for alpha") || filepath.Dir(path) != filepath.Join(g.m.ws.Home(), workspace.UndeliveredDir) {
				t.Fatalf("notice %q, file %q, err %v", notice, data, err)
			}
			g.pressOn(t, c.row, "esc", "r")
			if g.m.remote.area().Value() != "" || strings.Contains(g.m.notice, "not listed") {
				t.Errorf("the second r: box %q, notice %q", g.m.remote.area().Value(), g.m.notice)
			}
		})
	}
}

func TestTheKeptHintGoesWithTheKeptReply(t *testing.T) {
	g := newGuardScene(t, false)
	answer := refusedThere("the screen changed")
	stubAct(t, func(r machines.ActRequest) (machines.ActResult, error) { return answer(r) })
	g.replyTo(t, alphaRow, "for alpha")
	g.pressOn(t, alphaRow, "r", "esc")
	if s := onOneLine(g.m.View()); !strings.Contains(s, "press r on alpha to get it back") {
		t.Fatalf("no hint while the reply is kept: %q", s[max(0, len(s)-300):])
	}
	g.pressOn(t, zedRow, "r", "x", "esc")
	if s := onOneLine(g.m.View()); strings.Contains(s, "press r on alpha") {
		t.Errorf("alpha's hint after zed's Esc: %q", s[max(0, len(s)-300):])
	}
	answer = func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "sent to alpha"}, nil
	}
	g.pressOn(t, alphaRow, "r", "enter")
	for _, row := range []string{zedRow, alphaRow} {
		g.pressOn(t, row, "r", "x", "esc")
		if s := onOneLine(g.m.View()); !strings.Contains(s, "Nothing sent") || strings.Contains(s, "Your reply is kept") {
			t.Errorf("%s: the hint with nothing kept: %q", row, s[max(0, len(s)-300):])
		}
	}
}

func TestTheOtherComputersWordDecidesWhetherAReplyMayHaveArrived(t *testing.T) {
	for _, c := range []struct {
		res   machines.ActResult
		maybe bool
	}{
		{machines.ActResult{Said: "nothing sent to alpha: tmux set-buffer timed out", Arrived: machines.ActArrivedNo}, false},
		{machines.ActResult{Said: "nothing sent to alpha: the screen changed", Arrived: machines.ActArrivedMaybe}, true},
		{machines.ActResult{Said: "nothing sent to alpha: tmux set-buffer timed out"}, true},
		{machines.ActResult{Said: "nothing sent to a: b: the screen changed"}, true},
		{machines.ActResult{Said: "nothing sent to alpha: " + tmuxdesk.ErrPaneInMode.Error()}, false},
		{machines.ActResult{Said: "another Arbor window there is typing into an agent; try again in a moment"}, false},
	} {
		if got := remoteMayHaveArrived(remoteActDoneMsg{act: machines.ActReply, res: c.res}); got != c.maybe {
			t.Errorf("%+v: may have arrived %v", c.res, got)
		}
	}
}
