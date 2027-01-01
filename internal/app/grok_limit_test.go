package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const (
	limitDismissed = "its usage limit notice will be dismissed"
	limitWayOn     = "; if you changed your login or plan, :restart keen first, or wait until the limit resets"
)

type limitRig struct {
	*cutRig
	bin string
}

func newLimitRig(t *testing.T, mode string) *limitRig {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	realProcesses(t)
	stand := filepath.Join(t.TempDir(), "standin")
	if out, err := exec.Command("go", "build", "-o", stand, "./testdata/fakegroklimit").CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v %s", err, out)
	}
	r := &limitRig{cutRig: newCutRig(t, programs.ByID(programs.IDGrok), stand)}
	bin, err := exec.LookPath("grok")
	if err != nil {
		t.Fatal(err)
	}
	r.bin = filepath.Dir(bin)
	r.put(filepath.Join(r.bin, "card.txt"), screenFile(t, "tmuxdesk", "testdata", "grok", "usage-limit-card-80x24.txt"))
	r.put(filepath.Join(r.bin, "box.txt"), screenFile(t, "tmuxdesk", "testdata", "grok", "usage-limit-card-dismissed-80x24.txt"))
	r.running()
	r.put(filepath.Join(r.bin, "mode"), mode)
	for deadline := time.Now().Add(10 * time.Second); tmuxdesk.GrokLimit(r.tmux("capture-pane", "-p", "-t", r.pane())) == ""; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the stand-in shows no card")
		}
	}
	r.polls(3)
	if row, _ := rowNamed(r.m, "keen"); !row.NeedsYou() || row.Asks != "Weekly usage limit reached. It resets in 6 days." {
		t.Fatalf("the row says %q, %q", row.State, row.Asks)
	}
	r.put(filepath.Join(r.bin, "keys.log"), "")
	return r
}

func (r *limitRig) log() []string {
	data, err := os.ReadFile(filepath.Join(r.bin, "keys.log"))
	if err != nil {
		r.t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

var limitQuit = []string{"key 'X'", "key '/'", "key 'e'", "key 'x'", "key 'i'", "key 't'", `key '\r'`}

func (r *limitRig) startedOnceAfterOneShiftX(old string) {
	r.t.Helper()
	r.polls(3)
	if n := r.oneOf("after it"); n.ResumeID != r.conv {
		r.t.Errorf("the record is in %q, want %q", n.ResumeID, r.conv)
	}
	if r.pane() == old {
		r.t.Error("the old pane still runs")
	}
	log := r.log()
	if len(log) != len(limitQuit)+1 || !slices.Equal(log[:len(limitQuit)], limitQuit) {
		r.t.Fatalf("keys %q", log)
	}
	if last := log[len(log)-1]; !strings.HasPrefix(last, "start ") || !strings.Contains(last, "--resume "+r.conv) {
		r.t.Errorf("started with %q", last)
	}
}

func (r *limitRig) asks(word string) tea.Cmd {
	r.t.Helper()
	r.pointed()
	colon(r.m, word)
	if !r.m.tv.ConfirmOpen() {
		r.t.Fatalf(":%s asked nothing: %q", word, r.m.notice)
	}
	if got := strings.Join(strings.Fields(r.m.View()), " "); !strings.Contains(got, limitDismissed) {
		r.t.Errorf("the question does not say the notice will be dismissed:\n%s", r.m.View())
	}
	return pressCmd(r.m, "y")
}

func TestRestartTakesAGrokAgentPastItsUsageLimitCard(t *testing.T) {
	for _, word := range []string{"restart keen", "restart"} {
		t.Run(word, func(t *testing.T) {
			r := newLimitRig(t, "card")
			old := r.pane()
			r.settles(r.asks(word))
			r.startedOnceAfterOneShiftX(old)
		})
	}
}

func TestWTakesAGrokAgentPastItsUsageLimitCardAndStartsItAgain(t *testing.T) {
	r := newLimitRig(t, "card")
	old := r.pane()
	r.pauses()
	if log := r.log(); !slices.Equal(log, limitQuit) {
		t.Fatalf("keys %q", log)
	}
	r.pressesW()
	r.startedOnceAfterOneShiftX(old)
}

func TestAGrokUsageLimitCardThatStaysLeavesTheAgentAlone(t *testing.T) {
	for name, stop := range map[string]func(r *limitRig){
		"restart": func(r *limitRig) { r.settles(r.asks("restart keen")) },
		"w": func(r *limitRig) {
			r.presses("w")
			r.settles(pressCmd(r.m, "y"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newLimitRig(t, "stays")
			old := r.pane()
			stop(r)
			if !strings.Contains(r.m.notice, tmuxdesk.GrokLimitWhy) {
				t.Errorf("notice %q", r.m.notice)
			}
			r.polls(3)
			r.oneOf("after it")
			if r.pane() != old {
				t.Error("the agent was started again")
			}
			if log := r.log(); !slices.Equal(log, limitQuit[:1]) {
				t.Errorf("keys %q", log)
			}
		})
	}
}

func TestRestartSaysTheWholeReasonWhenTheUsageLimitCardStays(t *testing.T) {
	r := newLimitRig(t, "stays")
	r.settles(r.asks("restart keen"))
	if want := "Restarted 0 of 1 agents. Failed: keen (not stopped: Arbor did not type /exit: " + tmuxdesk.GrokLimitWhy + ", and its limit card is in the way)"; r.m.notice != want {
		t.Errorf("notice %q, want %q", r.m.notice, want)
	}
}

func TestCloseLeavesAGrokAgentAtItsUsageLimitCardAndSaysTheWayOn(t *testing.T) {
	r := newLimitRig(t, "card")
	r.pointed()
	colon(r.m, "close")
	if want := "Not closed: keen: " + tmuxdesk.GrokLimitWhy + limitWayOn; r.m.notice != want || r.m.closing.phase != closeNone {
		t.Errorf("phase %v, notice %q, want %q", r.m.closing.phase, r.m.notice, want)
	}
	if log := r.log(); !slices.Equal(log, []string{""}) {
		t.Errorf("keys %q", log)
	}
}
