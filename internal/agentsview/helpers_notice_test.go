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

func TestTheNoticeOfAFirstMessageKeepsTheReasonBesideIt(t *testing.T) {
	for _, k := range programs.All() {
		if !k.Has(programs.WorkerHelpers) {
			continue
		}
		t.Run(k.ID, func(t *testing.T) {
			r, start, poll := noticeRig(t, k.ID)
			start()
			r.s.HandleAgentStarted(AgentStartedMsg{Name: "x", Requested: "x", Program: k.Program, FirstMessage: "hello", plain: true})
			for range 3 {
				poll()
			}
			for i := range r.s.helperNotes {
				r.s.helperNotes[i].shown = time.Hour
			}
			poll()
			r.s.HandlePromptSent(PromptSentMsg{Name: "x", Lines: true})
			want := func(when string) {
				t.Helper()
				if n := r.h.Notice(); !strings.HasPrefix(n, "Sent its project lines to x as its first message; ") || strings.Count(n, keptLine) != 1 {
					t.Errorf("%s: %q", when, n)
				}
			}
			want("at once")
			poll()
			poll()
			want("two polls later")
			r.h.SetNotice("Done")
			poll()
			if n := r.h.Notice(); n != "Done" {
				t.Errorf("said again after it was read: %q", n)
			}
		})
	}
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
	r.s.helperNotes[0].shown = helperReadTime
	r.h.SetNotice("Done")
	poll()
	if n := r.h.Notice(); n != "Done" {
		t.Errorf("said again after it was read: %q", n)
	}
	if got := strings.Count(strings.Join(r.h.logs, "\n"), keptLine); got != 1 {
		t.Errorf("logged %d times", got)
	}
}
