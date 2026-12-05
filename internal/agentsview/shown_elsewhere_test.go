package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A user's two Arbor windows: window A shows agent wm beside itself, so
// tmux puts wm's pane in A's session "winA". Window B's poll named the agent
// "winA" (its letter, :close and the log all used that name: "Typed /close
// into winA", then "its pane has moved to another session"). The pane's
// marks (its @arbor-origin naming wm, and the stand-in in wm tagged with the
// pane) make window B list it as wm.
func TestWindowBListsAnAgentShownBesideWindowAAsItself(t *testing.T) {
	r := newPollRig(t)
	r.own = "winB"
	t.Setenv("FAKE_TMUX_OWN", r.own)
	r.s.agents.OwnSession = r.own
	// tmux's answer: the pane is in winA, and it carries a mark ("o").
	r.add(t, pollAgent{id: "term-w", sid: "conv-w", session: "winA", pane: "%35", pid: 4100, cwd: r.web.Path})
	shown := filepath.Join(t.TempDir(), "shown.txt")
	t.Setenv("FAKE_TMUX_SHOWN", shown)
	mark := "500|%40|$3|wm|@2|0|0|x|wm" // window A's Arbor is pid 500
	poll := func(standInTag string) ClaudePollMsg {
		t.Helper()
		r.write(t)
		owners := "500\twinB\t%1\t/\t\no4100\twinA\t%35\t" + r.web.Path + "\t\n601\twm\t%40\t" + r.web.Path + "\t\n"
		lines := "%1\t501\twinB\t$5\t\t\n" + // window B's own pane
			"%2\t500\twinA\t$4\t\t\n" + // window A's Arbor
			"%35\t4100\twinA\t$4\t\t" + mark + "\n" + // the agent beside window A
			"%40\t601\twm\t$3\t" + standInTag + "\t\n" // the stand-in in wm's session
		if err := os.WriteFile(r.panes, []byte(owners), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(shown, []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
		msg, ok := r.s.pollNow()().(ClaudePollMsg)
		if !ok || msg.Err != nil {
			t.Fatalf("poll: %+v", msg.Err)
		}
		r.s.handlePoll(msg)
		return msg
	}
	if got := poll("%35").Tmux.Names["term-w"]; got != "wm" {
		t.Fatalf("window B names the agent %q, want wm", got)
	}
	// Without the stand-in's tag the mark alone proves nothing: tmux's name.
	if got := poll("").Tmux.Names["term-w"]; got != "winA" {
		t.Fatalf("with no tagged stand-in: name %q, want winA", got)
	}
}

// With no marked pane outside Arbor's own session the poll reads nothing more.
func TestNoShownReadWithoutAMarkedPane(t *testing.T) {
	r := newPollRig(t)
	r.add(t, pollAgent{id: "term-s", sid: "conv-s", session: "web-reviewer", pane: "%35", pid: 4100, cwd: r.web.Path})
	r.poll(t)
	data, _ := os.ReadFile(filepath.Join(filepath.Dir(r.panes), "tmux.log"))
	if strings.Contains(string(data), "@arbor-holder") {
		t.Fatal("the shown-pane read ran with nothing shown")
	}
}

// What this Arbor knows about the pane it shows itself wins over the marks.
func TestWithShownElsewhereKeepsOwnOrigins(t *testing.T) {
	own := map[string]string{"%7": "ag"}
	got := withShownElsewhere(own, map[string]string{"%7": "other", "%9": "wm"})
	if got["%7"] != "ag" || got["%9"] != "wm" || len(got) != 2 {
		t.Fatalf("merged = %v", got)
	}
	if len(own) != 1 {
		t.Fatal("own was changed")
	}
	if got := withShownElsewhere(own, nil); got["%7"] != "ag" || len(got) != 1 {
		t.Fatalf("nothing elsewhere: %v", got)
	}
}

// A restart whose start left a note (a wrapper shell in the agent's pane was
// busy, so it came back under another name) says so in the log with the next
// poll: the start runs in a command goroutine, which must not write the log.
func TestAStartNoteReachesTheLogWithTheNextPoll(t *testing.T) {
	r := newPollRig(t)
	r.s.notes.add("z4", startNoted{Name: "z4-2", Note: "the shell left in z4's pane is busy"}, true)
	r.s.notes.add("quiet", startNoted{Name: "quiet"}, true)                                // no note: no line
	r.s.notes.add("closed", startNoted{Name: "closed-2", Note: "logged by :close"}, false) // :close logs its own
	r.poll(t)
	found := 0
	for _, l := range r.h.logs {
		if strings.Contains(l, "z4's pane is busy") && strings.Contains(l, "(z4-2)") {
			found++
		}
		if strings.Contains(l, "quiet") || strings.Contains(l, "logged by :close") {
			t.Errorf("a line for a start with no note: %q", l)
		}
	}
	if found != 1 {
		t.Fatalf("log = %q, want the note once", r.h.logs)
	}
	r.poll(t)
	if n := strings.Count(strings.Join(r.h.logs, "\n"), "z4's pane is busy"); n != 1 {
		t.Fatalf("the note was logged %d times", n)
	}
}

// Review should-fix 3: window A lets go of the pane it shows once the poll
// finds it gone (window B stopped that agent), so its window gets its layout
// and border line back at once, not at its next show or quit.
func TestTheShowingWindowLetsGoOfAPaneThatWentAway(t *testing.T) {
	r := newPollRig(t)
	r.add(t, pollAgent{id: "term-s", sid: "conv-s", session: "web-reviewer", pane: "%35", pid: 4100, cwd: r.web.Path})
	r.shown = map[string]string{"%35": "web-reviewer"}
	r.poll(t)
	if r.sidebar.hides != 0 {
		t.Fatalf("hid a pane that is still shown (%d)", r.sidebar.hides)
	}
	t.Setenv("FAKE_TMUX_GONE", "1") // tmux answers for another pane: %35 is gone
	r.poll(t)
	if r.sidebar.hides != 1 {
		t.Fatalf("hides = %d, want 1", r.sidebar.hides)
	}
}
