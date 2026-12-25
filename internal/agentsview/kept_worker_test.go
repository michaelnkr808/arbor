package agentsview

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	keptForParser = "Your message is kept: r on the worker build the parser brings it back; once it is not BLOCKED, r on ag does"
	parserRow     = "worker:s1:a"
)

func workerReplyRefused(t *testing.T) *listRig {
	t.Helper()
	r := newKeptRig(t, programs.All()[slices.IndexFunc(programs.All(), programs.Kind.IsClaudeCode)])
	r.crew(worker("a", "build the parser", true, blockedReport("ra", "which option?")), worker("b", "docs", true, blockedReport("rb", "where?")))
	openCrew(r.s, "claude:s1")
	r.s.agents.Sessions[0].State = claudecode.StateIdle
	r.setScreens(t, "_7", idleClaudeScreen)
	r.s.agents.CursorKey = parserRow
	r.openBox(t)
	r.run(t, r.enter(t, "use option b"))
	return r
}

func (r *listRig) crew(workers ...crew.Worker) {
	r.s.agents.Crews = map[string]crew.Lead{"s1": {Workers: workers}}
}

func TestAKeptReplyToABlockedWorkerComesBackOnTheRowItNames(t *testing.T) {
	r := workerReplyRefused(t)
	lead := r.s.agents.Answer.Kept.Who.shownName()
	want := strings.Replace(keptForParser, "r on ag", "r on "+lead, 1)
	if !strings.HasSuffix(r.h.notice, want) {
		t.Errorf("notice %q, want %q at its end", r.h.notice, want)
	}
	if got := r.box(t, "ag"); got != "" || r.h.notice != want {
		t.Errorf("r on the lead while it is BLOCKED: box %q, notice %q", got, r.h.notice)
	}
	r.key("esc")
	r.setScreens(t, "_7", idleClaudeScreen)
	r.s.agents.CursorKey = "worker:s1:b"
	r.openBox(t)
	if r.value() != "" {
		t.Errorf("another worker got %q", r.value())
	}
	r.key("esc")
	r.setScreens(t, "_7", idleClaudeScreen)
	r.s.agents.CursorKey = parserRow
	r.openBox(t)
	if r.value() != "use option b" || r.s.agents.Answer.Reply.Prefix != "Re build the parser: " || r.h.notice != "Your message is back in the box" {
		t.Errorf("r on the worker: box %q, prefix %q, notice %q", r.value(), r.s.agents.Answer.Reply.Prefix, r.h.notice)
	}
	if r.arrived() != 0 {
		t.Errorf("typed %d times", r.arrived())
	}
}

func TestAKeptReplyToAWorkerThatIsNotBlockedAnyMoreComesBackOnItsLead(t *testing.T) {
	for what, workers := range map[string][]crew.Worker{
		"done": {worker("a", "build the parser", true, doneReport)},
		"gone": nil,
	} {
		for _, screen := range []string{idleClaudeScreen, workingClaudeScreen} {
			r := workerReplyRefused(t)
			lead := r.s.agents.Answer.Kept.Who.shownName()
			r.crew(workers...)
			if what == "done" {
				r.s.agents.FinishedOpen = map[string]bool{"claude:s1": true}
				r.s.agents.CursorKey = parserRow
				if cmd, _ := r.key("r"); cmd != nil || !strings.HasSuffix(r.h.notice, "BLOCKED row. Your message is kept: r on "+lead+" brings it back") {
					t.Errorf("r on the worker: %q", r.h.notice)
				}
			}
			r.on(t, "ag")
			r.setScreens(t, "_7", screen)
			r.openBox(t)
			if want := "Your message for the worker build the parser, not BLOCKED any more, is back in the box, to " + lead; r.value() != "Re build the parser: use option b" || r.h.notice != want {
				t.Errorf("%s: r on the lead: box %q, notice %q", what, r.value(), r.h.notice)
			}
			if r.arrived() != 0 || len(r.unsent()) != 1 {
				t.Errorf("%s: typed %d times, not sent %q", what, r.arrived(), r.unsent())
			}
		}
	}
}
