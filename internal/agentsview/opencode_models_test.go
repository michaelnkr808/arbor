package agentsview

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func hookModels(t *testing.T, fn func(ctx context.Context) (modellist.Result, error)) *int {
	t.Helper()
	calls := 0
	old := listModels
	listModels = func(ctx context.Context, _ programs.Kind) (modellist.Result, error) {
		calls++
		return fn(ctx)
	}
	t.Cleanup(func() { listModels = old })
	return &calls
}

func toOpenCode(t *testing.T, s *State) tea.Cmd {
	t.Helper()
	var cmd tea.Cmd
	for i := 0; i < len(pickerPrograms); i++ {
		at := lineIndex(t, s, "Program: ")
		if s.agents.Picker.Choices[at].Label() == "Program: OpenCode" {
			return cmd
		}
		s.agents.Picker.Cursor = at
		cmd = s.HandlePickerKey(enterPress)
	}
	t.Fatal("the Program line never showed OpenCode")
	return nil
}

func modelLineDetail(t *testing.T, s *State) string {
	t.Helper()
	return s.pickerView().Choices[lineIndex(t, s, "Model: ")].Detail
}

func openModelMenu(t *testing.T, s *State) []string {
	t.Helper()
	s.agents.Picker.Menu = nil
	s.agents.Picker.Cursor = lineIndex(t, s, "Model: ")
	press(s, "enter")
	var names []string
	for _, c := range s.pickerView().Menu.Choices {
		names = append(names, c.Name)
	}
	return names
}

func pickMenu(t *testing.T, s *State, name string) {
	t.Helper()
	i := slices.Index(openModelMenu(t, s), name)
	if i < 0 {
		t.Fatalf("no %q in %v", name, openModelMenu(t, s))
	}
	s.agents.Picker.Menu.cursor = i
	press(s, "enter")
}

func TestTheModelLineInEachFetchState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		res    modellist.Result
		err    error
		detail string
		menu   []string
	}{
		{"list", modellist.Result{Names: []string{"opencode/big-pickle", "openrouter/anthropic/claude-x", "ollama/qwen:7b#high", "openrouter/qwen/qwen3-coder"}}, nil,
			"OpenCode's own; 2 listed", []string{"default", "opencode/big-pickle", "openrouter/qwen/qwen3-coder", "other…"}},
		{"failure", modellist.Result{}, &modellist.ExitError{Code: 2, Stderr: "not logged in"},
			"OpenCode's models could not be listed: the program failed (exit 2): not logged in", []string{"default", "could not list models", "other…"}},
		{"empty", modellist.Result{Refused: 3}, modellist.ErrNoModels,
			"OpenCode listed no models Arbor may use", []string{"default", "no models listed", "other…"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hookModels(t, func(context.Context) (modellist.Result, error) { return tc.res, tc.err })
			r := ocPickerRig(t, true)
			s := r.s
			cmd := toOpenCode(t, s)
			if cmd == nil {
				t.Fatal("no fetch started")
			}
			if d := modelLineDetail(t, s); d != "loading OpenCode's models…" {
				t.Errorf("loading detail %q", d)
			}
			if got := openModelMenu(t, s); strings.Join(got, "|") != "default|loading OpenCode's models…|other…" {
				t.Errorf("loading menu %v", got)
			}
			s.agents.Picker.Menu = nil
			if _, ok := s.Update(cmd()); !ok {
				t.Fatal("the models message was not taken")
			}
			if d := modelLineDetail(t, s); d != tc.detail {
				t.Errorf("detail %q, want %q", d, tc.detail)
			}
			if got := openModelMenu(t, s); strings.Join(got, "|") != strings.Join(tc.menu, "|") {
				t.Errorf("menu %v, want %v", got, tc.menu)
			}
			pickMenu(t, s, "default")
			if s.agents.Picker.OCModel != "" || s.agents.Picker.Menu != nil {
				t.Errorf("default not taken")
			}
			s.agents.Picker.Cursor = lineIndex(t, s, "Model: ")
			press(s, "enter")
			mn := s.agents.Picker.Menu
			mn.cursor = len(mn.items) - 1
			press(s, "enter", "ollama/llama3", "enter")
			if s.agents.Picker.OCModel != "ollama/llama3" {
				t.Errorf("other… not taken: %q", s.agents.Picker.OCModel)
			}
			if tc.name == "list" {
				pickMenu(t, s, "openrouter/qwen/qwen3-coder")
				if s.agents.Picker.OCModel != "openrouter/qwen/qwen3-coder" || !strings.HasPrefix(s.agents.Picker.Choices[0].Label(), "OpenCode · does not ask · openrouter/qwen/qwen3-coder") {
					t.Errorf("listed name not taken: %q", s.agents.Picker.Choices[0].Label())
				}
			}
		})
	}
}

func TestAModelNameIsCleanedForTheScreen(t *testing.T) {
	r := ocPickerRig(t, true)
	p := r.s.agents.Picker
	p.models = listedModels{state: fetchFailed, err: "bad\x1b[2Jthing\nsecond"}
	for _, it := range r.s.listedModelItems(p) {
		if strings.ContainsAny(it.name+it.refusal, "\x1b\n") {
			t.Errorf("drawn uncleaned: %q %q", it.name, it.refusal)
		}
	}
	if strings.ContainsAny(listedModelNote(p, p.OCModel), "\x1b\n") {
		t.Errorf("note uncleaned: %q", listedModelNote(p, p.OCModel))
	}
}

func TestTheFetchNeverStartsForAPickerThatNeverLandsOnOpenCode(t *testing.T) {
	calls := hookModels(t, func(context.Context) (modellist.Result, error) { return modellist.Result{}, nil })
	r := ocPickerRig(t, true)
	s := r.s
	var cmds []tea.Cmd
	for _, line := range []string{"Model: ", "Effort: "} {
		s.agents.Picker.Cursor = lineIndex(t, s, line)
		cmds = append(cmds, s.HandlePickerKey(enterPress), s.HandlePickerKey(enterPress))
	}
	at := lineIndex(t, s, "Program: ")
	s.agents.Picker.Cursor = at
	cmds = append(cmds, s.HandlePickerKey(enterPress))
	if got := s.agents.Picker.Choices[at].Label(); got != "Program: Codex" {
		t.Fatalf("program %q", got)
	}
	cmds = append(cmds, s.HandlePickerKey(tea.KeyMsg{Type: tea.KeyTab}), s.HandlePickerKey(tea.KeyMsg{Type: tea.KeyTab}))
	s.agents.Picker.Cursor = lineIndex(t, s, "Identity: ")
	cmds = append(cmds, s.HandlePickerKey(enterPress), s.HandlePickerKey(tea.KeyMsg{Type: tea.KeyEsc}))
	for _, c := range cmds {
		if c != nil {
			_ = c()
		}
	}
	press(s, "esc")
	s.openPickerFor(startTarget{})
	r.startNamed(t, "n1")
	if *calls != 0 {
		t.Errorf("the models list was asked for %d times", *calls)
	}
}

func TestOpenCodeNotInstalledNeverAsksForItsModels(t *testing.T) {
	calls := hookModels(t, func(context.Context) (modellist.Result, error) { return modellist.Result{}, nil })
	r := ocPickerRig(t, false)
	if cmd := toOpenCode(t, r.s); cmd != nil {
		_ = cmd()
	}
	if *calls != 0 {
		t.Errorf("asked %d times", *calls)
	}
}

func TestASlowFetchNeverBlocksAKey(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	hookModels(t, func(context.Context) (modellist.Result, error) {
		close(entered)
		<-release
		return modellist.Result{Names: []string{"opencode/big-pickle"}}, nil
	})
	r := ocPickerRig(t, true)
	s := r.s
	cmd := toOpenCode(t, s)
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	<-entered
	press(s, "j", "k")
	pickMenu(t, s, "default")
	s.agents.Picker.Cursor = lineIndex(t, s, "Model: ")
	press(s, "enter")
	mn := s.agents.Picker.Menu
	mn.cursor = len(mn.items) - 1
	press(s, "enter", "opencode/typed-one", "enter")
	if s.agents.Picker.OCModel != "opencode/typed-one" {
		t.Errorf("keys were not taken while the list loads: %q", s.agents.Picker.OCModel)
	}
	close(release)
	s.Update(<-got)
	if d := modelLineDetail(t, s); d != "1 listed by OpenCode" {
		t.Errorf("detail after the fetch %q", d)
	}
}

func TestAFetchThatLandsAfterThePickerClosedStaysWithItsOwnPicker(t *testing.T) {
	hookModels(t, func(context.Context) (modellist.Result, error) {
		return modellist.Result{Names: []string{"opencode/big-pickle"}}, nil
	})
	r := ocPickerRig(t, true)
	s := r.s
	cmd := toOpenCode(t, s)
	old := s.agents.Picker
	press(s, "esc")
	s.openPickerFor(startTarget{})
	s.Update(cmd())
	if s.agents.Picker == old || s.agents.Picker.models.state != fetchNone || old.models.state != fetchDone || len(old.models.names) != 1 {
		t.Errorf("new picker %v, closed picker %v", s.agents.Picker.models, old.models)
	}
}

func TestTheListComesFromAStandInOpenCodeThroughModellist(t *testing.T) {
	openCodeStandIn(t, "#!/bin/sh\n[ \"$1 $2\" = \"models --standalone\" ] || exit 9\nprintf 'opencode/big-pickle\\nopenrouter/anthropic/claude-x\\nollama/gpt-oss:20b\\n'\n")
	r := pinPickerRig(t)
	r.s.desk.OpenCodeBin = "opencode"
	cmd := toOpenCode(t, r.s)
	msg := cmd().(listedModelsMsg)
	if msg.err != nil && !errors.Is(msg.err, modellist.ErrNoModels) {
		t.Fatalf("fetch %v", msg.err)
	}
	r.s.Update(msg)
	if got := openModelMenu(t, r.s); strings.Join(got, "|") != "default|opencode/big-pickle|ollama/gpt-oss:20b|other…" {
		t.Errorf("menu %v", got)
	}
}

func TestAReturningPickerTakesTheListThatLandedWhileItWasClosed(t *testing.T) {
	hookModels(t, func(context.Context) (modellist.Result, error) {
		return modellist.Result{Names: []string{"opencode/big-pickle"}}, nil
	})
	r := ocPickerRig(t, true)
	r.failStarts("a refusal")
	fetch := toOpenCode(t, r.s)
	start := r.nameAndStart(t, "oc")
	r.s.Update(fetch())
	r.s.Update(start())
	p := r.s.agents.Picker
	if p == nil || p.models.state != fetchDone || len(p.models.names) != 1 {
		t.Fatalf("picker %v", p != nil)
	}
	if d := modelLineDetail(t, r.s); strings.Contains(d, "loading") {
		t.Errorf("the Model line still says %q", d)
	}
}

func TestARefusalAfterTheUserMovedOnNeverBringsThePickerBack(t *testing.T) {
	r := ocPickerRig(t, true)
	toProgram(t, r.s, "OpenCode")
	p := r.s.agents.Picker
	c := p.Choices[0]
	c.from = p
	r.s.agents.Picker = nil
	r.s.armPicker(c)
	r.s.NoteUserInput()
	r.s.refuseBack(c, "late")
	if r.s.agents.Picker != nil || r.h.notice != "late" {
		t.Errorf("picker %v notice %q", r.s.agents.Picker != nil, r.h.notice)
	}
	r.s.armPicker(c)
	r.s.refuseBack(c, "now")
	if r.s.agents.Picker != p {
		t.Error("an armed picker did not come back")
	}
}
