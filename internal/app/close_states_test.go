package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

type stateRig struct {
	m    *Model
	name string
	list func(state string)
	poll func()
}

func stateRigOf(t *testing.T, id string) stateRig {
	t.Helper()
	switch id {
	case programs.IDClaudeCode:
		c := newCloseEnv(t)
		return stateRig{m: c.m, name: "spec", poll: func() { c.poll(t) }, list: func(state string) {
			if state == "failed" {
				c.listing(fakeSession{ID: closeIDs["spec"], Name: "spec", Cwd: c.a.Path, State: "failed", Status: "idle", Age: time.Hour, SessionID: "sess-spec"})
				return
			}
			if state == "quiet" {
				state = "working"
			}
			c.list(map[string]string{"spec": strings.ReplaceAll(state, " ", "-")})
		}}
	case programs.IDCodex:
		c := newCodexCloseEnv(t)
		return stateRig{m: c.m, name: c.name, poll: func() { c.poll(t) }}
	case programs.IDOpenCode:
		c, _ := ocShownEnv(t)
		c.setPanes(ocPaneLineIn(c.name, "%1", c.wt), "%1\tOpenCode")
		return stateRig{m: c.m, name: c.name, poll: func() { c.poll(t) }}
	case programs.IDGrok:
		c := newGKCloseEnv(t)
		return stateRig{m: c.m, name: c.name, poll: func() { c.poll(t) }}
	case programs.IDAntigravity:
		c := newAgyCloseEnv(t)
		return stateRig{m: c.m, name: c.name, poll: func() { c.poll(t) }}
	case programs.IDMuse:
		c := newMuseCloseEnv(t)
		return stateRig{m: c.m, name: c.name, poll: func() { c.poll(t) }}
	}
	t.Fatalf("no agent of %s here", id)
	return stateRig{}
}

func (r stateRig) pane(name string) *agentsview.CodexPane {
	in := r.m.agents.Inner()
	for _, list := range [][]agentsview.CodexPane{in.CodexPanes, in.OpenCodePanes, in.BasicPanes} {
		for i := range list {
			if list[i].Name == name {
				return &list[i]
			}
		}
	}
	return nil
}

func (r stateRig) show(t *testing.T, state string) agentsview.Row {
	t.Helper()
	if r.list != nil {
		r.list(state)
		r.poll()
	}
	in := r.m.agents.Inner()
	if state == "not read" && r.list == nil {
		setCapture(t, "something else\n")
		r.poll()
	}
	if p := r.pane(r.name); p != nil {
		switch state {
		case "working", "quiet":
			p.State = agentsview.CodexWorking
		case "needs you":
			p.State, p.Asks = agentsview.CodexNeedsYou, "Run ls?"
		case "failed":
			p.Failed = true
		}
	}
	if state == "quiet" {
		at := time.Now()
		in.QuietAfter = 20 * time.Minute
		r.m.agents.ApplyQuiet(quietPrint(r.name), at.Add(-time.Hour))
		r.m.agents.ApplyQuiet(quietPrint(r.name), at)
	}
	key := ""
	for _, row := range r.m.agents.AgentRows() {
		if row.TmuxName == r.name || row.Name == r.name {
			key = row.Key
		}
	}
	if in.Tokens == nil {
		in.Tokens = map[string]tokens.Figure{}
	}
	in.Tokens[key] = tokens.Figure{Tokens: 1000, Asked: state == "asked?"}
	selectAgent(t, r.m, r.name)
	row, _ := r.m.agents.CursorRow()
	return row
}

func quietPrint(name string) agentsview.QuietResult {
	return agentsview.QuietResult{Ran: true, Prints: map[string]string{name: "a"}}
}

func TestNoKeySaysARunningAgentIsNotRunningInAnyState(t *testing.T) {
	const asks, busy = "starts again as a new conversation. y/n", "working right now"
	for _, k := range programs.All() {
		notRead := "Arbor can't read " + k.Name + "'s screen as idle"
		switch k.ID {
		case programs.IDCodex:
			notRead = busy
		case programs.IDAntigravity:
			notRead = "it has not read its screen as idle yet"
		case programs.IDMuse:
			notRead = "its input box is not on screen"
		}
		failed := asks
		if k.IsClaudeCode() {
			failed = "not idle (failed)"
		}
		for state, want := range map[string]struct{ row, close string }{
			"idle":      {"idle", asks},
			"asked?":    {"asked?", asks},
			"working":   {"working", busy},
			"quiet":     {"quiet 1h00m", busy},
			"needs you": {"needs you", "waiting"},
			"failed":    {"", failed},
			"not read":  {"", notRead},
		} {
			if state == "failed" && !k.IsClaudeCode() && !k.IsOpenCode() || state == "not read" && k.IsClaudeCode() {
				continue
			}
			t.Run(k.ID+"/"+state, func(t *testing.T) {
				r := stateRigOf(t, k.ID)
				if row := r.show(t, state); want.row != "" && row.State != want.row {
					t.Fatalf("the row says %q", row.State)
				}
				for _, do := range []string{":close", ":restart", "d", "R", "w"} {
					r.m.notice = ""
					if word, ok := strings.CutPrefix(do, ":"); ok {
						colon(r.m, word)
					} else {
						press(r.m, do)
					}
					said := r.m.notice + "\n" + r.m.closePrompt() + "\n" + ansi.Strip(r.m.View())
					if strings.Contains(said, "not running") {
						t.Errorf("%s: %q", do, r.m.notice)
					}
					if do == ":close" && !strings.Contains(r.m.notice+r.m.closePrompt(), want.close) {
						t.Errorf(":close: %q %q, want %q", r.m.notice, r.m.closePrompt(), want.close)
					}
					if state == "asked?" && do == ":restart" && !strings.Contains(r.m.notice, r.name) {
						t.Errorf(":restart leaves it out: %q", r.m.notice)
					}
					if state == "asked?" && do == ":restart" && !strings.HasPrefix(r.m.notice, "Restart ") {
						t.Errorf(":restart: %q", r.m.notice)
					}
					press(r.m, "n")
				}
			})
		}
	}
}

func TestAnAgentWhoseScreenWasNotReadIsNotCalledEnded(t *testing.T) {
	r := newOCCloseEnv(t)
	setCapture(t, "something else\n")
	r.poll(t)
	for _, row := range r.m.agents.RestartRows() {
		if row.TmuxName != r.name {
			continue
		}
		row.PID = 72000
		if _, why := autopilotUsable(row, ""); !strings.Contains(why, "shows nothing Arbor can read yet") {
			t.Errorf("state %q: %q", row.State, why)
		}
		return
	}
	t.Fatal("no row")
}
