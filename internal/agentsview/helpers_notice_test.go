package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const keptLine = "you have your own (/mine/x), and yours is kept"

func noticeRig(t *testing.T, id string) (*teamRig, func(), func()) {
	t.Helper()
	r := newTeamRig(t)
	standInPrograms(t, r)
	r.s.agents.Started = map[string]StartedAgent{}
	was := tmuxdesk.HelpersFor
	t.Cleanup(func() { tmuxdesk.HelpersFor = was })
	tmuxdesk.HelpersFor = func(program string) ([]workspace.HelperWorker, []workspace.HelperLeft) {
		return nil, []workspace.HelperLeft{{File: "a.md", Worker: "Mine", Native: programs.ByID(program).Launch().Helpers.Native, Own: "/mine/x"}}
	}
	poll := func() { r.poll(t, nil, session("plan", claudecode.StateIdle)) }
	return r, func() {
		_, _ = r.s.desk.Start(t.Context(), tmuxdesk.StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()})
	}, poll
}

func secondsPass(r *teamRig, n int) {
	for i := range r.s.helperNotes {
		r.s.helperNotes[i].at = r.s.helperNotes[i].at.Add(-time.Duration(n) * time.Second)
	}
}

func keysFor(r *teamRig, poll func(), seconds int) (back []int) {
	for s := range seconds {
		r.h.SetNotice("")
		secondsPass(r, 1)
		poll()
		if strings.Contains(r.h.Notice(), keptLine) {
			back = append(back, s+1)
		}
	}
	return back
}

func eachWithHelpers(t *testing.T, run func(t *testing.T, k programs.Kind)) {
	t.Helper()
	for _, k := range programs.All() {
		if k.Has(programs.WorkerHelpers) {
			t.Run(k.ID, func(t *testing.T) { run(t, k) })
		}
	}
}

func TestTheNoticeOfAFirstMessageKeepsTheReasonBesideIt(t *testing.T) {
	const sent = "Sent its project lines to x as its first message"
	eachWithHelpers(t, func(t *testing.T, k programs.Kind) {
		for _, wait := range []int{2, 30} {
			r, start, poll := noticeRig(t, k.ID)
			start()
			r.s.HandleAgentStarted(AgentStartedMsg{Name: "x", Requested: "x", Program: k.Program, FirstMessage: "hello", plain: true})
			poll()
			back := keysFor(r, poll, wait)
			if len(back) == 0 || back[len(back)-1] > 10 {
				t.Errorf("while the message is typed in, it came back after %v seconds", back)
			}
			r.s.HandlePromptSent(PromptSentMsg{Name: "x", Lines: true})
			for _, when := range []string{"at once", "a look later", "two looks later"} {
				if n := r.h.Notice(); !strings.HasPrefix(n, sent+"; ") || strings.Count(n, keptLine) != 1 {
					t.Errorf("%s: %q", when, n)
				}
				poll()
			}
			secondsPass(r, 10)
			if back := keysFor(r, poll, 5); len(back) != 0 {
				t.Errorf("said again after it was read, %v seconds later", back)
			}
		}
	})
}

func TestAReasonReplacedBeforeItCouldBeReadComesBack(t *testing.T) {
	r, start, poll := noticeRig(t, "claudecode")
	start()
	for _, other := range []string{"Restarting x...", "Restarted x", "Closed x"} {
		poll()
		r.h.SetNotice(other)
		poll()
		if n := r.h.Notice(); !strings.HasPrefix(n, other+"; ") || strings.Count(n, keptLine) != 1 {
			t.Errorf("after %q: %q", other, n)
		}
	}
	if got := strings.Count(strings.Join(r.h.logs, "\n"), keptLine); got != 1 {
		t.Errorf("logged %d times", got)
	}
}

func TestKeysDoNotStretchTheTimeAReasonIsHeld(t *testing.T) {
	eachWithHelpers(t, func(t *testing.T, k programs.Kind) {
		r, start, poll := noticeRig(t, k.ID)
		start()
		r.s.HandleAgentStarted(AgentStartedMsg{Name: "x", Requested: "x", Program: k.Program})
		poll()
		r.s.agents.typingFirst = map[string]bool{"other": true}
		if back := keysFor(r, poll, 30); len(back) != 9 || back[8] != 9 {
			t.Errorf("with a key every second it came back after %v seconds", back)
		}
	})
}

func TestTheNextStartDropsTheReasonOfTheOneBefore(t *testing.T) {
	eachWithHelpers(t, func(t *testing.T, k programs.Kind) {
		for _, other := range programs.All() {
			if other.ID == k.ID {
				continue
			}
			r, start, poll := noticeRig(t, k.ID)
			start()
			r.s.HandleAgentStarted(AgentStartedMsg{Name: "x", Requested: "x", Program: k.Program, FirstMessage: "hello", plain: true})
			poll()
			if !strings.Contains(r.h.Notice(), keptLine) {
				t.Fatalf("not shown: %q", r.h.Notice())
			}
			tmuxdesk.HelpersFor = nil
			r.s.startAgentWith(tmuxdesk.StartOptions{Program: other.Program, Name: "y", Dir: t.TempDir()}, r.alpha.ID, "", false, "")
			r.h.SetNotice("Starting y...")
			poll()
			if n := r.h.Notice(); n != "Starting y..." {
				t.Errorf("%s, while it starts: %q", other.ID, n)
			}
			r.s.HandleAgentStarted(AgentStartedMsg{Name: "y", Requested: "y", Program: other.Program})
			poll()
			if n := r.h.Notice(); !strings.Contains(n, "y") || strings.Contains(n, keptLine) {
				t.Errorf("%s, once started: %q", other.ID, n)
			}
		}
	})
}
