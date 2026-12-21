package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const ocLongModel = "openrouter/some-provider/a-very-long-model-name-for-testing-1234"

func ocSquash(s string) string {
	s = ansi.Strip(s)
	for _, c := range []string{"│", "╭", "╮", "╰", "╯", "─"} {
		s = strings.ReplaceAll(s, c, "")
	}
	return strings.Join(strings.Fields(s), "")
}

func ocDesk(t *testing.T, w, h int) *deskEnv {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$1\" = models ] || exit 3\nprintf '%s\\nopencode/big-pickle\\n' " + ocLongModel + "\n"
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	e := newDeskEnv(t)
	e.desk.OpenCodeConfigDir = t.TempDir()
	e.m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return e
}

func ocPickerOnOpenCode(t *testing.T, e *deskEnv, long bool) {
	t.Helper()
	pressC(e.m)
	for i := 0; i < 3; i++ {
		pickerLine(t, e.m, "Program")
		if pickerLabels(e.m)[e.m.agents.Inner().Picker.Cursor] == "Program: OpenCode" {
			break
		}
		feed(e.m, pressCmd(e.m, "enter"))
	}
	if got := pickerLabels(e.m)[e.m.agents.Inner().Picker.Cursor]; got != "Program: OpenCode" {
		t.Fatalf("the Program line shows %q", got)
	}
	if long {
		pickerLine(t, e.m, "Model")
		press(e.m, "enter")
		for _, n := range menuNames(t, e.m) {
			if strings.HasPrefix(n, "openrouter/some-provider") {
				pickerMenuTo(t, e.m, n)
			}
		}
		press(e.m, "enter")
		if p := e.m.agents.Inner().Picker; p == nil || p.OCModel != ocLongModel {
			t.Fatalf("the long model was not picked: %q", e.m.notice)
		}
	}
	e.m.agents.Inner().Picker.Cursor = 0
	e.m.View()
}

var ocSizes = [][2]int{{80, 24}, {60, 14}, {40, 10}}

func TestTheOpenCodeWarningIsOnScreenAtEveryStepAndSize(t *testing.T) {
	warning := ocSquash(programs.ByID(programs.IDOpenCode).Warning)
	for _, size := range ocSizes {
		e := ocDesk(t, size[0], size[1])
		ocPickerOnOpenCode(t, e, true)
		if !strings.Contains(ocSquash(e.m.View()), warning) {
			t.Errorf("%v picker: no whole warning:\n%s", size, ansi.Strip(e.m.View()))
		}
		pressCmd(e.m, "enter")
		if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
			t.Fatalf("%v: no name question: %q", size, e.m.notice)
		}
		view := e.m.View()
		if !strings.Contains(ocSquash(view), warning) {
			t.Errorf("%v name question: no whole warning:\n%s", size, ansi.Strip(view))
		}
		e.m.agents.Inner().Prompt.Input.SetValue("oc")
		cmd := pressCmd(e.m, "ctrl+f")
		if cmd == nil || e.m.notice == nameWarningCut {
			t.Errorf("%v: the start did not run: %q", size, e.m.notice)
		}
	}
}

func TestTheNameQuestionRefusesWhenTheWarningDoesNotFit(t *testing.T) {
	e := ocDesk(t, 80, 24)
	ocPickerOnOpenCode(t, e, true)
	pressCmd(e.m, "enter")
	e.m.Update(tea.WindowSizeMsg{Width: 24, Height: 6})
	e.m.View()
	e.m.agents.Inner().Prompt.Input.SetValue("oc")
	for _, key := range []string{"enter", "ctrl+f"} {
		if cmd := pressCmd(e.m, key); cmd != nil || e.m.notice != nameWarningCut {
			t.Errorf("%s: cmd %v notice %q", key, cmd != nil, e.m.notice)
		}
	}
	if len(e.tmuxCallsNamed(t, "new-session")) != 0 {
		t.Error("a session was started")
	}
}

func ocStartFails(t *testing.T, e *deskEnv) {
	t.Helper()
	ocPickerOnOpenCode(t, e, true)
	pressCmd(e.m, "enter")
	e.m.agents.Inner().Prompt.Input.SetValue("oc")
	feed(e.m, pressCmd(e.m, "ctrl+f"))
}

func TestTheReturningPickerShowsReasonAndWarningAndHoldsTheNextKey(t *testing.T) {
	warning := ocSquash(programs.ByID(programs.IDOpenCode).Warning)
	for _, size := range ocSizes {
		e := ocDesk(t, size[0], size[1])
		t.Setenv("FAKE_TMUX_FAIL", "a refusal from tmux")
		ocStartFails(t, e)
		if !e.m.agentPickerOpen() {
			t.Fatalf("%v: the picker did not come back: %q", size, e.m.notice)
		}
		now := time.Unix(1_700_000_000, 0)
		e.m.one.now = func() time.Time { return now }
		view := e.m.View()
		if s := ocSquash(view); !strings.Contains(s, warning) || !strings.Contains(s, "arefusal") {
			t.Errorf("%v: reason and warning not both shown:\n%s", size, ansi.Strip(view))
		}
		press(e.m, "enter")
		if e.m.agents.Inner().Prompt.Stage == agentsview.StageAgentName || !e.m.agentPickerOpen() {
			t.Fatalf("%v: an Enter right after the picker came back acted", size)
		}
		if e.m.notice != oneHoldNotice {
			t.Errorf("%v: held with %q", size, e.m.notice)
		}
		now = now.Add(time.Second)
		e.m.View()
		pressCmd(e.m, "enter")
		if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
			t.Errorf("%v: a later Enter did not act: %q", size, e.m.notice)
		}
	}
}

func TestAStartTmuxMayHaveDoneNeverBringsThePickerBack(t *testing.T) {
	e := ocDesk(t, 80, 24)
	t.Setenv("FAKE_TMUX_SLOW_NEW", "5")
	e.desk.StartTimeout = 300 * time.Millisecond
	ocStartFails(t, e)
	if e.m.agentPickerOpen() || !strings.Contains(e.m.notice, "may have started") || !strings.Contains(e.m.notice, "Look for it in the list") {
		t.Errorf("picker %v notice %q", e.m.agentPickerOpen(), e.m.notice)
	}
}

func pasteRun(m *Model, keys ...tea.KeyMsg) {
	m.View()
	for _, k := range keys {
		m.Update(k)
	}
	if m.burstGroup.on {
		m.Update(burstFlushMsg{seq: m.burstGroup.seq})
	}
	m.View()
}

func TestAPastedRunOfKeysNeverReachesAnOpenCodeStart(t *testing.T) {
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	e := ocDesk(t, 80, 24)
	ocPickerOnOpenCode(t, e, false)
	pasteRun(e.m, burst("jk"), enter)
	if e.m.agents.Inner().Prompt.Stage == agentsview.StageAgentName || !strings.Contains(e.m.notice, "one at a time") {
		t.Errorf("on OpenCode: stage %v notice %q", e.m.agents.Inner().Prompt.Stage, e.m.notice)
	}

	e = ocDesk(t, 80, 24)
	pressC(e.m)
	pickerLine(t, e.m, "Program")
	at := e.m.agents.Inner().Picker.Cursor
	feed(e.m, pressCmd(e.m, "enter"))
	e.m.agents.Inner().Picker.Cursor = at
	pasteRun(e.m, burst("jk"), enter, burst("kk"), enter)
	if e.m.agents.Inner().Prompt.Stage == agentsview.StageAgentName || len(e.tmuxCallsNamed(t, "new-session")) != 0 {
		t.Errorf("from Codex: stage %v notice %q", e.m.agents.Inner().Prompt.Stage, e.m.notice)
	}
	if got := pickerLabels(e.m); !strings.Contains(strings.Join(got, "|"), "Program: OpenCode") {
		t.Errorf("the burst did not reach OpenCode first: %v", got)
	}
}
