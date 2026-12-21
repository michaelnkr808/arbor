package agentsview

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const agyIdleScreen = `      ▄▀▀▄        Antigravity CLI 1.5.29
     ▀▀▀▀▀▀       someone@example.com (Google AI Pro · Trial)
    ▀▀▀▀▀▀▀▀      Gemini 4 Hydrogen (High)

 ┃ Auto is now the default agent mode
────────────────────────────────────────────────────────────────────
> Auto mode: edits & safe commands auto-approved (shift+tab to cycle)
────────────────────────────────────────────────────────────────────
? for shortcuts                                                      auto · Gemini 4 Hydrogen · high
`

const agyWorkingScreen = `> say hi
⣾  Generating...
────────────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────────────
esc to cancel                                                        auto · Gemini 4 Hydrogen · high
`

const agyTrustScreen = `Accessing workspace:

/private/tmp/work

Do you trust the contents of this project?

Antigravity CLI requires permission to read, edit, and execute files here.

> Yes, I trust this folder
  No, exit

  ↑/↓ Navigate · enter Confirm
                                                                     auto · Gemini 4 Hydrogen · high
`

const agySignInScreen = ` Welcome to the Antigravity CLI. You are currently not signed in.

 Select login method:
 > 1. Google OAuth
   2. Use a Google Cloud project

   ↑/↓ Navigate · enter Select
`

const agySlashMenuScreen = `> /
  /config   Open settings
  ↑/↓ Navigate · enter Select · tab Complete
esc to cancel                                                        auto · Gemini 4 Hydrogen · high
`

func TestAnAntigravityScreenReadsIdleAndWorkingOnly(t *testing.T) {
	for name, c := range map[string]struct {
		screen string
		state  CodexState
		model  string
	}{
		"idle":       {agyIdleScreen, CodexIdle, "Gemini 4 Hydrogen"},
		"working":    {agyWorkingScreen, CodexWorking, "Gemini 4 Hydrogen"},
		"trust":      {agyTrustScreen, CodexNeedsYou, "Gemini 4 Hydrogen"},
		"sign-in":    {agySignInScreen, CodexStarting, ""},
		"slash menu": {agySlashMenuScreen, CodexStarting, ""},
		"empty":      {"", CodexStarting, ""},
	} {
		if state, model := AntigravityScreen(c.screen); state != c.state || model != c.model {
			t.Errorf("%s: %q %q", name, state, model)
		}
	}
	if screenReaderOf("agy") == nil || screenReaderOf("grok") == nil || screenReaderOf("opencode") == nil {
		t.Error("screen readers")
	}
}

func TestAnAntigravityRowSaysIdleWorkingOrRunningAndKeepsTheModel(t *testing.T) {
	s, _, alpha, _ := newState(t)
	for state, want := range map[CodexState]struct {
		word string
		rank agentRank
	}{
		CodexIdle:     {"idle", RankIdle},
		CodexWorking:  {"working", RankWorking},
		CodexStarting: {"running", RankWorking},
		"":            {"running", RankWorking},
	} {
		row := s.basicRow(CodexPane{Name: "ag", Path: alpha.Path, PaneID: "%3", ProjectID: alpha.ID, Found: true, Runtime: "agy", State: state, Model: "Gemini 4 Hydrogen"})
		if row.State != want.word || row.Rank != want.rank || row.Warn || row.Runtime != "agy" || row.Key != "agy:ag" || row.ShownModel != "Gemini 4 Hydrogen" {
			t.Errorf("%q: %+v", state, row)
		}
	}
	d := s.basicDetail(s.basicRow(CodexPane{Name: "ag", Runtime: "agy"}))
	if !strings.HasPrefix(d.Hint, "An Antigravity agent. Arbor has partial support") || !strings.Contains(d.Hint, "trust that folder") {
		t.Errorf("hint %q", d.Hint)
	}
}

func agyOnPath(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
}

func TestTheProgramLineOffersAntigravityWhenItIsInstalled(t *testing.T) {
	agyOnPath(t)
	r := pinPickerRig(t)
	if got := programCycle(t, r.s, 5); got != "Claude Code|Codex|OpenCode|Antigravity|Claude Code" {
		t.Errorf("cycle %s", got)
	}
}

func TestThePickersAntigravityStartAsksAndSkipsOnlyOnSkip(t *testing.T) {
	for _, skip := range []bool{false, true} {
		agyOnPath(t)
		r := pinPickerRig(t)
		toProgram(t, r.s, "Antigravity")
		want := "agy"
		if skip {
			press(r.s, "tab")
			want = "agy --dangerously-skip-permissions"
		}
		if d := r.s.pickerView().Choices[lineIndex(t, r.s, "Command")].Detail; d != want {
			t.Errorf("command %q", d)
		}
		o := r.startNamed(t, "ag")
		if o.Program != "agy" || o.SkipPermissions != skip || o.Model != "" || len(o.Args) != 0 || o.PromptFile != "" {
			t.Errorf("options %+v", o)
		}
	}
}

func TestAnAntigravityIdentityGivesItsPromptToPromptInteractive(t *testing.T) {
	agyOnPath(t)
	r := pinPickerRig(t)
	prompt := filepath.Join(t.TempDir(), "ag.md")
	if err := os.WriteFile(prompt, []byte("You are Ag.\n\nRead the brief.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: "agy", PromptFile: prompt}
	p := r.s.agents.Picker
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Ag", Kind: workspace.RoleAgent, Backend: workspace.BackendAntigravity}))
	p.chooseIdentity(len(p.Identities) - 1)
	r.s.syncPicker(p)
	if got := p.Choices[lineIndex(t, r.s, "Program: ")].Label(); got != "Program: Antigravity" {
		t.Errorf("program line %q", got)
	}
	o := r.startNamed(t, "ag")
	if o.Program != "agy" || o.PromptFile != "" || !slices.Equal(o.Args, []string{"You are Ag. Read the brief."}) {
		t.Errorf("options %+v", o)
	}
}
