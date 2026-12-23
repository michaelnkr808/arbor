package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const anyoneSkips = "---\nname: Anyone\nkind: agent\nbackend: any\nmodel.codex: gpt-5.5\nmodel.claudecode: opus\nskip_permissions: true\n---\nYou help.\n"

const anyoneAsks = "---\nname: Anyone\nkind: agent\nbackend: any\nmodel.codex: gpt-5.5\nmodel.claudecode: opus\n---\nYou help.\n"

func pickScene(t *testing.T, role string) *keyScene {
	t.Helper()
	dir := t.TempDir()
	list, err := filepath.Abs("../agentsview/testdata/codex-live-0.166.0-trimmed.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"codex", "grok", "agy", "muse", "opencode"} {
		body := "#!/bin/sh\nexit 3\n"
		if name == "codex" {
			body = "#!/bin/sh\n[ \"$1\" = debug ] && exec cat '" + list + "'\nexit 3\n"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	sc := requestScene(t)
	sc.desk.CodexBin = filepath.Join(dir, "codex")
	sc.writeRole(t, "anyone.md", role)
	r, err := sc.m.ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: sc.a.ID, Lead: "boss", Craft: "Anyone", Name: "helper", Why: "we need help"}, sc.m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	openOn(sc.m, "request:"+r.ID)
	settlePick(sc.m, pressCmd(sc.m, "enter"))
	return sc
}

func settlePick(m *Model, cmd tea.Cmd) {
	for _, msg := range messages(cmd) {
		if _, ok := msg.(tea.KeyMsg); ok {
			continue
		}
		_, next := m.Update(msg)
		settleInbox(m, next)
	}
	m.View()
}

func pickTo(t *testing.T, m *Model, label string) {
	t.Helper()
	for i := 0; i < 40; i++ {
		if strings.Contains(oneScreenText(m), "▶ "+label) {
			return
		}
		settlePick(m, pressCmd(m, "j"))
	}
	t.Fatalf("the cursor never reached %q:\n%s", label, oneScreenText(m))
}

func pickProgram(t *testing.T, m *Model, k programs.Kind) {
	t.Helper()
	if m.reqPanel.pick == nil {
		settlePick(m, pressCmd(m, "y"))
	}
	pickTo(t, m, k.Name)
	settlePick(m, pressCmd(m, "enter"))
}

func offeredKinds() []programs.Kind {
	var out []programs.Kind
	for _, k := range programs.All() {
		if k.Allows(programs.StartIdentity) && !k.IsOpenCode() {
			out = append(out, k)
		}
	}
	return out
}

func startedArgs(t *testing.T, sc *keyScene) string {
	t.Helper()
	calls := sc.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v (notice %q)\n%s", calls, sc.m.notice, oneScreenText(sc.m))
	}
	return strings.Join(calls[0], " ")
}

func TestThePickedDefaultStartsTheProgramsOwnModelNotTheIdentitys(t *testing.T) {
	for _, c := range []struct{ id, own string }{{programs.IDCodex, "gpt-5.5"}, {programs.IDClaudeCode, "opus"}} {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			sc := pickScene(t, anyoneAsks)
			pickProgram(t, sc.m, k)
			if screen := oneScreenText(sc.m); !strings.Contains(screen, "▶ "+c.own+" (from Anyone)") {
				t.Fatalf("the identity's model is not under the cursor:\n%s", screen)
			}
			pickTo(t, sc.m, "default")
			settlePick(sc.m, pressCmd(sc.m, "enter"))
			if args := startedArgs(t, sc); strings.Contains(args, c.own) {
				t.Errorf("default started the identity's model:\n%s", args)
			}
		})
	}
}

func TestSkippedPermissionPromptsAreShownBeforeTheKeyThatStarts(t *testing.T) {
	for _, k := range offeredKinds() {
		t.Run(k.Name, func(t *testing.T) {
			sc := pickScene(t, anyoneSkips)
			const say = "skips permission prompts"
			if details := oneScreenText(sc.m); !strings.Contains(details, say) {
				t.Errorf("the details do not say it:\n%s", details)
			}
			settlePick(sc.m, pressCmd(sc.m, "y"))
			pickTo(t, sc.m, k.Name)
			if screen := oneScreenText(sc.m); !strings.Contains(screen, "▶ "+k.Name+" · "+say) {
				t.Errorf("the program question does not say it:\n%s", screen)
			}
			settlePick(sc.m, pressCmd(sc.m, "enter"))
			if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
				t.Fatalf("it started from the program question: %v", calls)
			}
			if screen := oneScreenText(sc.m); !strings.Contains(screen, say) {
				t.Errorf("the model question does not say it:\n%s", screen)
			}
			settlePick(sc.m, pressCmd(sc.m, "enter"))
			if args := startedArgs(t, sc); !strings.Contains(args, k.Launch().SkipFlag) {
				t.Errorf("no %s in\n%s", k.Launch().SkipFlag, args)
			}
		})
	}
}

func TestAnIdentityThatAsksSaysNothingOfSkipping(t *testing.T) {
	sc := pickScene(t, anyoneAsks)
	settlePick(sc.m, pressCmd(sc.m, "y"))
	if screen := oneScreenText(sc.m); strings.Contains(screen, "skips permission") {
		t.Errorf("screen:\n%s", screen)
	}
}

func TestEveryOfferedProgramTakesATypedModelNameForAnIdentity(t *testing.T) {
	for _, k := range offeredKinds() {
		t.Run(k.Name, func(t *testing.T) {
			sc := pickScene(t, anyoneAsks)
			pickProgram(t, sc.m, k)
			screen := oneScreenText(sc.m)
			why := workspace.CheckProgramModel(k.ID, "some-model")
			if !strings.Contains(screen, "other…") || why != "" {
				t.Fatalf("other… is not offered, or a typed name is refused (%q):\n%s", why, screen)
			}
		})
	}
}

func openNameBox(t *testing.T, sc *keyScene) {
	t.Helper()
	pickProgram(t, sc.m, programs.ByID(programs.IDCodex))
	pickTo(t, sc.m, "other…")
	settlePick(sc.m, pressCmd(sc.m, "enter"))
}

func TestAPasteGoesIntoTheModelNameBox(t *testing.T) {
	sc := pickScene(t, anyoneAsks)
	openNameBox(t, sc)
	_, cmd := sc.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("gpt-5.4-mini\n"), Paste: true})
	settlePick(sc.m, cmd)
	if screen := oneScreenText(sc.m); !strings.Contains(screen, "gpt-5.4-mini") {
		t.Fatalf("the paste was dropped (notice %q):\n%s", sc.m.notice, screen)
	}
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Fatalf("the paste started it: %v", calls)
	}
	settlePick(sc.m, pressCmd(sc.m, "enter"))
	if args := startedArgs(t, sc); !strings.Contains(args, "-m gpt-5.4-mini") {
		t.Errorf("args\n%s", args)
	}
}

func TestFastTypingGoesIntoTheModelNameBoxAndAnEnterRightBehindItDoesNotStart(t *testing.T) {
	sc := pickScene(t, anyoneAsks)
	openNameBox(t, sc)
	sc.m.letterHold = true
	at := sc.m.oneNow()
	sc.m.one.now = func() time.Time { return at }
	for _, r := range "gpt-5.4:a" {
		_, cmd := sc.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		_ = cmd
	}
	if got := sc.m.reqPanel.pick.input.Value(); got != "gpt-5.4:a" {
		t.Errorf("the box has %q (notice %q)", got, sc.m.notice)
	}
	_, cmd := sc.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	settlePick(sc.m, cmd)
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 || sc.m.reqPanel.pick == nil {
		t.Errorf("an Enter in the same read as the text started it: %v", calls)
	}
}

func TestTheModelQuestionShowsCodexsOwnList(t *testing.T) {
	sc := pickScene(t, anyoneAsks)
	settlePick(sc.m, pressCmd(sc.m, "y"))
	pickTo(t, sc.m, "Codex")
	cmd := pressCmd(sc.m, "enter")
	if screen := oneScreenText(sc.m); !strings.Contains(screen, "loading Codex's models") || !strings.Contains(screen, "default") || !strings.Contains(screen, "other…") {
		t.Errorf("while the list is read:\n%s", screen)
	}
	settlePick(sc.m, cmd)
	screen := oneScreenText(sc.m)
	if strings.Contains(screen, "loading") || !strings.Contains(screen, "-m gpt-") {
		t.Errorf("the list did not come in:\n%s", screen)
	}
	if !strings.Contains(screen, "▶ gpt-5.5 (from Anyone)") {
		t.Errorf("the cursor left the identity's model:\n%s", screen)
	}
}

func TestTheBottomLineNamesTheKeysOfTheProgramAndModelQuestions(t *testing.T) {
	sc := pickScene(t, anyoneAsks)
	bottom := func() string {
		lines := strings.Split(strings.TrimRight(oneScreenText(sc.m), "\n "), "\n")
		return lines[len(lines)-1]
	}
	settlePick(sc.m, pressCmd(sc.m, "y"))
	if got := bottom(); strings.Contains(got, "approve") || !strings.Contains(got, "picks the program") {
		t.Errorf("program question: %q", got)
	}
	pickProgram(t, sc.m, programs.ByID(programs.IDCodex))
	if got := bottom(); strings.Contains(got, "approve") || !strings.Contains(got, "starts it") {
		t.Errorf("model question: %q", got)
	}
	pickTo(t, sc.m, "other…")
	settlePick(sc.m, pressCmd(sc.m, "enter"))
	if got := bottom(); strings.Contains(got, "approve") || !strings.Contains(got, "back to the list") {
		t.Errorf("name box: %q", got)
	}
}

func TestThePickerStillWarnsThatAnAnyProgramIdentitySkipsPrompts(t *testing.T) {
	for _, c := range []struct {
		role string
		want bool
	}{{anyoneSkips, true}, {anyoneAsks, false}} {
		e := newDeskEnv(t)
		e.writeRole(t, "anyone.md", c.role)
		pressC(e.m)
		openMore(e.m)
		if note := menuPick(t, e.m, "Identity", "Anyone"); note != "" {
			t.Fatal(note)
		}
		p := e.m.agents.Inner().Picker
		if p.Identity == nil || p.Identity.Skip != c.want || p.Choices[0].Skip != c.want {
			t.Errorf("skip shown is not %v: identity %+v", c.want, p.Identity)
		}
		labels := strings.Join(pickerLabels(e.m), "\n")
		if got := strings.Contains(labels, "Permissions: skip"); got != c.want {
			t.Errorf("want the skip shown %v:\n%s", c.want, labels)
		}
	}
}

func TestAYOrNTypedInTheModelNameBoxIsAlwaysText(t *testing.T) {
	for _, gap := range []time.Duration{0, time.Second} {
		sc := pickScene(t, anyoneAsks)
		openNameBox(t, sc)
		sc.m.letterHold = true
		at := sc.m.oneNow()
		sc.m.one.now = func() time.Time { return at }
		const name = "gpt-5.4-mini-ynny"
		for _, r := range name {
			at = at.Add(gap)
			_, cmd := sc.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			if cmd != nil && sc.m.burstGroup.on {
				t.Fatalf("gap %v: %q was held as an answer", gap, r)
			}
		}
		for range 2 {
			sc.m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
		}
		if got, want := sc.m.reqPanel.pick.input.Value(), strings.TrimSuffix(name, "ny"); got != want {
			t.Errorf("gap %v: the box has %q, want %q (notice %q)", gap, got, want, sc.m.notice)
		}
		if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
			t.Errorf("typing started it: %v", calls)
		}
		at = at.Add(time.Second)
		_, cmd := sc.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		settlePick(sc.m, cmd)
		if args := startedArgs(t, sc); !strings.Contains(args, "-m gpt-5.4-mini-yn ") {
			t.Errorf("args\n%s", args)
		}
	}
}
