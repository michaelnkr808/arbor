package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const codexCatalogBody = "[ \"$*\" = \"debug models\" ] || exit 9\n" +
	"printf '%s' '{\"models\":[{\"slug\":\"gpt-5.5\",\"visibility\":\"list\"},{\"slug\":\"gpt-5.5-mini\",\"visibility\":\"list\"},{\"slug\":\"old-one\",\"visibility\":\"hide\"}]}'"

func codexModelsRig(t *testing.T, body string) (*startRig, func() []string) {
	t.Helper()
	r, made := everyProgramRig(t)
	script := "#!/bin/sh\nexit 3\n"
	if body != "" {
		script = "#!/bin/sh\n" + body + "\n"
	}
	if err := os.WriteFile(r.s.desk.CodexBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return r, made
}

func toCodex(t *testing.T, s *State) tea.Cmd {
	t.Helper()
	var cmd tea.Cmd
	for range pickerPrograms {
		at := lineIndex(t, s, "Program: ")
		if s.agents.Picker.Choices[at].Label() == "Program: Codex" {
			return cmd
		}
		s.agents.Picker.Cursor = at
		cmd = s.HandlePickerKey(enterPress)
	}
	t.Fatal("the Program line never showed Codex")
	return nil
}

func codexModelsHook(t *testing.T, fn func() (modellist.Result, error)) *int {
	t.Helper()
	calls := 0
	old := listModels
	listModels = func(context.Context, programs.Kind) (modellist.Result, error) {
		calls++
		return fn()
	}
	t.Cleanup(func() { listModels = old })
	return &calls
}

func codexStartArgs(t *testing.T, made func() []string) []string {
	t.Helper()
	args := made()
	at := slices.IndexFunc(args, func(a string) bool { return filepath.Base(a) == "codex" })
	if at < 0 {
		t.Fatalf("no codex in the start: %q", args)
	}
	return args[at+1:]
}

func TestCodexModelMenuListsCodexsOwnModels(t *testing.T) {
	r, made := codexModelsRig(t, codexCatalogBody)
	s := r.s
	openPicker(t, r)
	cmd := toCodex(t, s)
	if cmd == nil {
		t.Fatal("no fetch started")
	}
	if d := modelLineDetail(t, s); d != "loading Codex's models…" {
		t.Errorf("loading detail %q", d)
	}
	if got := openModelMenu(t, s); strings.Join(got, "|") != "default|loading Codex's models…|other…" {
		t.Errorf("loading menu %v", got)
	}
	s.agents.Picker.Menu = nil
	s.Update(cmd())
	if d := modelLineDetail(t, s); d != "Codex's own; 2 listed" {
		t.Errorf("detail %q", d)
	}
	if got := openModelMenu(t, s); strings.Join(got, "|") != "default|gpt-5.5|gpt-5.5-mini|other…" {
		t.Errorf("menu %v", got)
	}
	pickMenu(t, s, "gpt-5.5-mini")
	if s.agents.Picker.Model != "gpt-5.5-mini" || !strings.HasPrefix(s.agents.Picker.Choices[0].Label(), "Codex · ") || !strings.Contains(s.agents.Picker.Choices[0].Label(), "gpt-5.5-mini") {
		t.Errorf("listed name not taken: %q %q", s.agents.Picker.Model, s.agents.Picker.Choices[0].Label())
	}
	if d := modelLineDetail(t, s); d != "2 listed by Codex" {
		t.Errorf("detail %q", d)
	}
	startFromPicker(t, r, "cx")
	if args := codexStartArgs(t, made); !hasRun(args, "-m", "gpt-5.5-mini") {
		t.Errorf("the start lacks the listed model: %q", args)
	}
}

func TestOtherStillTakesATypedNameWhenCodexListsModels(t *testing.T) {
	r, made := codexModelsRig(t, codexCatalogBody)
	s := r.s
	openPicker(t, r)
	s.Update(toCodex(t, s)())
	s.agents.Picker.Cursor = lineIndex(t, s, "Model: ")
	press(s, "enter")
	mn := s.agents.Picker.Menu
	mn.cursor = len(mn.items) - 1
	press(s, "enter", "gpt-typed.1", "enter")
	if s.agents.Picker.Model != "gpt-typed.1" || !s.agents.Picker.ModelSet {
		t.Fatalf("other… not taken: %q", s.agents.Picker.Model)
	}
	startFromPicker(t, r, "cx")
	if args := codexStartArgs(t, made); !hasRun(args, "-m", "gpt-typed.1") {
		t.Errorf("the start lacks the typed model: %q", args)
	}
}

func TestACodexListThatFailsIsSlowOrEmptySaysSoAndAStartStillWorks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		detail string
		line   string
	}{
		{"failed", &modellist.ExitError{Code: 2, Stderr: "not logged in"},
			"Codex's models could not be listed: the program failed (exit 2): not logged in", "could not list models"},
		{"empty", modellist.ErrNoModels,
			"Codex listed no models Arbor may use", "no models listed"},
		{"slow", modellist.ErrTimedOut,
			"Codex's models could not be listed: the program did not answer in time", "could not list models"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			codexModelsHook(t, func() (modellist.Result, error) { return modellist.Result{}, tc.err })
			r, made := codexModelsRig(t, "")
			s := r.s
			openPicker(t, r)
			cmd := toCodex(t, s)
			s.agents.Picker.Menu = nil
			press(s, "j", "k")
			s.Update(cmd())
			if d := modelLineDetail(t, s); d != tc.detail {
				t.Errorf("detail %q, want %q", d, tc.detail)
			}
			if got := openModelMenu(t, s); strings.Join(got, "|") != "default|"+tc.line+"|other…" {
				t.Errorf("menu %v", got)
			}
			s.agents.Picker.Menu.cursor = 1
			press(s, "enter")
			if s.agents.Picker.Menu == nil || s.agents.Picker.Menu.note == "" {
				t.Fatalf("the note line did not say why")
			}
			s.agents.Picker.Menu.cursor = len(s.agents.Picker.Menu.items) - 1
			press(s, "enter", "gpt-typed", "enter")
			if s.agents.Picker.Model != "gpt-typed" {
				t.Fatalf("other… not taken: %q", s.agents.Picker.Model)
			}
			startFromPicker(t, r, "cx")
			if args := codexStartArgs(t, made); !hasRun(args, "-m", "gpt-typed") {
				t.Errorf("the start lacks the typed model: %q", args)
			}
		})
	}
}

func TestAStartNeverWaitsForTheCodexList(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	codexModelsHook(t, func() (modellist.Result, error) {
		close(entered)
		<-release
		return modellist.Result{Names: []string{"gpt-5.5"}}, nil
	})
	r, made := codexModelsRig(t, "")
	s := r.s
	openPicker(t, r)
	cmd := toCodex(t, s)
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	<-entered
	startFromPicker(t, r, "cx")
	if args := codexStartArgs(t, made); hasRun(args, "-m") {
		t.Errorf("a model went to a start made while the list loaded: %q", args)
	}
	close(release)
	s.Update(<-got)
}

func TestARememberedCodexModelStaysUsableListedOrNot(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		cursor      string
	}{
		{"listed", "gpt-5.5-mini", "gpt-5.5-mini"},
		{"no longer listed", "gpt-gone", "other…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, made := codexModelsRig(t, codexCatalogBody)
			s := r.s
			ws := workspace.Open(t.TempDir())
			if err := ws.SavePickerMemory(workspace.PickerMemory{Program: programs.IDCodex, Models: map[string]string{programs.IDCodex: tc.model}}); err != nil {
				t.Fatal(err)
			}
			r.h.ws = ws
			cmd := s.openPickerFor(startTarget{})
			p := s.agents.Picker
			if p == nil || cmd == nil {
				t.Fatalf("no picker or fetch: %q", r.h.notice)
			}
			press(s, "j", "enter")
			if p.pickedProgram != "codex" || p.Model != tc.model {
				t.Fatalf("remembered program %q model %q", p.pickedProgram, p.Model)
			}
			s.Update(cmd())
			p.Cursor = lineIndex(t, s, "Model: ")
			press(s, "enter")
			mn := p.Menu
			if got := mn.items[mn.cursor].name; got != tc.cursor {
				t.Errorf("the pop-up rests on %q, want %q", got, tc.cursor)
			}
			press(s, "esc")
			startFromPicker(t, r, "cx")
			if args := codexStartArgs(t, made); !hasRun(args, "-m", tc.model) {
				t.Errorf("the start lacks the remembered model: %q", args)
			}
		})
	}
}

func TestCodexsListIsAskedOnlyOnceCodexIsPickedAndOncePerPicker(t *testing.T) {
	calls := codexModelsHook(t, func() (modellist.Result, error) {
		return modellist.Result{Names: []string{"gpt-5.5"}}, nil
	})
	r, _ := codexModelsRig(t, "")
	s := r.s
	p := openPicker(t, r)
	if p.pickedProgram != "" {
		t.Fatalf("the picker opened on %q", p.pickedProgram)
	}
	for _, kind := range []ChoiceKind{choiceModel, choiceEffort, choiceIdentity} {
		s.openMenu(p, kind)
		p.Menu = nil
	}
	if *calls != 0 {
		t.Fatalf("asked %d times while Claude Code was picked", *calls)
	}
	var cmds []tea.Cmd
	for range len(pickerPrograms) * 2 {
		at := lineIndex(t, s, "Program: ")
		p.Cursor = at
		cmds = append(cmds, s.HandlePickerKey(enterPress))
	}
	for _, c := range cmds {
		if c != nil {
			s.Update(c())
		}
	}
	if *calls != 3 {
		t.Errorf("three programs list models and each was asked %d times in all, want 3", *calls)
	}
}

func TestClaudeCodesPopUpIsUnchangedByCodexsList(t *testing.T) {
	codexModelsHook(t, func() (modellist.Result, error) {
		return modellist.Result{Names: []string{"gpt-5.5"}}, nil
	})
	r, _ := codexModelsRig(t, "")
	s := r.s
	openPicker(t, r)
	s.Update(toCodex(t, s)())
	toProgram(t, s, "Claude Code")
	got := openModelMenu(t, s)
	if want := "sonnet|opus|fable|haiku|default|other…"; strings.Join(got, "|") != want {
		t.Errorf("Claude Code's menu %v, want %s", got, want)
	}
	if d := modelLineDetail(t, s); strings.Contains(d, "Codex") || strings.Contains(d, "listed") {
		t.Errorf("Claude Code's model detail %q", d)
	}
}
