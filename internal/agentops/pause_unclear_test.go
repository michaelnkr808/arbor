package agentops

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestWLeavesTheAgentRunningWhenItsConversationBecameUnclearWhileYouWereAsked(t *testing.T) {
	const why = "Arbor can no longer tell which session is this agent's"
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			r := newFoldRig(t, true)
			unclear := false
			var want string
			standing := func() codexcli.Standing {
				if unclear {
					return codexcli.NotAlone
				}
				return codexcli.Alone
			}
			wasCodex, wasAgy, wasMuse := codexStanding, agyStanding, museRefusal
			t.Cleanup(func() { codexStanding, agyStanding, museRefusal = wasCodex, wasAgy, wasMuse })
			codexStanding = func(string, string, time.Time, []string) codexcli.Standing { return standing() }
			agyStanding = func(string, string) codexcli.Standing { return standing() }
			museRefusal = func(string, string, int) string {
				if unclear {
					return why
				}
				return ""
			}
			n := r.child
			n.AgentRuntime = k.Runtime
			switch {
			case k.Learns(programs.ConversationListed):
				want = "session id"
			case k.Learns(programs.ConversationNamed):
				n.ResumeID, _ = tmuxdesk.NewNamedSessionID(k)
				want = "Arbor will not guess one"
			default:
				n.ResumeID, want = "conv-a", "can no longer tell which"
			}
			if !k.Learns(programs.ConversationListed) {
				n.ClaudeID, n.LiveKey = "add-b", k.ID+":add-b"
				r.h.sources = map[string]SideSource{agentKey(n): {Folder: r.cwt, ListedPane: "%5"}}
			}
			r.h.cursor = n.ID
			drain(t, r.st, r.st.PauseOrResume())
			if f := r.st.fold; f == nil || f.Mode != modePause || f.Phase != foldReady {
				t.Fatalf("w asked nothing (notice %q)", r.h.notice)
			}
			unclear = true
			switch {
			case k.Learns(programs.ConversationListed):
				r.h.sources = map[string]SideSource{agentKey(n): {Folder: r.cwt, ListedPane: "%5"}}
			case k.Learns(programs.ConversationNamed):
				n.ResumeID = ""
			}
			r.press(t, "y")
			if n.Paused || len(r.h.stopCalls) != 0 {
				t.Errorf("paused %v, stops %v", n.Paused, r.h.stopCalls)
			}
			if !strings.HasPrefix(r.h.notice, "Not paused") || !strings.Contains(r.h.notice, want) {
				t.Errorf("notice %q, want %q", r.h.notice, want)
			}
		})
	}
}

func TestWStillPausesAnAgentThatGotListedWhileYouWereAsked(t *testing.T) {
	r := newFoldRig(t, true)
	n := r.child
	id := n.ClaudeID
	n.ClaudeID, n.LiveKey, n.ResumeID = "", "tmux:add-b", "sess-C1"
	if !justStarted(n) {
		t.Fatalf("the record is not that of an agent just started: key %q", agentKey(n))
	}
	r.h.cursor = n.ID
	drain(t, r.st, r.st.PauseOrResume())
	n.ClaudeID, n.LiveKey = id, ""
	r.press(t, "y")
	if !n.Paused || n.ResumeID != "sess-C1" {
		t.Errorf("paused %v in %q (notice %q)", n.Paused, n.ResumeID, r.h.notice)
	}
}
