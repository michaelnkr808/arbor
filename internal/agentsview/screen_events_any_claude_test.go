package agentsview

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
)

func eventsHeard(s *State) *[]common.AgentEvent {
	var got []common.AgentEvent
	s.onAgentEvents = append(s.onAgentEvents, func(evs []common.AgentEvent) { got = append(got, evs...) })
	return &got
}

func TestAnOpenCodeAskRingsWhileClaudesListFails(t *testing.T) {
	s, _, _, _ := newState(t)
	got := eventsHeard(s)
	poll := func(st CodexState, err error) {
		s.handlePoll(ClaudePollMsg{At: time.Now(), Err: err,
			Tmux:     tmuxResult{Ok: true, Live: map[string]bool{"oc": true}},
			OpenCode: CodexResult{Ok: true, Panes: []CodexPane{ocPane(st)}}})
	}
	poll(CodexWorking, nil)
	poll(CodexWorking, nil)
	poll(CodexNeedsYou, errors.New("claude list timed out"))
	poll(CodexNeedsYou, errors.New("claude list timed out"))
	poll(CodexWorking, nil)
	var asks []common.AgentEvent
	for _, ev := range *got {
		if ev.Kind == common.EventNeedsYou {
			asks = append(asks, ev)
		}
	}
	if len(asks) != 1 || asks[0].Key != "opencode:oc" {
		t.Fatalf("an OpenCode agent asked while claude's list failed, needs-you events %+v, want one for opencode:oc", asks)
	}
}

type claudeOutcome struct {
	name string
	msg  func(sessions []claudecode.Session) ClaudePollMsg
}

func claudeOutcomes() []claudeOutcome {
	return []claudeOutcome{
		{"ok", func(ss []claudecode.Session) ClaudePollMsg { return ClaudePollMsg{Sessions: ss} }},
		{"error", func(ss []claudecode.Session) ClaudePollMsg {
			return ClaudePollMsg{Err: errors.New("claude list timed out")}
		}},
		{"empty streak", func(ss []claudecode.Session) ClaudePollMsg { return ClaudePollMsg{} }},
		{"not installed", func(ss []claudecode.Session) ClaudePollMsg {
			return ClaudePollMsg{Sessions: ss, ClaudeUnknown: true}
		}},
	}
}

func screenPoll(s *State, msg ClaudePollMsg, cx, oc CodexState) {
	msg.At = time.Now()
	msg.Tmux = tmuxResult{Ok: true, Live: map[string]bool{"cx": true, "oc": true}}
	msg.Codex = CodexResult{Ok: true, Panes: []CodexPane{{Name: "cx", State: cx, PaneID: "%4", Path: "/p", Runtime: "codex", Created: time.Now()}}}
	msg.OpenCode = CodexResult{Ok: true, Panes: []CodexPane{ocPane(oc)}}
	s.handlePoll(msg)
}

func eventWord(kind common.EventKind, key string) string { return fmt.Sprintf("%d %s", kind, key) }

func screenEventWords(evs []common.AgentEvent) []string {
	var out []string
	for _, ev := range evs {
		if strings.HasPrefix(ev.Key, "codex:") || strings.HasPrefix(ev.Key, "opencode:") {
			out = append(out, eventWord(ev.Kind, ev.Key))
		}
	}
	slices.Sort(out)
	return out
}

func TestScreenAgentsRingTheSameWhateverClaudesListDid(t *testing.T) {
	sessions := []claudecode.Session{{ID: "s1", State: claudecode.StateWorking, Cwd: "/p"}}
	want := slices.Sorted(slices.Values([]string{eventWord(common.EventFinished, "codex:cx"), eventWord(common.EventNeedsYou, "opencode:oc")}))
	for _, oc := range claudeOutcomes() {
		t.Run(oc.name, func(t *testing.T) {
			s, _, _, _ := newState(t)
			got := eventsHeard(s)
			ok := claudeOutcomes()[0].msg
			screenPoll(s, ok(sessions), CodexWorking, CodexWorking)
			screenPoll(s, ok(sessions), CodexWorking, CodexWorking)
			*got = nil
			screenPoll(s, oc.msg(sessions), CodexIdle, CodexNeedsYou)
			screenPoll(s, oc.msg(sessions), CodexIdle, CodexNeedsYou)
			if words := screenEventWords(*got); !slices.Equal(words, want) {
				t.Errorf("Codex and OpenCode events %v, want %v", words, want)
			}
			if len(*got) != len(want) {
				t.Errorf("events %+v, want only the Codex and OpenCode ones", *got)
			}
		})
	}
}

func TestClaudesRecoveryReplaysNoScreenAgentEvent(t *testing.T) {
	s, _, _, _ := newState(t)
	got := eventsHeard(s)
	sessions := []claudecode.Session{{ID: "s1", State: claudecode.StateWorking, Cwd: "/p"}}
	failed := ClaudePollMsg{Err: errors.New("claude list timed out")}
	screenPoll(s, ClaudePollMsg{Sessions: sessions}, CodexWorking, CodexWorking)
	screenPoll(s, ClaudePollMsg{Sessions: sessions}, CodexWorking, CodexWorking)
	screenPoll(s, failed, CodexIdle, CodexNeedsYou)
	screenPoll(s, failed, CodexIdle, CodexNeedsYou)
	screenPoll(s, failed, CodexIdle, CodexNeedsYou)
	before := screenEventWords(*got)
	screenPoll(s, ClaudePollMsg{Sessions: sessions}, CodexIdle, CodexNeedsYou)
	screenPoll(s, ClaudePollMsg{Sessions: sessions}, CodexIdle, CodexNeedsYou)
	after := screenEventWords(*got)
	want := slices.Sorted(slices.Values([]string{eventWord(common.EventFinished, "codex:cx"), eventWord(common.EventNeedsYou, "opencode:oc")}))
	if !slices.Equal(before, want) {
		t.Errorf("during the failed streak: %v, want %v", before, want)
	}
	if !slices.Equal(after, want) {
		t.Errorf("claude's recovery replayed: %v, want only %v", after, want)
	}
}
