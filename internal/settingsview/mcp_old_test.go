package settingsview

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The MCP tab's part about agents that keep an old list (mcp_old.go).

// oldHost is the shell with running agents that keep an old list.
type oldHost struct {
	*fakeHost
	old       []MCPAgent
	restart   []MCPAgent
	left      []MCPLeft
	refuse    string
	restarted [][]MCPAgent
	gone      [][]MCPLeft
	fresh     int
}

func (o *oldHost) MCPOldAgents(fresh bool) []MCPAgent {
	if fresh {
		o.fresh++
	}
	return o.old
}
func (o *oldHost) MCPRestartPlan([]string) ([]MCPAgent, []MCPLeft, string) {
	return o.restart, o.left, o.refuse
}
func (o *oldHost) MCPRestart(restart []MCPAgent, gone []MCPLeft) tea.Cmd {
	o.restarted, o.gone = append(o.restarted, restart), append(o.gone, gone)
	return nil
}

const oneServer = `{"version": 1, "servers": {"gh": {"all": true, "server": {"command": "x"}}}}`

func oldEnv(t *testing.T) (*mcpEnv, *oldHost) {
	t.Helper()
	e := newMCPEnv(t, oneServer)
	o := &oldHost{fakeHost: e.h,
		old:     []MCPAgent{{Key: "claude:a1", Name: "fixer", Project: "alpha"}, {Key: "claude:a2", Name: "busy", Project: "alpha"}},
		restart: []MCPAgent{{Key: "claude:a1", Name: "fixer"}},
		left:    []MCPLeft{{Name: "busy", Why: "working right now"}},
	}
	oldDraw(e, o)
	return e, o
}

// oldDraw draws a frame as the app does: BeforeFrame, the list, then the
// right pane.
func oldDraw(e *mcpEnv, o Host) {
	e.s.BeforeFrame(o)
	e.list = ansi.Strip(e.s.List(e.w, e.hgt))
	e.frame = ansi.Strip(e.s.Detail(o, e.w, e.hgt))
}

func oldKeys(e *mcpEnv, o *oldHost, ks ...string) {
	for _, k := range ks {
		e.s.HandleKey(o, press(k))
		oldDraw(e, o)
	}
}

func TestMCPTabNamesTheAgentsWithAnOldListFirst(t *testing.T) {
	e, _ := oldEnv(t)
	rows := e.s.mcpRows()
	if len(rows) == 0 || rows[0].Text != "2 agents have an old list: fixer, busy" {
		t.Fatalf("rows %v", mcpRowTexts(e.s))
	}
	*e.s.TabCursor(TabMCP) = 0
	if got := e.shown(); !strings.Contains(got, "Agents with an old list") || !strings.Contains(got, "fixer (alpha)") || !strings.Contains(got, "never restarts one by itself") {
		t.Fatalf("detail %q", got)
	}
	// A host that knows of no agents: no row.
	oldDraw(e, e.h)
	if rows := e.s.mcpRows(); len(rows) > 0 && strings.Contains(rows[0].Text, "old list") {
		t.Fatalf("rows %v", mcpRowTexts(e.s))
	}
}

// R asks first: the question names who is restarted and who is left alone
// with why. The tester's steps: busy is working, the question leaves it
// alone; it finishes before y. y restarts fixer only, never busy.
func TestMCPTabRAsksThenRestartsOnlyTheNamedOnes(t *testing.T) {
	e, o := oldEnv(t)
	e.to("gh:")
	oldKeys(e, o, "R")
	if q := e.question(); q != "Restart fixer? y/n" {
		t.Fatalf("question %q", q)
	}
	if got := e.shown(); !strings.Contains(got, "busy: working right now") || !strings.Contains(got, "  fixer") {
		t.Fatalf("question body %q", got)
	}
	if len(o.restarted) != 0 {
		t.Fatal("restarted before y")
	}
	o.restart = append(o.restart, MCPAgent{Key: "claude:a2", Name: "busy"}) // busy is free now
	o.left = nil
	oldKeys(e, o, "y")
	if want := [][]MCPAgent{{{Key: "claude:a1", Name: "fixer"}}}; !reflect.DeepEqual(o.restarted, want) || e.question() != "" {
		t.Fatalf("restarted %v question %q", o.restarted, e.question())
	}
}

// The y counts only once the question has been drawn a moment.
func TestMCPTabRestartYWaitsForTheQuestion(t *testing.T) {
	now := time.Unix(1000, 0)
	wasHold, wasNow := mcpAnswerHold, MCPNow
	t.Cleanup(func() { mcpAnswerHold, MCPNow = wasHold, wasNow })
	mcpAnswerHold, MCPNow = 300*time.Millisecond, func() time.Time { return now }
	e, o := oldEnv(t)
	e.s.HandleKey(o, press("R"))
	e.s.HandleKey(o, press("y")) // before any frame
	if len(o.restarted) != 0 || e.question() == "" {
		t.Fatalf("a y before the question was drawn was taken: %v", o.restarted)
	}
	oldDraw(e, o)
	now = now.Add(25 * time.Millisecond)
	oldKeys(e, o, "y")
	if len(o.restarted) != 0 {
		t.Fatal("a quick y was taken")
	}
	now = now.Add(300 * time.Millisecond)
	oldKeys(e, o, "y")
	if len(o.restarted) != 1 {
		t.Fatalf("y after the moment was not taken: %q", e.h.notice)
	}
}

func TestMCPTabRRefusals(t *testing.T) {
	t.Run("none can be restarted", func(t *testing.T) {
		e, o := oldEnv(t)
		o.restart = nil
		oldKeys(e, o, "R")
		if e.question() != "" || !strings.Contains(e.h.notice, "busy: working right now") {
			t.Fatalf("question %q notice %q", e.question(), e.h.notice)
		}
	})
	t.Run("none old", func(t *testing.T) {
		e, o := oldEnv(t)
		o.old = nil
		oldKeys(e, o, "R")
		if e.question() != "" || !strings.HasPrefix(e.h.notice, "No running Claude agent") {
			t.Fatalf("question %q notice %q", e.question(), e.h.notice)
		}
	})
	t.Run("the list can't be read", func(t *testing.T) {
		e, o := oldEnv(t)
		o.old = nil // nobody is out of date while the list is unknown
		if err := os.WriteFile(e.ws.MCPPath(), []byte("{broken"), 0o600); err != nil {
			t.Fatal(err)
		}
		oldKeys(e, o, "R")
		if e.question() != "" || !strings.HasPrefix(e.h.notice, "Arbor's list of MCP servers can't be read") {
			t.Fatalf("question %q notice %q", e.question(), e.h.notice)
		}
	})
	t.Run("another pane is open", func(t *testing.T) {
		e, o := oldEnv(t)
		o.refuse = "A pane is already open (Esc closes it); nothing was asked"
		oldKeys(e, o, "R")
		if e.question() != "" || e.h.notice != o.refuse {
			t.Fatalf("question %q notice %q", e.question(), e.h.notice)
		}
	})
	t.Run("no longer old at y", func(t *testing.T) {
		e, o := oldEnv(t)
		o.restart = o.old
		o.left = nil
		oldKeys(e, o, "R")
		o.old = o.old[1:] // fixer was restarted meanwhile
		oldKeys(e, o, "y")
		if want := [][]MCPAgent{{{Key: "claude:a2", Name: "busy", Project: "alpha"}}}; !reflect.DeepEqual(o.restarted, want) {
			t.Fatalf("restarted %v", o.restarted)
		}
		if len(o.gone) != 1 || len(o.gone[0]) != 1 || o.gone[0][0].Name != "fixer" || !strings.Contains(o.gone[0][0].Why, "no longer") {
			t.Fatalf("dropped %v", o.gone)
		}
	})
	t.Run("none left at y", func(t *testing.T) {
		e, o := oldEnv(t)
		oldKeys(e, o, "R")
		o.old = nil
		oldKeys(e, o, "y")
		if len(o.restarted) != 0 || !strings.HasPrefix(e.h.notice, "Nothing was restarted: fixer (it no longer keeps an old list)") {
			t.Fatalf("restarted %v notice %q", o.restarted, e.h.notice)
		}
	})
	t.Run("esc", func(t *testing.T) {
		e, o := oldEnv(t)
		oldKeys(e, o, "R", "esc")
		if len(o.restarted) != 0 || e.question() != "" {
			t.Fatalf("restarted %v", o.restarted)
		}
	})
}

// The row comes and goes at the top as polls land. It is read once before a
// frame, so both sides of a frame, and the keys until the next one, use the
// same rows: a key acts on the row drawn as selected.
func TestMCPTabCursorStaysWhenTheOldRowComesAndGoes(t *testing.T) {
	e, o := oldEnv(t)
	e.to("gh:")
	oldDraw(e, e.h) // a host with no agents: the row goes
	if r, ok := e.s.mcpSelected(); !ok || !strings.HasPrefix(r.row.Text, "gh:") {
		t.Fatalf("the cursor moved to %q when the row went", r.row.Text)
	}
	oldDraw(e, o) // it comes back
	if r, ok := e.s.mcpSelected(); !ok || !strings.HasPrefix(r.row.Text, "gh:") {
		t.Fatalf("the cursor moved to %q when the row came", r.row.Text)
	}
}

// The cursor on the "Running agents" row; the agents' answer changes (the
// row goes) between two frames. Space before the next frame acts on the row
// drawn as selected (nothing to change), not on a server; after the frame,
// the row drawn as selected is the one Space acts on.
func TestMCPTabSpaceActsOnTheRowDrawnAsSelected(t *testing.T) {
	e, o := oldEnv(t)
	*e.s.TabCursor(TabMCP) = 0
	oldDraw(e, o)
	if !strings.Contains(selectedLine(e.list), "agents have an old list") {
		t.Fatalf("the old row is not drawn selected:\n%s", e.list)
	}
	o.old = nil // a poll lands: no agent has an old list now
	e.s.HandleKey(o, press(" "))
	if sv, _ := e.server("gh"); sv.Off || e.h.notice != "Nothing to change on this row" {
		t.Fatalf("Space acted on a server the frame did not show selected: %q", e.h.notice)
	}
	oldDraw(e, o)
	drawn := selectedLine(e.list)
	if r, ok := e.s.mcpSelected(); !ok || !strings.Contains(drawn, strings.TrimSpace(r.row.Text)[:4]) {
		t.Fatalf("drawn %q, the keys act on %q", drawn, r.row.Text)
	}
	if got := e.frame; !strings.Contains(got, "gh") {
		t.Fatalf("the right side does not show the selected row:\n%s", got)
	}
}

// selectedLine is the list's line drawn with the cursor mark.
func selectedLine(list string) string {
	for _, l := range strings.Split(list, "\n") {
		if strings.Contains(l, "▎") || strings.Contains(l, "›") && !strings.Contains(l, "‹") {
			return l
		}
	}
	return ""
}

// A change made elsewhere (arbor mcp) is seen when the tab reads the list
// again: the notice says who keeps the old list.
func TestMCPTabChangeElsewhereSaysWhoKeepsTheOldList(t *testing.T) {
	e, o := oldEnv(t)
	before := o.fresh
	e.s.Update(o, MCPMsg{msg: mcpListChangedMsg{}})
	if o.fresh == before || !strings.HasPrefix(e.h.notice, "Arbor's list was changed elsewhere. 2 running Claude agents keep the old list") {
		t.Fatalf("fresh %d notice %q", o.fresh-before, e.h.notice)
	}
}

// Right after a change made in the tab, the notice says how many running
// agents keep the old list, worked out again for the new list.
func TestMCPTabChangeSaysWhoKeepsTheOldList(t *testing.T) {
	e, o := oldEnv(t)
	e.to("gh:")
	oldDraw(e, o)
	before := o.fresh
	oldKeys(e, o, " ")
	if o.fresh == before {
		t.Fatalf("the agents were not worked out again after the change: %q", e.h.notice)
	}
	if !strings.Contains(e.h.notice, "gh is now off.") || !strings.Contains(e.h.notice, "2 running Claude agents keep the old list until they are restarted: fixer, busy (R on this tab restarts them).") {
		t.Fatalf("notice %q", e.h.notice)
	}
}
