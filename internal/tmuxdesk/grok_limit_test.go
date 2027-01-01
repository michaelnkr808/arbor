package tmuxdesk

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	grokLimitScreen    = "usage-limit-card-80x24"
	grokLimitDismissed = "usage-limit-card-dismissed-80x24"
	grokLimitSays      = "Weekly usage limit reached. It resets in 6 days."
)

func newGrokLimitRig(t *testing.T, mode string) *quitRig {
	t.Helper()
	d, run := privateDesk(t)
	d.PollEvery, d.quitShow, d.quitEnd = 50*time.Millisecond, 2*time.Second, 2*time.Second
	files := []string{"grok-limit-standin.sh", filepath.Join("grok", grokLimitScreen+".txt"), filepath.Join("grok", grokLimitDismissed+".txt")}
	for i, f := range files {
		full, err := filepath.Abs(filepath.Join("testdata", f))
		if err != nil {
			t.Fatal(err)
		}
		files[i] = full
	}
	r := &quitRig{d: d, run: run, log: filepath.Join(t.TempDir(), "keys.log")}
	out := run("new-session", "-d", "-s", "kid", "-x", "80", "-y", "24", "-P", "-F", "#{pane_id}\t#{pane_pid}", "/bin/sh", files[0], r.log, mode, files[1], files[2])
	pane, pid, _ := strings.Cut(strings.TrimSpace(out), "\t")
	r.pane = pane
	var err error
	if r.pid, err = strconv.Atoi(pid); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); GrokLimit(r.screen()) == ""; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the stand-in did not start:\n%s", r.screen())
		}
	}
	return r
}

func restQuit() context.Context {
	return WithQuitOnlyAtRest(WithQuitKeepingText(context.Background()))
}

func TestTheGrokUsageLimitCardIsReadAsTheLimit(t *testing.T) {
	screen := grokScreen(t, grokLimitScreen)
	if got := GrokLimit(screen); got != grokLimitSays {
		t.Errorf("limit %q", got)
	}
	if got := GrokNotIdle(screen); got != GrokLimitWhy {
		t.Errorf("not idle %q", got)
	}
	if got := GrokHoldsBack(screen); got != GrokLimitWhy {
		t.Errorf("holds back %q", got)
	}
	if r, why := GrokReadiness(screen); r == Ready || why != GrokLimitWhy {
		t.Errorf("readiness %v %q", r, why)
	}
	if GrokAsked(screen).Read() || parseGrokApproval(cleanLines(screen)).Kind != PromptNone {
		t.Error("the card can be answered with a number")
	}
	if got := GrokNotIdle(grokScreen(t, grokLimitDismissed)); got != "" {
		t.Errorf("once dismissed: %q", got)
	}
}

func TestTheGrokUsageLimitCardWordsElsewhereAreNotTheCard(t *testing.T) {
	screen := grokScreen(t, grokLimitScreen)
	lines := strings.Split(screen, "\n")
	idle := grokScreen(t, grokLimitDismissed)
	box := strings.Index(idle, "  ╭")
	quoted := idle[:box] + strings.Join(lines[10:], "\n") + "\n" + idle[box:]
	if got := GrokLimit(quoted); got != "" {
		t.Errorf("the card quoted above an idle box: %q", got)
	}
	if got := GrokNotIdle(quoted); got != "" {
		t.Errorf("an idle box under the quoted card: %q", got)
	}
	for name, changed := range map[string]string{
		"title cut off":        strings.Join(lines[12:], "\n"),
		"top of the card cut":  strings.Join(lines[11:], "\n"),
		"no footer":            strings.Join(lines[:20], "\n"),
		"no card":              strings.Join(append(append([]string{}, lines[:10]...), lines[20:]...), "\n"),
		"no dismiss key":       strings.Replace(screen, "Shift+x:dismiss", "", 1),
		"no first choice":      strings.Replace(screen, "1 (○) Upgrade Plan", "", 1),
		"no second choice":     strings.Replace(screen, "2 (○) Try Again", "", 1),
		"another choice":       strings.Replace(screen, "Try Again", "Buy Credits", 1),
		"another title":        strings.Replace(screen, "Weekly usage limit reached.", "Pick a plan to go on.", 1),
		"more after the title": strings.Replace(screen, "in 6 days.", "in 6 days. Or so it said", 1),
	} {
		if got := GrokLimit(changed); got != "" {
			t.Errorf("%s: read as the card (%q)", name, got)
		}
		if GrokNotIdle(changed) == "" || grokQuitReady(changed) == "" {
			t.Errorf("%s: read as idle", name)
		}
	}
}

func TestAGrokAgentAtItsUsageLimitCardIsQuitWithOneShiftXAndItsOwnExit(t *testing.T) {
	r, q := newGrokLimitRig(t, ""), programs.ByID(programs.IDGrok).Quit()
	if why := r.d.QuitBlocked(context.Background(), "kid", r.pane, r.pid, q); why != "" {
		t.Fatalf("blocked: %q", why)
	}
	if got := r.entered(); got != "" {
		t.Fatalf("the look before the question typed %q", got)
	}
	_, try, err := r.d.QuitStarted(restQuit(), "kid", r.pane, r.pid, q)
	if err != nil || !try.Entered || !try.Quit || try.Why != "" {
		t.Fatalf("quit %+v %v\n%s", try, err, r.entered())
	}
	if got := r.entered(); got != "key X\n"+typedExit+"enter /exit\n" {
		t.Errorf("keys %q", got)
	}
}

func TestWhatIsFoundBehindTheGrokUsageLimitCardStillStopsTheQuit(t *testing.T) {
	for mode, want := range map[string]string{
		"draft": "Arbor did not type /exit: " + HeldByDraft,
		"busy":  "Arbor did not type /exit: it is working",
		"stays": "Arbor did not type /exit: " + grokLimitInWay,
	} {
		t.Run(mode, func(t *testing.T) {
			r := newGrokLimitRig(t, mode)
			_, try, err := r.d.QuitStarted(restQuit(), "kid", r.pane, r.pid, programs.ByID(programs.IDGrok).Quit())
			if err == nil || err.Error() != want || try.Entered || try.Quit {
				t.Errorf("quit %+v %v, want %q", try, err, want)
			}
			if got := r.entered(); got != "key X\n" {
				t.Errorf("keys %q", got)
			}
			if r.paneGone() {
				t.Error("the agent was ended")
			}
		})
	}
}

func TestNoKeyGoesToTheGrokUsageLimitCardOfAnotherAgentOrInCopyMode(t *testing.T) {
	r, q := newGrokLimitRig(t, ""), programs.ByID(programs.IDGrok).Quit()
	if try := r.d.tryQuit(restQuit(), "kid", r.pane, r.pid+100000, q); try.Entered || try.Why == "" {
		t.Errorf("another process: %+v", try)
	}
	r.run("copy-mode", "-t", r.pane)
	if try := r.d.tryQuit(restQuit(), "kid", r.pane, r.pid, q); try.Entered || try.Why == "" {
		t.Errorf("copy mode: %+v", try)
	}
	if got := r.entered(); got != "" {
		t.Errorf("keys %q", got)
	}
}

func TestAMessageForAGrokAgentAtItsUsageLimitCardIsHeldBack(t *testing.T) {
	program := programs.ByID(programs.IDGrok).Program
	if ok, why := ReplyReady(grokScreen(t, grokLimitScreen), program); ok || why != GrokLimitWhy {
		t.Errorf("reply ready %v, %q", ok, why)
	}
	if ok, why := ReplyReady(grokScreen(t, grokLimitDismissed), program); !ok {
		t.Errorf("once dismissed: %q", why)
	}
}
