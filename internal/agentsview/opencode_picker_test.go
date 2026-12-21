package agentsview

import (
	"context"
	"errors"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func openCodeOnPath(t *testing.T, installed bool) string {
	t.Helper()
	script := ""
	if installed {
		script = "#!/bin/sh\nexit 3\n"
	}
	return openCodeStandIn(t, script)
}

func openCodeStandIn(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	if script != "" {
		if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return dir
}

func ocPickerRig(t *testing.T, installed bool) *startRig {
	t.Helper()
	r, _ := ocPickerRigIn(t, installed)
	return r
}

func ocPickerRigIn(t *testing.T, installed bool) (*startRig, string) {
	t.Helper()
	dir := openCodeOnPath(t, installed)
	r := pinPickerRig(t)
	r.s.desk.OpenCodeBin = "opencode"
	return r, dir
}

func pickerLabelList(s *State) []string {
	var out []string
	for _, c := range s.agents.Picker.Choices {
		out = append(out, c.Label())
	}
	return out
}

func lineIndex(t *testing.T, s *State, prefix string) int {
	t.Helper()
	for i, l := range pickerLabelList(s) {
		if strings.HasPrefix(l, prefix) {
			return i
		}
	}
	t.Fatalf("no line %q in %v", prefix, pickerLabelList(s))
	return -1
}

func toProgram(t *testing.T, s *State, name string) {
	t.Helper()
	for i := 0; i < len(pickerPrograms); i++ {
		at := lineIndex(t, s, "Program: ")
		if s.agents.Picker.Choices[at].Label() == "Program: "+name {
			return
		}
		s.agents.Picker.Cursor = at
		press(s, "enter")
	}
	t.Fatalf("the Program line never showed %q", name)
}

func programDetail(t *testing.T, s *State) string {
	t.Helper()
	return s.pickerView().Choices[lineIndex(t, s, "Program: ")].Detail
}

func TestTheProgramLineCyclesClaudeCodexOpenCodeAndBack(t *testing.T) {
	r := ocPickerRig(t, true)
	s := r.s
	at := lineIndex(t, s, "Program: ")
	if at != lineIndex(t, s, "Model: ")-1 || at != lineIndex(t, s, "Identity: ")+1 {
		t.Errorf("the Program line is not between Identity and Model: %v", pickerLabelList(s))
	}
	var seen []string
	for i := 0; i < 4; i++ {
		seen = append(seen, s.agents.Picker.Choices[at].Label())
		s.agents.Picker.Cursor = at
		press(s, "enter")
	}
	if strings.Join(seen, "|") != "Program: Claude Code|Program: Codex|Program: OpenCode|Program: Claude Code" {
		t.Errorf("cycle %v", seen)
	}
	toProgram(t, s, "OpenCode")
	if d := programDetail(t, s); d != keysDetail {
		t.Errorf("installed OpenCode detail %q", d)
	}
	if got := s.agents.Picker.Choices[0].Label(); got != "OpenCode · does not ask · default · project folder" {
		t.Errorf("summary %q", got)
	}
}

func TestOpenCodeNotInstalledShowsSoAndEnterRefusesWithoutRunningAnything(t *testing.T) {
	r := ocPickerRig(t, false)
	s := r.s
	toProgram(t, s, "OpenCode")
	if d := programDetail(t, s); d != "not installed" {
		t.Errorf("detail %q", d)
	}
	s.agents.Picker.Cursor = 0
	press(s, "enter")
	if s.agents.Picker == nil || len(r.h.stages) != 0 || len(r.opts) != 0 {
		t.Fatalf("Enter went on: picker %v stages %v opts %v", s.agents.Picker != nil, r.h.stages, r.opts)
	}
	want := "OpenCode is not installed (not found on your PATH), so an OpenCode agent can't start"
	if r.h.notice != want || !strings.Contains(s.pickerView().Note, want) {
		t.Errorf("notice %q note %q", r.h.notice, s.pickerView().Note)
	}
	if got := s.agents.Picker.Choices[0].Label(); !strings.HasPrefix(got, "OpenCode · can't start") {
		t.Errorf("summary %q", got)
	}
}

func TestEnterOnOpenCodeBuildsOnlyTheSliceTwoStart(t *testing.T) {
	for _, tc := range []struct{ model, want string }{
		{"", "{Program:opencode Name:oc Asked:oc Dir:<dir> Args:[] ExtraFlags:[] PromptFile: Effort: Sandbox: SkipPermissions:false Permission: Model: ExtraEnv:map[] ProjectID:<project> Fork:<nil> NameAsSession:false Resume: SessionID: Again: NoLeftover:false Taken:<nil> SeriesOf: unset:[] openCodeConfig: mcp:<nil>}"},
		{"opencode/big-pickle", "{Program:opencode Name:oc Asked:oc Dir:<dir> Args:[] ExtraFlags:[] PromptFile: Effort: Sandbox: SkipPermissions:false Permission: Model:opencode/big-pickle ExtraEnv:map[] ProjectID:<project> Fork:<nil> NameAsSession:false Resume: SessionID: Again: NoLeftover:false Taken:<nil> SeriesOf: unset:[] openCodeConfig: mcp:<nil>}"},
	} {
		r := ocPickerRig(t, true)
		s := r.s
		press(s, "tab")
		toProgram(t, s, "OpenCode")
		if tc.model != "" {
			s.agents.Picker.Cursor = lineIndex(t, s, "Model: ")
			press(s, "enter")
			mn := s.agents.Picker.Menu
			mn.cursor = len(mn.items) - 1
			press(s, "enter", tc.model, "enter")
			if s.agents.Picker.Menu != nil {
				t.Fatalf("typed model refused: %q", s.agents.Picker.Menu.note)
			}
		}
		o := r.startNamed(t, "oc")
		if !tmuxdesk.OpenCodeSessionID(o.SessionID) {
			t.Errorf("model %q: no session id of Arbor's: %q", tc.model, o.SessionID)
		}
		o.SessionID = ""
		if got := pinWords(o, r.h.project.Path); got != tc.want {
			t.Errorf("model %q:\n got %s\nwant %s", tc.model, got, tc.want)
		}
		if r.s.agents.Started["oc"].Program != tmuxdesk.ProgramOpenCode {
			t.Errorf("started %+v", r.s.agents.Started["oc"])
		}
	}
}

func TestAnIdentityAndOpenCodeRefuseInEitherOrder(t *testing.T) {
	want := "Cx starts Codex, not OpenCode: set Program back to Codex to start it"
	for _, identityFirst := range []bool{true, false} {
		r := ocPickerRig(t, true)
		s := r.s
		p := s.agents.Picker
		pick := func() {
			s.agents.Picker.Cursor = lineIndex(t, s, "Identity: ")
			press(s, "enter", "j", "enter")
			if p.Identity == nil {
				t.Fatalf("no identity chosen: %q", r.h.notice)
			}
		}
		if identityFirst {
			pick()
			toProgram(t, s, "OpenCode")
		} else {
			toProgram(t, s, "OpenCode")
			pick()
		}
		if got := p.Choices[0].Label(); !strings.HasPrefix(got, "OpenCode") || !strings.HasPrefix(got, "OpenCode · can't start") {
			t.Errorf("summary %q", got)
		}
		if note := s.pickerView().Note; !strings.Contains(note, want) {
			t.Errorf("note %q", note)
		}
		p.Cursor = 0
		press(s, "enter")
		if s.agents.Picker == nil || r.h.notice != want || len(r.h.stages) != 0 || len(r.opts) != 0 {
			t.Errorf("identity first %v: picker %v notice %q stages %v", identityFirst, s.agents.Picker != nil, r.h.notice, r.h.stages)
		}
	}
}

func TestATypedOpenCodeNameTheTableRefusesIsRefused(t *testing.T) {
	r := ocPickerRig(t, true)
	s := r.s
	toProgram(t, s, "OpenCode")
	for name, want := range map[string]string{
		"openrouter/anthropic/claude-x": programs.RefusedMakerReason,
		"opencode/big-pickle#high":      "a #variant can't be set for an OpenCode agent yet: give the model alone",
		"sonnet":                        programs.ByID(programs.IDOpenCode).CheckModel("sonnet"),
	} {
		s.agents.Picker.Menu = nil
		s.agents.Picker.Cursor = lineIndex(t, s, "Model: ")
		press(s, "enter")
		mn := s.agents.Picker.Menu
		mn.cursor = len(mn.items) - 1
		press(s, "enter", name, "enter")
		if s.agents.Picker.Menu == nil || s.agents.Picker.Menu.note != want || s.agents.Picker.OCModel != "" {
			t.Errorf("%s: menu %v note %v model %q", name, s.agents.Picker.Menu != nil, s.agents.Picker.Menu, s.agents.Picker.OCModel)
		}
	}
}

func TestOpenCodeEffortAndPermissionsAreFixedAndTheWarningIsShown(t *testing.T) {
	r := ocPickerRig(t, true)
	s := r.s
	toProgram(t, s, "OpenCode")
	warning := programs.ByID(programs.IDOpenCode).Warning
	view := s.pickerView()
	if top := view.Choices[0]; !strings.HasPrefix(top.Name, "OpenCode · does not ask · ") || top.Warn != "does not ask" {
		t.Errorf("summary %+v", top)
	}
	if view.Note != "" || view.Warning != warning || view.Perms {
		t.Errorf("note %q warning %q perms hint %v", view.Note, view.Warning, view.Perms)
	}
	perms := view.Choices[lineIndex(t, s, "Permissions: ")]
	if perms.Name != "Permissions: "+warning || perms.Warn != warning {
		t.Errorf("permissions line %+v", perms)
	}
	if got := view.Choices[lineIndex(t, s, "Effort: ")].Name; got != "Effort: doesn't apply" {
		t.Errorf("effort line %q", got)
	}
	skip := s.pickerSkip()
	s.agents.Picker.Cursor = lineIndex(t, s, "Permissions: ")
	press(s, "enter")
	if s.pickerSkip() != skip || !strings.Contains(s.pickerView().Note, "can't be changed") {
		t.Errorf("Enter on Permissions: skip %v note %q", s.pickerSkip(), s.pickerView().Note)
	}
	s.HandlePickerKey(tea.KeyMsg{Type: tea.KeyTab})
	if s.pickerSkip() != skip {
		t.Errorf("Tab changed the permissions")
	}
	s.agents.Picker.Cursor = lineIndex(t, s, "Effort: ")
	press(s, "enter")
	if s.agents.Picker.Menu != nil || s.pickerView().Note != "Effort doesn't apply to OpenCode" {
		t.Errorf("Enter on Effort: menu %v note %q", s.agents.Picker.Menu != nil, s.pickerView().Note)
	}
	if s.pickerView().Warning != warning {
		t.Errorf("the warning went with the note: %q", s.pickerView().Warning)
	}
	press(s, "j")
	if s.pickerView().Note != "" || s.pickerView().Warning != warning {
		t.Errorf("after a key: note %q warning %q", s.pickerView().Note, s.pickerView().Warning)
	}
	if d := view.Choices[lineIndex(t, s, "Command")].Detail; d != "opencode --standalone" {
		t.Errorf("command %q", d)
	}
}

func (r *startRig) failStarts(text string) {
	r.s.SetBranchOps(r.g, func(_ context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		r.opts = append(r.opts, o)
		return tmuxdesk.Started{}, errors.New(text)
	})
}

func (r *startRig) nameAndStart(t *testing.T, name string) tea.Cmd {
	t.Helper()
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if len(r.h.stages) == 0 || r.h.stages[len(r.h.stages)-1] != StageAgentName {
		t.Fatalf("no name question: %v %q", r.h.stages, r.h.notice)
	}
	return r.s.AcceptAgentNameInFolder(name)
}

func TestOpenCodeGoneBeforeTheNameIsTakenReopensThePicker(t *testing.T) {
	r, dir := ocPickerRigIn(t, true)
	toProgram(t, r.s, "OpenCode")
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if err := os.Remove(filepath.Join(dir, "opencode")); err != nil {
		t.Fatal(err)
	}
	if cmd := r.s.AcceptAgentNameInFolder("oc"); cmd != nil {
		t.Fatal("a start ran")
	}
	want := "OpenCode is not installed (not found on your PATH), so an OpenCode agent can't start"
	if r.s.agents.Picker == nil || r.s.pickerView().Note != want || r.h.notice != want || len(r.opts) != 0 {
		t.Errorf("picker %v note %q notice %q opts %v", r.s.agents.Picker != nil, r.s.agentsPickerNote(), r.h.notice, r.opts)
	}
}

func TestAStartRefusedByTmuxReopensThePickerWithItsReason(t *testing.T) {
	tooOld := "an OpenCode agent with a model needs tmux 3.2 or later, which can hand a session its own variables (new-session -e); update tmux or start it without a model: unknown option -- e"
	r := ocPickerRig(t, true)
	r.failStarts(tooOld)
	toProgram(t, r.s, "OpenCode")
	r.s.agents.Picker.OCModel = "opencode/big-pickle"
	r.s.syncPicker(r.s.agents.Picker)
	cmd := r.nameAndStart(t, "oc")
	if r.s.agents.Picker != nil {
		t.Fatal("the picker is open during the start")
	}
	r.s.Update(cmd())
	p := r.s.agents.Picker
	if p == nil || !strings.Contains(r.s.pickerView().Note, "needs tmux 3.2 or later") || r.s.pickerView().Warning == "" || p.OCModel != "opencode/big-pickle" || p.pickedProgram != tmuxdesk.ProgramOpenCode {
		t.Fatalf("picker %v note %q", p != nil, r.s.agentsPickerNote())
	}
	press(r.s, "j")
	if strings.Contains(r.s.pickerView().Note, "tmux") {
		t.Errorf("the reason stays after a key: %q", r.s.pickerView().Note)
	}
}

func TestAStartRefusedAfterTheUserMovedOnLeavesThePickerClosed(t *testing.T) {
	r := ocPickerRig(t, true)
	r.failStarts("tmux said no")
	toProgram(t, r.s, "OpenCode")
	cmd := r.nameAndStart(t, "oc")
	r.s.NoteUserInput()
	r.s.Update(cmd())
	if r.s.agents.Picker != nil || r.h.notice != "Could not start the agent: tmux said no" {
		t.Errorf("picker %v notice %q", r.s.agents.Picker != nil, r.h.notice)
	}
}

func TestAClaudeStartRefusedByTmuxStillOnlySaysSo(t *testing.T) {
	r := ocPickerRig(t, true)
	r.failStarts("tmux said no")
	cmd := r.nameAndStart(t, "n1")
	r.s.Update(cmd())
	if r.s.agents.Picker != nil || r.h.notice != "Could not start the agent: tmux said no" {
		t.Errorf("picker %v notice %q", r.s.agents.Picker != nil, r.h.notice)
	}
}

func (s *State) agentsPickerNote() string {
	if s.agents.Picker == nil {
		return ""
	}
	return s.pickerView().Note
}
