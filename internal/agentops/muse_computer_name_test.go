package agentops

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func lockNamed(t *testing.T, lock string, pid int, computer string) {
	t.Helper()
	if err := os.WriteFile(lock, []byte("pid="+strconv.Itoa(pid)+"\nhost="+computer+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAMuseCodeAgentKeepsItsSessionWhenTheComputersNameChanges(t *testing.T) {
	for name, renamed := range map[string]string{"before Arbor learned it": "before", "after Arbor learned it": "after"} {
		t.Run(name, func(t *testing.T) {
			r, _, a, b := twoMuseInTheFolder(t)
			if renamed == "after" {
				syncTimes(r.st, 1)
			}
			lockNamed(t, a.lock, a.pid, "an-older-name")
			lockNamed(t, b.lock, b.pid, "an-older-name.local")
			syncTimes(r.st, 1)
			for at, want := range map[*museInFolder]string{a: museSession, b: museOther} {
				if id, why := r.st.conversationNow(at.n); at.n.ResumeID != want || id != want || why != "" {
					t.Errorf("%s: learned %q, now %q %q, want %s", at.row.Name, at.n.ResumeID, id, why, want)
				}
			}
			r.pressW(t, a)
			r.press(t, "y")
			if !a.n.Paused || a.n.ResumeID != museSession {
				t.Fatalf("paused %v in %q (notice %q)", a.n.Paused, a.n.ResumeID, r.h.notice)
			}
			r.pressW(t, a)
			if len(r.h.resumes) != 0 || !strings.Contains(r.h.notice, "open in another Muse Code right now") {
				t.Fatalf("resumed while its session is still open: %v %q", r.h.resumes, r.h.notice)
			}
			a.end()
			r.pressW(t, a)
			if want := []resumeCall{{museRuntime, museSession, r.repo, "par", false}}; !reflect.DeepEqual(r.h.resumes, want) {
				t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
			}
		})
	}
}

func TestTwoSessionsOfOneProcessCantBeToldApartByTheComputersName(t *testing.T) {
	r, data, a, _ := twoMuseInTheFolder(t)
	syncTimes(r.st, 1)
	lockNamed(t, filepath.Join(museRan(t, data, r.repo, museThird, a.pid, 2*time.Minute), ".session.lock"), a.pid, "an-older-name")
	if id, why := r.st.conversationNow(a.n); id != "" || !strings.Contains(why, "more than one session lock") {
		t.Errorf("%q %q", id, why)
	}
	r.pressW(t, a)
	if r.st.AgentFoldOpen() || a.n.Paused || len(r.h.stopCalls) != 0 {
		t.Errorf("paused %v, stops %v (notice %q)", a.n.Paused, r.h.stopCalls, r.h.notice)
	}
}

func TestAMuseCodeAgentInItsOwnWorktreeIsLearnedUnderAnOlderNameOfTheComputer(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	pid, _ := testkit.Process(t, "muse")
	start, err := claudecode.PSStart(pid)
	if err != nil {
		t.Fatal(err)
	}
	tracking.WriteProcess(r.child, tracking.Written{Pane: tracking.Pane{Server: r.h.server, Session: "add-b", ID: "%5", First: tracking.Proc{PID: pid, Start: start}}, At: time.Now()})
	lockNamed(t, filepath.Join(museRan(t, data, r.cwt, museSession, pid, time.Minute), ".session.lock"), pid, "an-older-name")
	polled(r.h, museListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	if id, why := r.st.conversationNow(r.child); r.child.ResumeID != museSession || id != museSession || why != "" {
		t.Errorf("learned %q, now %q %q", r.child.ResumeID, id, why)
	}
}
