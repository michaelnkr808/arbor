package tmuxdesk

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// The stand-in is started through env with every key variable removed, the
// same way an agent pane is, so a key in the tmux server's environment never
// reaches it.
func TestTheHolderStartsWithEveryKeyVariableRemoved(t *testing.T) {
	for _, program := range []string{holderProgram, holderScript(1)} {
		prefix, _, ok := strings.Cut(strings.TrimPrefix(program, "exec "), " sh -c ")
		if !ok || !strings.HasPrefix(prefix, envProgram+" ") {
			t.Fatalf("the holder does not start through %s: %q", envProgram, program)
		}
		words := strings.Fields(prefix)
		for _, key := range keys.StrippedEnv() {
			found := false
			for i := 0; i+1 < len(words); i++ {
				if words[i] == "-u" && words[i+1] == key {
					found = true
				}
			}
			if !found {
				t.Errorf("the holder's start command keeps %s: %q", key, prefix)
			}
		}
	}
}

// The done line goes in only while the pane is still the stand-in tagged for
// that agent, checked in the same tmux call that types it: a tag that goes
// away between Arbor's look and its keys stops the keys.
func TestTheDoneLineIsNotSentWhenThePaneIsNoLongerTheTaggedHolder(t *testing.T) {
	s := newFakeServer(t)
	arbor := s.addSession("lab-a", "arbor", 100)
	agent := s.addSession("lab-b", "claude", 200)
	holder := s.addPaneTo(arbor, holderProgram, 300)
	i := s.model.paneIdx(holder)
	s.model.Panes[i].Opts = map[string]string{holderOption: agent}
	s.model.UntagAfterRead = holder
	d := s.deskFor(arbor, map[int]int{})

	d.endHolder(context.Background(), holder, agent)

	s.reload()
	if s.model.paneIdx(holder) < 0 {
		t.Fatal("the done line was typed into a pane that was no longer the tagged stand-in")
	}

	// A pane still tagged for this agent does get it and ends.
	s.model.Panes[s.model.paneIdx(holder)].Opts = map[string]string{holderOption: agent}
	s.save()
	d.endHolder(context.Background(), holder, agent)
	s.reload()
	if s.model.paneIdx(holder) >= 0 {
		t.Error("the tagged stand-in was not ended")
	}
}

// Arbor never types the done line into its own pane, even if that pane
// somehow carried the tag.
func TestTheDoneLineNeverGoesToArborsOwnPane(t *testing.T) {
	s := newFakeServer(t)
	arbor := s.addSession("lab-a", "sh -c 'arbor-done'", 100)
	agent := s.addSession("lab-b", "claude", 200)
	s.model.Panes[s.model.paneIdx(arbor)].Opts = map[string]string{holderOption: agent}
	d := s.deskFor(arbor, map[int]int{})
	d.endHolder(context.Background(), arbor, agent)
	s.reload()
	if s.model.paneIdx(arbor) < 0 {
		t.Error("the done line went into Arbor's own pane")
	}
}
