package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestTheAutopilotPermissionWarningComesFromTheProgramsTable(t *testing.T) {
	oc := programs.ByID(programs.IDOpenCode)
	if got := autopilotProgramWarning(nil, autopilot.Target{Runtime: oc.Runtime}); oc.Warning == "" || !strings.HasPrefix(got, oc.Warning) {
		t.Errorf("OpenCode: %q", got)
	}
	cx := programs.ByID(programs.IDCodex)
	if got := autopilotProgramWarning(nil, autopilot.Target{Runtime: cx.Runtime}); !strings.Contains(got, "Codex asks before some of its edits and commands") {
		t.Errorf("Codex: %q", got)
	}
}

func TestAnAutopilotTargetOfAnotherProgramKnowsItsProgramAndPane(t *testing.T) {
	r := agentsview.RestartRow{Name: "cx", Runtime: tree.RuntimeCodex, TmuxName: "cx", Pane: "%4", PID: 4242, ListID: "cx", State: "idle", Cwd: "/w", ProjectID: "p1"}
	tg, why := autopilotTargetOf(r, "")
	if why != "" {
		t.Fatal(why)
	}
	k := programs.ByRuntime(r.Runtime)
	if !tg.Kind().IsCodex() || tg.PanePID != 4242 {
		t.Errorf("target %+v", tg)
	}
	if !k.Allows(programs.Drive) {
		if _, why := autopilotUsable(r, ""); !strings.Contains(why, "can't be handed to autopilot") {
			t.Errorf("a program the table does not let Arbor drive: %q", why)
		}
	}
}

func TestTheBriefFitsOneMessageForEveryProgram(t *testing.T) {
	st := autopilot.State{Target: autopilot.Target{Name: "lead"}, Project: strings.Repeat("p", 60), Goal: strings.Repeat("g", autopilot.MaxGoal), Log: "/" + strings.Repeat("l", 120)}
	if n := len([]rune(autopilot.Brief(st))); n > 2000 {
		t.Errorf("the longest usual brief is %d characters", n)
	}
}

func TestABriefOpenCodeCantTakeIsRefusedOnTheConfirm(t *testing.T) {
	oc := autopilot.Target{Runtime: programs.ByID(programs.IDOpenCode).Runtime}
	if why := autopilotBriefRefusal(oc, "exit"); !strings.Contains(why, "OpenCode can't take this brief") || !strings.Contains(why, "would quit OpenCode") {
		t.Errorf("OpenCode: %q", why)
	}
	if why := autopilotBriefRefusal(autopilot.Target{}, "exit"); why != "" {
		t.Errorf("Claude: %q", why)
	}
	if why := autopilotBriefRefusal(oc, strings.Repeat("a", 2001)); !strings.Contains(why, "2001 characters") {
		t.Errorf("long: %q", why)
	}
}

func TestALongCodexMessageGoesInAsAFileInArborsHome(t *testing.T) {
	home := t.TempDir()
	s := &autopilotSender{home: home}
	short := strings.Repeat("s", closeCodexWrapUpMax)
	if got, err := s.codexText(short); err != nil || got != short {
		t.Fatalf("short: %q %v", got, err)
	}
	brief := autopilot.Brief(autopilot.State{Target: autopilot.Target{Name: "cx"}, Project: "p", Log: "/w/log.md"})
	if utf8.RuneCountInString(brief) <= closeCodexWrapUpMax {
		t.Fatalf("the brief is only %d characters", utf8.RuneCountInString(brief))
	}
	got, err := s.codexText(brief)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, autopilotTextsDir, autopilot.Fingerprint(brief)+".md")
	if got != autopilotFileNote(path) || utf8.RuneCountInString(got) > closeCodexWrapUpMax {
		t.Errorf("typed %q", got)
	}
	if data, err := os.ReadFile(path); err != nil || strings.TrimSuffix(string(data), "\n") != brief {
		t.Errorf("file %v", err)
	}
	if _, err := (&autopilotSender{}).codexText(brief); err == nil {
		t.Errorf("no home: written somewhere")
	}
}
