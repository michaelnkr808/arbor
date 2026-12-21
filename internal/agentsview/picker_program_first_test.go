package agentsview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func standIns(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return dir
}

func everyProgramRig(t *testing.T) (*startRig, func() []string) {
	t.Helper()
	dir := standIns(t, "codex", "opencode", "grok", "agy", "muse")
	r := newStartRig(t)
	d, _ := fakeTmuxDesk(t, "")
	d.CodexBin, d.OpenCodeBin = filepath.Join(dir, "codex"), filepath.Join(dir, "opencode")
	d.OpenCodeConfigDir = t.TempDir()
	r.s.agents.startFn = nil
	r.s.EnableDesk(d)
	c := claudecode.New()
	c.Bin = d.ClaudeBin
	r.s.claude = c
	r.h.stages = nil
	made := func() []string {
		data, err := os.ReadFile(os.Getenv("FAKE_TMUX_LOG"))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if args := strings.Split(line, "\x1f"); args[0] == "new-session" {
				return args
			}
		}
		return nil
	}
	return r, made
}

func openPicker(t *testing.T, r *startRig) *agentPicker {
	t.Helper()
	r.s.openPickerFor(startTarget{})
	p := r.s.agents.Picker
	if p == nil {
		t.Fatalf("the picker did not open: %q", r.h.notice)
	}
	press(r.s, "j", "enter")
	return p
}

func typeKeys(s *State, text string) {
	s.HandlePickerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
}

func pickModel(t *testing.T, s *State, model string) {
	t.Helper()
	p := s.agents.Picker
	p.Cursor = lineIndex(t, s, "Model: ")
	press(s, "enter")
	if p.Menu == nil {
		t.Fatalf("no Model pop-up: %q", p.Note)
	}
	at := slices.IndexFunc(p.Menu.items, func(it menuItem) bool { return !it.other && !it.dim && it.value == model })
	if at < 0 {
		p.Menu.cursor = len(p.Menu.items) - 1
		press(s, "enter")
		typeKeys(s, model)
	} else {
		p.Menu.cursor = at
	}
	press(s, "enter")
	if p.Menu != nil {
		t.Fatalf("the Model pop-up stayed open: %q", p.Menu.note)
	}
}

func pickEffort(t *testing.T, s *State, effort string) {
	t.Helper()
	p := s.agents.Picker
	p.Cursor = lineIndex(t, s, "Effort: ")
	press(s, "enter")
	if p.Menu == nil {
		t.Fatalf("no Effort pop-up: %q", p.Note)
	}
	at := slices.IndexFunc(p.Menu.items, func(it menuItem) bool { return it.value == effort })
	if at < 0 {
		t.Fatalf("no effort %q in %+v", effort, p.Menu.items)
	}
	p.Menu.cursor = at
	press(s, "enter")
}

func startFromPicker(t *testing.T, r *startRig, name string) {
	t.Helper()
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if len(r.h.stages) == 0 || r.h.stages[len(r.h.stages)-1] != StageAgentName {
		t.Fatalf("no name question: %v %q", r.h.stages, r.h.notice)
	}
	cmd := r.s.AcceptAgentNameInFolder(name)
	if cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	_, _ = r.s.Update(cmd())
}

func hasRun(args []string, run ...string) bool {
	for i := range args {
		if i+len(run) <= len(args) && slices.Equal(args[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

func TestEveryProgramStartsFromThePickerWithItsPickedModelAndEffort(t *testing.T) {
	for _, tc := range []struct {
		program, model, effort string
		want                   [][]string
	}{
		{"Claude Code", "opus", "high", [][]string{{"--model", "opus"}, {"--effort", "high"}}},
		{"Codex", "gpt-5.5-codex", "xhigh", [][]string{{"-m", "gpt-5.5-codex"}, {"-c", "model_reasoning_effort=xhigh"}}},
		{"OpenCode", "opencode/big-pickle", "", [][]string{{"--standalone"}}},
		{"Grok Build", "grok-code-fast-1", "", [][]string{{"--model", "grok-code-fast-1"}}},
		{"Antigravity", "gemini-3-pro", "", [][]string{{"--model", "gemini-3-pro"}}},
		{"Muse Code", "muse-large", "minimal", [][]string{{"--model", "muse-large"}, {"--reasoning-effort", "minimal"}}},
	} {
		t.Run(tc.program, func(t *testing.T) {
			r, made := everyProgramRig(t)
			openPicker(t, r)
			toProgram(t, r.s, tc.program)
			landModels(t, r.s)
			pickModel(t, r.s, tc.model)
			if tc.effort != "" {
				pickEffort(t, r.s, tc.effort)
			} else if got := r.s.agents.Picker.Choices[lineIndex(t, r.s, "Effort: ")].Label(); got != "Effort: doesn't apply" && got != "Effort: no levels listed" {
				t.Errorf("effort line %q", got)
			}
			label := r.s.agents.Picker.Choices[0].Label()
			if !strings.HasPrefix(label, tc.program+" · ") || !strings.Contains(label, tc.model) || !strings.Contains(label, tc.effort) {
				t.Errorf("start row %q", label)
			}
			startFromPicker(t, r, "pf")
			args := made()
			k := programs.All()[slices.IndexFunc(programs.All(), func(k programs.Kind) bool { return k.Name == tc.program })]
			at := slices.IndexFunc(args, func(a string) bool {
				return filepath.Base(a) == k.Program || k.IsClaudeCode() && strings.HasSuffix(a, "fake-claude.sh")
			})
			if at < 0 {
				t.Fatalf("no %s in the start: %q (notice %q)", k.Program, args, r.h.notice)
			}
			for _, w := range tc.want {
				if !hasRun(args[at+1:], w...) {
					t.Errorf("the start lacks %q: %q", w, args[at+1:])
				}
			}
			if tc.effort == "" && (hasRun(args, "--effort") || hasRun(args, "--reasoning-effort")) {
				t.Errorf("an effort went to %s: %q", tc.program, args)
			}
			if k.IsOpenCode() {
				i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "OPENCODE_CONFIG=") })
				if i < 0 {
					t.Fatalf("no model settings for OpenCode: %q", args)
				}
				data, err := os.ReadFile(strings.TrimPrefix(args[i], "OPENCODE_CONFIG="))
				if err != nil || !strings.Contains(string(data), tc.model) {
					t.Errorf("OpenCode's settings %q %v", data, err)
				}
			}
		})
	}
}

func TestTheModelAndEffortLinesAreThePickedPrograms(t *testing.T) {
	r, _ := everyProgramRig(t)
	s := r.s
	p := openPicker(t, r)
	values := func(kind ChoiceKind) []string {
		r.s.openMenu(p, kind)
		defer func() { p.Menu = nil }()
		var out []string
		for _, it := range p.Menu.items {
			out = append(out, it.name)
		}
		return out
	}
	if got := values(choiceModel); !slices.Contains(got, "sonnet") || !slices.Contains(got, "opus") {
		t.Errorf("Claude Code's models %q", got)
	}
	pickModel(t, s, "opus")
	toProgram(t, s, "Codex")
	if got := values(choiceModel); !slices.Equal(got, []string{"default", "loading Codex's models…", otherModelLabel}) {
		t.Errorf("Codex's models %q", got)
	}
	if got := values(choiceEffort); !slices.Equal(got, []string{"default", "levels are loading…"}) {
		t.Errorf("Codex's efforts %q", got)
	}
	view := s.pickerView()
	model, effort := view.Choices[lineIndex(t, s, "Model: ")], view.Choices[lineIndex(t, s, "Effort: ")]
	if model.Name != "Model: default" || model.Detail != "loading Codex's models…" || effort.Name != "Effort: default" || effort.Detail != "Codex's own" {
		t.Errorf("Codex's lines %+v %+v", model, effort)
	}
	pickModel(t, s, "gpt-x")
	toProgram(t, s, "Grok Build")
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Model: ")].Label(); got != "Model: default" {
		t.Errorf("Grok Build's model line %q", got)
	}
	p.Cursor = lineIndex(t, s, "Effort: ")
	press(s, "enter")
	if p.Menu != nil || !strings.Contains(p.Note, "Grok Build") || strings.Contains(p.Note, "Claude") {
		t.Errorf("Grok Build's effort note %q", p.Note)
	}
	toProgram(t, s, "Claude Code")
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Model: ")].Label(); got != "Model: opus" {
		t.Errorf("Claude Code's model came back as %q", got)
	}
	toProgram(t, s, "Codex")
	if got := s.agents.Picker.Choices[lineIndex(t, s, "Model: ")].Label(); got != "Model: gpt-x" {
		t.Errorf("Codex's model came back as %q", got)
	}
	for _, c := range s.pickerView().Choices {
		if strings.Contains(c.Name+c.Detail, "Claude only") {
			t.Errorf("%q says %q", c.Name, c.Detail)
		}
	}
}

func TestWithOnlyCodexThePickerOpensOnCodexAndNeverSaysClaude(t *testing.T) {
	dir := standIns(t, "codex")
	r := newStartRig(t)
	c := claudecode.New()
	c.Bin = filepath.Join(t.TempDir(), "no-claude")
	r.s.claude = c
	r.s.desk.ClaudeBin = c.Bin
	r.s.desk.CodexBin = filepath.Join(dir, "codex")
	r.h.stages = nil
	r.s.openPickerFor(startTarget{})
	p := r.s.agents.Picker
	if p == nil {
		t.Fatalf("the picker did not open: %q", r.h.notice)
	}
	if got := p.Choices[0].Label(); !strings.HasPrefix(got, "Codex · ") {
		t.Errorf("the start row %q", got)
	}
	say := func(when string) {
		v := r.s.pickerView()
		text := []string{v.Note, v.Warning, r.h.notice}
		for _, c := range v.Choices {
			text = append(text, c.Name, c.Detail, c.Warn)
		}
		if strings.Contains(strings.Join(text, "\n"), "Claude") {
			t.Errorf("%s: the picker says Claude: %q", when, text)
		}
	}
	say("open")
	press(r.s, "j", "enter")
	say("full list")
	if got := r.s.identityItems(p)[0].label; got != "none (plain Codex)" {
		t.Errorf("identity none %q", got)
	}
	o := r.startNamed(t, "cx")
	if o.Program != "codex" || o.Model != "" || o.Effort != "" || o.PromptFile != "" {
		t.Errorf("options %+v", o)
	}
}

func TestTheRememberedProgramAndModelsSurviveARestart(t *testing.T) {
	standIns(t, "codex")
	rig := func() *startRig {
		r := pinPickerRig(t)
		r.s.agents.Picker = nil
		r.s.desk.CodexBin = "codex"
		return r
	}
	r := rig()
	openPicker(t, r)
	pickModel(t, r.s, "opus")
	r.startNamed(t, "c1")
	r.s.agents.StartingAgent = false
	openPicker(t, r)
	toProgram(t, r.s, "Codex")
	landModels(t, r.s)
	pickModel(t, r.s, "gpt-x")
	pickEffort(t, r.s, "low")
	r.opts = nil
	if o := r.startNamed(t, "x1"); o.Program != "codex" || o.Model != "gpt-x" || o.Effort != "low" {
		t.Fatalf("the Codex start %+v", o)
	}
	data, err := os.ReadFile(filepath.Join(r.h.ws.Home(), "picker.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal(data, &saved); err != nil || saved["program"] != "codex" {
		t.Errorf("saved %s %v", data, err)
	}

	again := rig()
	again.h.ws = r.h.ws
	again.s.openPickerFor(startTarget{})
	p := again.s.agents.Picker
	if got := p.Choices[0].Label(); !strings.HasPrefix(got, "Codex · gpt-x · low") {
		t.Errorf("after a restart the start row is %q", got)
	}
	press(again.s, "j", "enter")
	toProgram(t, again.s, "Claude Code")
	if got := p.Choices[lineIndex(t, again.s, "Model: ")].Label(); got != "Model: opus" {
		t.Errorf("Claude Code's model after a restart %q", got)
	}
}

func TestARememberedValueAnAgentWroteIsCheckedFirst(t *testing.T) {
	standIns(t, "codex")
	r := pinPickerRig(t)
	r.s.agents.Picker = nil
	r.s.desk.CodexBin = "codex"
	bad := []byte(`{"program":"codex","models":{"codex":"--yolo","claudecode":"opus"},"efforts":{"codex":"turbo"}}`)
	if err := os.WriteFile(filepath.Join(r.h.ws.Home(), "picker.json"), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	r.s.openPickerFor(startTarget{})
	if got := r.s.agents.Picker.Choices[0].Label(); got != "Codex · default · project folder" {
		t.Errorf("start row %q", got)
	}
	r.s.agents.Picker = nil
	r.s.desk.CodexBin = filepath.Join(t.TempDir(), "gone")
	r.s.openPickerFor(startTarget{})
	if got := r.s.agents.Picker.Choices[0].Label(); !strings.HasPrefix(got, "Claude Code · opus") {
		t.Errorf("with Codex gone the start row is %q", got)
	}
}

func TestTheNewestOfAPickAndTheSettingIsWhereTheClaudeModelStarts(t *testing.T) {
	setting := func(r *startRig, model string) { r.h.agentModel = &model }
	reopen := func(r *startRig) string {
		r.s.agents.Picker = nil
		r.s.openPickerFor(startTarget{})
		return r.s.agents.Picker.Choices[0].Label()
	}

	r := pinPickerRig(t)
	pickModel(t, r.s, "opus")
	r.startNamed(t, "c1")
	if got := reopen(r); !strings.HasPrefix(got, "Claude Code · opus") {
		t.Errorf("the pick after the setting: %q", got)
	}
	setting(r, "haiku")
	if err := r.h.ws.ForgetPickerChoice(programs.IDClaudeCode, true, false); err != nil {
		t.Fatal(err)
	}
	if got := reopen(r); !strings.HasPrefix(got, "Claude Code · haiku") {
		t.Errorf("the setting after the pick: %q", got)
	}
	press(r.s, "j", "enter")
	pickModel(t, r.s, "fable")
	r.opts = nil
	r.startNamed(t, "c2")
	if got := reopen(r); !strings.HasPrefix(got, "Claude Code · fable") {
		t.Errorf("a pick after that setting: %q", got)
	}
}

func TestEachProgramsEffortLineSaysWhatIsTrueForIt(t *testing.T) {
	for program, want := range map[string]string{
		"Claude Code": "Effort: default", "Codex": "Effort: default", "Antigravity": "Effort: no levels listed", "Muse Code": "Effort: default",
		"OpenCode": "Effort: doesn't apply", "Grok Build": "Effort: no levels listed",
	} {
		r, _ := everyProgramRig(t)
		openPicker(t, r)
		toProgram(t, r.s, program)
		at := lineIndex(t, r.s, "Effort: ")
		if got := r.s.agents.Picker.Choices[at].Label(); got != want {
			t.Errorf("%s: %q, want %q", program, got, want)
		}
		if program == "Grok Build" {
			r.s.agents.Picker.Cursor = at
			press(r.s, "enter")
			if note := r.s.pickerView().Note; note != "Grok Build has an effort flag, but its docs list no levels, so it starts on its own effort" {
				t.Errorf("Grok Build's effort note: %q", note)
			}
		}
	}
}

func TestAModelNameOverTheLimitIsRefusedInThePicker(t *testing.T) {
	long := strings.Repeat("m", 300)
	for _, program := range []string{"Claude Code", "Codex", "Grok Build", "Antigravity", "Muse Code"} {
		r, _ := everyProgramRig(t)
		openPicker(t, r)
		toProgram(t, r.s, program)
		p := r.s.agents.Picker
		p.Cursor = lineIndex(t, r.s, "Model: ")
		press(r.s, "enter")
		if p.Menu == nil {
			t.Fatalf("%s: no Model pop-up", program)
		}
		p.Menu.cursor = len(p.Menu.items) - 1
		press(r.s, "enter")
		typeKeys(r.s, long)
		press(r.s, "enter")
		if p.Menu == nil || !strings.Contains(p.Menu.note, "at most 120 characters") || strings.Contains(p.Choices[0].Label(), long) {
			t.Errorf("%s: a 300-character model was taken: %q", program, p.Choices[0].Label())
		}
	}
}
