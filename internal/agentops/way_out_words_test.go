package agentops

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestAStoppedMuseCodeAgentWhoseSessionArborCantTellIsGivenTheWayOut(t *testing.T) {
	const way = "run muse resume <id> in its folder"
	for name, set := range map[string]func(t *testing.T, r *foldRig, data string, a, b *museInFolder){
		"no session learned": func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			a.n.ResumeID = ""
			if err := os.Remove(a.lock); err != nil {
				t.Fatal(err)
			}
		},
		"another record has it": func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			b.n.ResumeID = museSession
		},
		"its last process left another lock": func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			museRan(t, data, r.repo, museThird, a.pid, time.Minute)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, data, a, b := twoMuseInTheFolder(t)
			syncTimes(r.st, 1)
			a.end()
			a.n.Paused = true
			set(t, r, data, a, b)
			r.pressW(t, a)
			if !a.n.Paused || len(r.h.resumes) != 0 || !strings.Contains(r.h.notice, way) {
				t.Errorf("w on the paused agent: %q", r.h.notice)
			}
			if a.n.ResumeID == "" {
				return
			}
			a.n.Paused, a.n.StoppedByRestart = false, true
			drain(t, r.st, r.st.restoreOne(a.n))
			if !a.n.StoppedByRestart || len(r.h.restores) != 0 || !strings.Contains(r.h.notice, way) {
				t.Errorf("w after a restart: %q", r.h.notice)
			}
		})
	}
}

func TestJustAfterNewInCodexTheWayOutIsNotCut(t *testing.T) {
	r, home, a, _, rows := twoInTheFolder(t)
	l := noCodexProcesses(t, home)
	l.opens(t, 300, reportedA, reportedC)
	r.h.restartRows, r.h.polled = rows[:1], true
	for name, act := range map[string]func(){
		"w":             func() { r.wOn(t, a) },
		":restart":      func() { drain(t, r.st, r.st.BeginRestartAll()) },
		":restart NAME": func() { drain(t, r.st, r.st.BeginRestartOne(rows[0].Key)) },
	} {
		r.h.notice = ""
		act()
		said := strings.Join(strings.Fields(strings.Join(ui.WrapNote(r.h.notice, 80, 3), " ")), " ")
		for _, want := range []string{"try again in a minute", "Codex keeps the conversation you left open for about a minute"} {
			if r.st.AgentFoldOpen() || !strings.Contains(said, want) {
				t.Errorf("%s: the three rows of 80 lack %q: %q", name, want, said)
			}
		}
	}
	if len(r.h.stopCalls) != 0 {
		t.Errorf("stops %v", r.h.stopCalls)
	}
}
