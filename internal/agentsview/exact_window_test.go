package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func exactWindowRig(t *testing.T, exact func(printed string, asked time.Time) map[int]claudecode.ExactStart) (*pollRig, string) {
	t.Helper()
	r := newPollRig(t)
	r.add(t, pollAgent{id: "term-c", sid: "conv-c", session: "cw", pane: "%50", pid: 4501, cwd: r.web.Path, wrappers: []int{4500}})
	r.procs.starts[4500] = "Fri Nov 13 04:21:00 2026"
	r.procs.starts[os.Getpid()] = "Fri Nov 13 03:00:00 2026"
	printed := r.procs.starts[4501]
	asked := tracking.ParseStart(printed).Add(1500 * time.Millisecond)
	r.s.agents.Started = map[string]StartedAgent{"cw": {At: asked, ProjectID: r.web.ID, Dir: r.web.Path, Pane: "%50", PID: 4500, Start: r.procs.starts[4500]}}
	r.s.agents.exactStarts = func([]int) (map[int]claudecode.ExactStart, string) { return exact(printed, asked), "" }
	r.poll(t)
	return r, r.s.whoIs(sessionOf(t, r.s, "term-c")).journal
}

func TestAWrappedClaudeIsJudgedByItsExactStartWherePsReadsItEarly(t *testing.T) {
	_, journal := exactWindowRig(t, func(printed string, asked time.Time) map[int]claudecode.ExactStart {
		return map[int]claudecode.ExactStart{4501: {Printed: printed, At: asked.Add(300 * time.Millisecond)}}
	})
	if journal != "cw" {
		t.Errorf("a claude that started after the start was asked, which ps reads as a second and a half before it, is not the start's: journal %q", journal)
	}
}

func TestTheExactStartKeepsOutAClaudeThatStartedBeforeTheAsk(t *testing.T) {
	_, journal := exactWindowRig(t, func(printed string, asked time.Time) map[int]claudecode.ExactStart {
		return map[int]claudecode.ExactStart{4501: {Printed: printed, At: asked.Add(-1100 * time.Millisecond)}}
	})
	if journal != "" {
		t.Errorf("a claude that started more than a second before the ask is taken for the start: journal %q", journal)
	}
}

func TestAnExactStartOfAnotherProcessIsNotUsed(t *testing.T) {
	_, journal := exactWindowRig(t, func(printed string, asked time.Time) map[int]claudecode.ExactStart {
		return map[int]claudecode.ExactStart{4501: {Printed: "Fri Nov 13 05:00:00 2026", At: asked.Add(300 * time.Millisecond)}}
	})
	if journal != "" {
		t.Errorf("the exact start of a process ps names otherwise is used: journal %q", journal)
	}
}

func startTimeLines(logs []string) []string {
	var out []string
	for _, l := range logs {
		if strings.HasPrefix(l, "Start times: ") {
			out = append(out, l)
		}
	}
	return out
}

func TestALinuxClaudeWithNoExactStartIsLoggedOncePerCause(t *testing.T) {
	r, _ := exactWindowRig(t, func(string, time.Time) map[int]claudecode.ExactStart { return map[int]claudecode.ExactStart{} })
	r.poll(t)
	got := startTimeLines(r.h.logs)
	if len(got) != 1 || !strings.Contains(got[0], "/proc/<pid>/stat could not be read") {
		t.Fatalf("log after two polls of a claude /proc gave no start for: %q", got)
	}
	r.s.agents.exactStarts = func([]int) (map[int]claudecode.ExactStart, string) {
		return map[int]claudecode.ExactStart{4501: {Printed: "Fri Nov 13 05:00:00 2026"}}, ""
	}
	r.poll(t)
	r.poll(t)
	if got := startTimeLines(r.h.logs); len(got) != 2 || !strings.Contains(got[1], "ps prints a listed claude's start otherwise") {
		t.Errorf("log after a second cause, polled twice: %q", got)
	}
}

func TestAnExactStartReaderThatCantReadIsLoggedOnce(t *testing.T) {
	r, _ := exactWindowRig(t, func(string, time.Time) map[int]claudecode.ExactStart { return nil })
	r.s.agents.exactStarts = func([]int) (map[int]claudecode.ExactStart, string) { return nil, "no tick rate in /proc/self/auxv" }
	r.poll(t)
	r.poll(t)
	if got := startTimeLines(r.h.logs); len(got) != 1 || !strings.Contains(got[0], "no tick rate") {
		t.Errorf("log after two polls with no tick rate: %q", got)
	}
}

func TestNoExactStartWhereTheSystemGivesNoneIsNotLogged(t *testing.T) {
	r, _ := exactWindowRig(t, func(string, time.Time) map[int]claudecode.ExactStart { return nil })
	r.poll(t)
	if got := startTimeLines(r.h.logs); len(got) != 0 {
		t.Errorf("a system with no exact starts (the Mac) logs: %q", got)
	}
}
