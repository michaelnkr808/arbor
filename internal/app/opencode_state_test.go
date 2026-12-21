package app

import (
	"reflect"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
)

// A stand-in OpenCode pane: the fake tmux runs no opencode, it answers
// capture-pane with these screens. Each row is drawn the way OpenCode's own
// source draws it, tag v2.4.6 of github.com/anomalyco/opencode (the same in
// v2.5.1), under packages/tui/src, padding rows included, and matches what a
// real OpenCode 2.4.6 drew in tmux. The prompt (component/prompt/index.tsx):
// the prompt box's rows down its left border "┃", the metadata row
// (PromptMetadataRow 2036), the bottom rule "╹▀▀▀" (2052-2078) and the status
// row (2079-2163): the spinner and "esc interrupt" while the session runs
// (PromptInterruptStatus 137-172, ui/spinner.ts createFrames), the session's
// folder while it is idle (footerLocation 1786-1793), then the context usage
// once it has an answer or "shift+tab agents" before that, and "ctrl+p
// commands" (feature-plugins/prompt/footer.tsx). The permission request
// (routes/session/permission.tsx SessionQuestion 501-613): a padding row, "△
// Permission required" (200-215), a gap row, the command (181-197), a padding
// row, the action row's padding row (545), the options and hints (553-612),
// and the action row's padding row below (548). The conversation is made up.
const (
	ocAppPrompt     = "  Fix the typo in the README\n\n   → Read README.md\n\n  ┃\n  ┃\n  ┃\n  ┃  Build · Big Pickle OpenCode\n  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\n"
	ocAppWorking    = ocAppPrompt + "   ⬝⬝■■⬝⬝⬝⬝ esc interrupt               ↓ 1 shell · 12.3K (6%)  ctrl+p commands\n"
	ocAppIdle       = ocAppPrompt + "  ~/code/app:main                                    12.3K (6%)  ctrl+p commands\n"
	ocAppNew        = ocAppPrompt + "  ~/code/app:main                     shift+tab agents  ctrl+p commands\n"
	ocAppPermission = "  Fix the typo in the README\n\n┃\n┃  △ Permission required\n┃\n┃  $ go test ./...\n┃\n┃\n┃   Allow once   Always allow   Reject                ctrl+f fullscreen  ⇆ select  enter confirm\n┃\n"
)

func openCodeStateEnv(t *testing.T, screen string) *deskEnv {
	t.Helper()
	e := newDeskEnv(t)
	e.setSessions("oc")
	e.setPanes(openCodePaneLine("oc", e.a.Path))
	e.listing()
	setCapture(t, screen)
	e.poll(t)
	return e
}

func openCodeRowOf(t *testing.T, m *Model) agentsview.Row {
	t.Helper()
	for _, r := range m.agents.AgentRows() {
		if r.Key == "opencode:oc" {
			return r
		}
	}
	t.Fatalf("no OpenCode row in %v", rowNames(m))
	return agentsview.Row{}
}

func pipelineStateOf(t *testing.T, m *Model) pipeline.AgentState {
	t.Helper()
	for _, a := range m.pipelineFacts().Agents {
		if a.Key == "opencode:oc" {
			return a.State
		}
	}
	t.Fatalf("no OpenCode agent on the Pipeline page")
	return pipeline.StateIdle
}

func TestAnOpenCodeRowShowsWhatItsScreenShows(t *testing.T) {
	for name, c := range map[string]struct {
		screen, state, one string
		needsYou           bool
		pipe               pipeline.AgentState
	}{
		"working":      {ocAppWorking, "working", "work", false, pipeline.StateWorking},
		"asking":       {ocAppPermission, "needs you", "asks", true, pipeline.StateNeedsYou},
		"idle":         {ocAppIdle, "idle", "idle", false, pipeline.StateIdle},
		"not readable": {ocAppCutMark, "unknown", "live", false, pipeline.StateIdle},
	} {
		e := openCodeStateEnv(t, c.screen)
		row := openCodeRowOf(t, e.m)
		if row.State != c.state || row.NeedsYou() != c.needsYou {
			t.Errorf("%s: row %q, needs you %v", name, row.State, row.NeedsYou())
		}
		if word, _ := oneStateOf(row); word != c.one {
			t.Errorf("%s: one-screen word %q, want %q", name, word, c.one)
		}
		if got := pipelineStateOf(t, e.m); got != c.pipe {
			t.Errorf("%s: Pipeline state %d, want %d", name, got, c.pipe)
		}
		if got := len(e.tmuxCallsNamed(t, "send-keys")) + len(e.tmuxCallsNamed(t, "paste-buffer")); got != 0 {
			t.Errorf("%s: the read typed into the pane", name)
		}
	}
}

func openCodeNotifyDesk(t *testing.T) *notifyDesk {
	t.Helper()
	d := newNotifyDesk(t)
	d.setSessions("oc")
	d.setPanes(openCodePaneLine("oc", d.a.Path))
	d.listing()
	return d
}

func TestAnOpenCodeAgentThatStartsAskingNotifiesOnce(t *testing.T) {
	d := openCodeNotifyDesk(t)
	setCapture(t, ocAppWorking)
	d.pollAndSend(t)
	if len(d.alerts(t)) != 0 {
		t.Fatalf("the first poll made noise: %v", d.alerts(t))
	}
	setCapture(t, ocAppPermission)
	d.pollAndSend(t)
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("oc needs you")}) {
		t.Fatalf("notifications = %v", got)
	}
	d.pollAndSend(t)
	if len(d.alerts(t)) != 1 {
		t.Errorf("repeated: %v", d.alerts(t))
	}
}

func TestAnOpenCodeAgentThatFinishesATurnNotifiesOnceAfterTwoIdlePolls(t *testing.T) {
	d := openCodeNotifyDesk(t)
	for i, screen := range []string{ocAppWorking, ocAppIdle, ocAppIdle, ocAppIdle} {
		setCapture(t, screen)
		d.pollAndSend(t)
		want := 0
		if i >= 2 {
			want = 1
		}
		if got := d.alerts(t); len(got) != want {
			t.Fatalf("poll %d: notifications = %v", i+1, got)
		}
	}
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("oc finished")}) {
		t.Errorf("notifications = %v", got)
	}
}

func TestAnOpenCodeQuestionUnreadableForOnePollRingsOnce(t *testing.T) {
	d := openCodeNotifyDesk(t)
	for _, screen := range []string{ocAppWorking, ocAppPermission, ocAppCutMark, ocAppPermission} {
		setCapture(t, screen)
		d.pollAndSend(t)
	}
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("oc needs you")}) {
		t.Errorf("notifications = %v", got)
	}
}

func TestAnOpenCodeScreenItCannotReadNeverNotifies(t *testing.T) {
	d := openCodeNotifyDesk(t)
	for _, screen := range []string{ocAppWorking, ocAppCutMark, ocAppWorking, "", ocAppCutMark, ocAppIdle, ocAppWorking, ocAppIdle} {
		setCapture(t, screen)
		d.pollAndSend(t)
	}
	if got := d.alerts(t); len(got) != 0 {
		t.Errorf("notifications = %v", got)
	}
}

func TestAMutedOpenCodeAgentStaysQuiet(t *testing.T) {
	d := openCodeNotifyDesk(t)
	setCapture(t, ocAppWorking)
	d.pollAndSend(t)
	if _, err := d.ws.SetMuted("oc", true); err != nil {
		t.Fatal(err)
	}
	setCapture(t, ocAppPermission)
	d.pollAndSend(t)
	if got := d.alerts(t); len(got) != 0 {
		t.Errorf("a muted OpenCode agent notified: %v", got)
	}
}
