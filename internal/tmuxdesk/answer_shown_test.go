package tmuxdesk

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// setOrigin rewrites the @arbor-origin mark of a pane ("" removes it).
func (sc *scene) setOrigin(t *testing.T, pane, mark string) {
	t.Helper()
	sc.srv.reload()
	p := &sc.srv.model.Panes[sc.srv.model.paneIdx(pane)]
	if p.Opts == nil {
		p.Opts = map[string]string{}
	}
	if mark == "" {
		delete(p.Opts, originOption)
	} else {
		p.Opts[originOption] = mark
	}
	sc.srv.save()
}

// An agent shown beside Arbor sits in Arbor's session; its mark names the
// session it came from, and typing into it (r, answers, :close) is allowed.
func TestCheckTargetShownPaneWithItsMarkPasses(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	if got := sc.srv.model.win(sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Win).Session; got != "desk" {
		t.Fatalf("shown pane is in session %q, want Arbor's desk", got)
	}
	if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); err != nil {
		t.Fatalf("checkTarget on the shown agent: %v", err)
	}
	// Codex too.
	mustToggle(t, sc, sc.codexTarget(), ProgramCodex, Switched)
	if err := sc.d.checkTarget(context.Background(), sc.codexTarget(), programs.ByProgram(ProgramCodex)); err != nil {
		t.Fatalf("checkTarget on the shown Codex agent: %v", err)
	}
	// The other checks still hold for a shown pane: a gone agent process.
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Switched)
	gone := sc.claudeTarget()
	gone.PID = 999
	if err := sc.d.checkTarget(context.Background(), gone, programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
		t.Fatalf("shown pane, gone agent: err = %v, want ErrNotAgent", err)
	}
	// And Arbor's own pane as the target is still refused. (Arbor is its
	// pane, not its session: another pane of its session is an agent like any
	// other, TestSidebarShowsAPaneFromAnotherWindowOfArborsSession.)
	own := Target{PaneID: sc.arbor, Session: "desk", PID: 101}
	if err := sc.d.checkTarget(context.Background(), own, programs.ByProgram(ProgramClaude)); err == nil {
		t.Fatal("Arbor's own pane as the target passed")
	}
}

func TestCheckTargetShownPaneBadMarkRefused(t *testing.T) {
	good := marker{Owner: 4242, Holder: "%99", SessionID: "$1", Session: "agent1", WindowID: "@2", Layout: "x", WindowName: "agent1"}
	other := good
	other.Session = "plain"
	for name, mark := range map[string]string{
		"missing":       "",
		"garbage":       "not a marker",
		"bad field":     "4242|%99|$1|agent1|@2|x|0|x|agent1",
		"other session": other.String(),
	} {
		t.Run(name, func(t *testing.T) {
			sc := newScene(t)
			sc.start(sc.arbor)
			mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
			sc.setOrigin(t, sc.claude, good.String())
			if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); err != nil {
				t.Fatalf("with a good mark: %v", err)
			}
			sc.setOrigin(t, sc.claude, mark)
			if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
				t.Fatalf("err = %v, want ErrNotAgent", err)
			}
		})
	}
}

// A pane with a mark naming the target's session, but in some third session
// (neither the target's nor Arbor's), is refused.
func TestCheckTargetMarkedPaneInThirdSessionRefused(t *testing.T) {
	sc := newScene(t)
	mk := marker{Owner: 4242, Holder: "%99", SessionID: "$1", Session: "agent1", WindowID: "@2", Layout: "x", WindowName: "agent1"}
	sc.srv.model.Sessions = append(sc.srv.model.Sessions, "third")
	p := &sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)]
	p.Opts = map[string]string{originOption: mk.String()}
	sc.srv.model.win(p.Win).Session = "third"
	sc.start(sc.arbor)
	if err := sc.d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
		t.Fatalf("err = %v, want ErrNotAgent", err)
	}
	// Nor does the mark help when Arbor is not in tmux at all.
	sc.srv.reload()
	sc.srv.model.win(sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Win).Session = "desk"
	sc.srv.save()
	d := sc.srv.deskFor("", sc.procs)
	if err := d.checkTarget(context.Background(), sc.claudeTarget(), programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrNotAgent) {
		t.Fatalf("outside tmux: err = %v, want ErrNotAgent", err)
	}
}

// The way the owner hit it: :close types /close through SlashCommand into an
// agent shown beside Arbor. It is typed, and Enter is pressed.
func TestSlashCommandTypesIntoAShownAgent(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	sc.srv.model.Panes[sc.srv.model.paneIdx(sc.claude)].Screens = []string{claudeIdle, typedIdle("/close")}
	sc.srv.save()
	sc.d.EnterDelay = 0
	if err := sc.d.SlashCommand(context.Background(), sc.claudeTarget(), "/close"); err != nil {
		t.Fatalf("SlashCommand on the shown agent: %v", err)
	}
	var keys []string
	for _, c := range sc.srv.calls() {
		if strings.HasPrefix(c, "send-keys -t "+sc.claude+" ") {
			keys = append(keys, c)
		}
	}
	want := []string{"send-keys -t " + sc.claude + " -l -- /close", "send-keys -t " + sc.claude + " Enter"}
	if strings.Join(keys, "\n") != strings.Join(want, "\n") {
		t.Fatalf("typed %q, want %q", keys, want)
	}
}
