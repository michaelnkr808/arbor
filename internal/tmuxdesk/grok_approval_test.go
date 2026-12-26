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

const grokFromSource = "-composed-from-source"

func TestGrokApprovalPromptsReadAsAQuestion(t *testing.T) {
	for _, name := range []string{
		"approval-command", "approval-command-80x24", "approval-command-parked", "approval-command-from-dashboard",
		"approval-command-older-order", "approval-long-command", "approval-edit", "approval-tool-of-a-subagent", "approval-feedback-typed",
	} {
		screen := grokScreen(t, name+grokFromSource)
		if got, _ := GrokReadiness(screen); got != NotReadyAsking {
			t.Errorf("%s: readiness %v", name, got)
		}
		if got := GrokNotIdle(screen); got != GrokAsksWhy {
			t.Errorf("%s: not idle: %q", name, got)
		}
		if got := grokQuitReady(screen); got != HeldByQuestion {
			t.Errorf("%s: quit: %q", name, got)
		}
		if got := GrokHoldsBack(screen); got != HeldByQuestion {
			t.Errorf("%s: holds back: %q", name, got)
		}
	}
}

func TestWhatGrokAsksToDoIsReadFromItsApprovalPrompt(t *testing.T) {
	const always = "Yes, and don't ask again for anything (always-approve mode)"
	command := Question{"Remove the hello-arbor folder\nrm -r hello-arbor",
		"1. Always allow: rm -r hello-arbor\n2. Yes, proceed\n3. No, reject (type to add feedback)\n4. Never allow: rm\n" + always}
	for name, c := range map[string]struct {
		want Question
		asks string
	}{
		"approval-command":        {command, "Grok Build asks for your permission: Remove the hello-arbor folder rm -r hello-arbor"},
		"approval-command-80x24":  {command, "Grok Build asks for your permission: Remove the hello-arbor folder rm -r hello-arbor"},
		"approval-command-parked": {command, "Grok Build asks for your permission: Remove the hello-arbor folder rm -r hello-arbor"},
		"approval-long-command":   {Question{}, "Grok Build asks for your permission: Run the checks go vet ./... && go test ./internal/one && go test ./internal/two && go test ./internal/three && ... Ctrl-F to expand"},
		"approval-edit": {Question{"Allow Edit to /private/tmp/work/grokproj/notes.txt?",
			"1. Yes, allow edits in /private/tmp/work/grokproj/ and memory for this session\n2. Yes\n3. No, reject (type to add feedback)\n" + always},
			"Allow Edit to /private/tmp/work/grokproj/notes.txt?"},
		"approval-tool-of-a-subagent": {Question{"Subagent \"find callers\" (explore):\nAllow (Linear) List Issues?\n(Linear) List Issues\n{\n\"team\": \"ARB\"\n}",
			"1. Always allow: (Linear) List Issues\n2. Yes\n3. No, reject (type to add feedback)\n4. Never allow: (Linear) List Issues\n" + always},
			"Subagent \"find callers\" (explore): Allow (Linear) List Issues? (Linear) List Issues { \"team\": \"ARB\" }"},
	} {
		screen := grokScreen(t, name+grokFromSource)
		if got := GrokAsked(screen); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
		if got := GrokAsking(screen); got != c.asks {
			t.Errorf("%s: asks %q", name, got)
		}
	}
	if got := GrokAsking(grokScreen(t, "trust-question")); got != GrokQuestion {
		t.Errorf("the trust question asks %q", got)
	}
}

func TestOnlyAnOpenGrokApprovalPromptCounts(t *testing.T) {
	prompt := grokScreen(t, "approval-command"+grokFromSource)
	card := prompt[strings.Index(prompt, "  ┃"):strings.LastIndex(prompt, "  1/5:select")]
	idle := grokScreen(t, "idle-empty")
	at := strings.LastIndex(idle, "  ╭")
	if got := GrokNotIdle(idle[:at] + card + idle[at:]); got != "" {
		t.Errorf("a prompt quoted above an empty box: %q", got)
	}
	for name, change := range map[string][2]string{
		"another card with choices": {card, "  ┃\n  ┃  Which branch?\n  ┃\n  ┃  1 (●) main\n  ┃  2 (○) dev\n  ┃\n\n"},
		"the stop panel":            {card, "  ┃\n  ┃  Subagents are still running. Stop them?\n  ┃\n  ┃  1 (●) Stop all\n  ┃  2 (○) Keep running\n  ┃\n\n"},
		"rows out of order":         {"  ┃  2 (●) Yes, proceed", "  ┃  7 (●) Yes, proceed"},
		"rows with no bar":          {"  ┃", "   "},
	} {
		screen := strings.ReplaceAll(prompt, change[0], change[1])
		if screen == prompt {
			t.Fatalf("%s: nothing changed", name)
		}
		if got := GrokNotIdle(screen); got == GrokAsksWhy {
			t.Errorf("%s: read as an approval prompt", name)
		}
		if got, _ := GrokReadiness(screen); got == Ready {
			t.Errorf("%s: a message would be typed", name)
		}
	}
}

func TestAGrokSessionOpenedFromItsDashboardIsIdleAtAnEmptyBox(t *testing.T) {
	for _, name := range []string{"dashboard-idle", "dashboard-idle-alone"} {
		screen := grokScreen(t, name+"-composed-from-a-look")
		if got, why := GrokReadiness(screen); got != Ready {
			t.Errorf("%s: readiness %v (%q)", name, got, why)
		}
		if got := GrokNotIdle(screen); got != "" {
			t.Errorf("%s: %q", name, got)
		}
		if got := GrokHoldsBack(screen); got != "" {
			t.Errorf("%s: quit %q", name, got)
		}
	}
	for name, want := range map[string]string{
		"dashboard-not-focused": GrokUnfocusedWhy,
		"dashboard-draft":       GrokDraftWhy,
		"dashboard-running":     GrokUnreadWhy,
	} {
		screen := grokScreen(t, name+grokFromSource)
		if got := GrokNotIdle(screen); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
		if got, _ := GrokReadiness(screen); got == Ready {
			t.Errorf("%s: a message would be typed", name)
		}
		if grokQuitReady(screen) == "" {
			t.Errorf("%s: /exit would be typed", name)
		}
	}
	if !grokPasted(grokScreen(t, "dashboard-draft"+grokFromSource), "hi there") {
		t.Error("a message pasted there is not seen in the box")
	}
}

func newGrokScreenRig(t *testing.T, screen string) *quitRig {
	t.Helper()
	d, run := privateDesk(t)
	d.PollEvery, d.quitShow, d.quitEnd = 50*time.Millisecond, 2*time.Second, 2*time.Second
	stand, err := filepath.Abs(filepath.Join("testdata", "grok-screen-standin.sh"))
	if err != nil {
		t.Fatal(err)
	}
	shown, err := filepath.Abs(filepath.Join("testdata", "grok", screen+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	r := &quitRig{d: d, run: run, log: filepath.Join(t.TempDir(), "keys.log")}
	out := run("new-session", "-d", "-s", "kid", "-x", "130", "-y", "40", "-P", "-F", "#{pane_id}\t#{pane_pid}", "/bin/sh", stand, r.log, shown)
	pane, pid, _ := strings.Cut(strings.TrimSpace(out), "\t")
	r.pane = pane
	if r.pid, err = strconv.Atoi(pid); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(r.screen(), "Ctrl+"); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the stand-in did not start")
		}
	}
	return r
}

func TestNothingIsTypedIntoAGrokApprovalPrompt(t *testing.T) {
	r := newGrokScreenRig(t, "approval-command"+grokFromSource)
	ctx := context.Background()
	if _, err := r.d.Reply(ctx, Target{PaneID: r.pane, Session: "kid"}, programs.ByID(programs.IDGrok).Program, "go on"); err == nil {
		t.Error("a reply went into the prompt")
	}
	try := r.d.tryQuit(ctx, "kid", r.pane, r.pid, programs.ByID(programs.IDGrok).Quit())
	if try.Entered || try.Why != "Arbor did not type /exit: it is asking a question" {
		t.Errorf("quit %+v", try)
	}
	if got := r.entered(); got != "" {
		t.Errorf("keys reached the prompt: %q", got)
	}
}

func TestAGrokSessionOpenedFromItsDashboardIsQuitWithItsOwnExit(t *testing.T) {
	r := newGrokScreenRig(t, "dashboard-idle-composed-from-a-look")
	try := r.d.tryQuit(context.Background(), "kid", r.pane, r.pid, programs.ByID(programs.IDGrok).Quit())
	if !try.Entered || !try.Quit || try.Why != "" {
		t.Fatalf("quit %+v", try)
	}
	if got := r.entered(); got != typedExit+"enter /exit\n" {
		t.Errorf("keys %q", got)
	}
}
