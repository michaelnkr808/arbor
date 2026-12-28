package app

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var typedWords = regexp.MustCompile(`(zq|pasted: )[^│\n]*`)

func typedIn(m *Model) string {
	return strings.TrimSpace(typedWords.FindString(oneScreenText(m)))
}

func typedKeys() []tea.KeyMsg {
	return []tea.KeyMsg{runes("zq"), {Type: tea.KeySpace, Runes: []rune(" ")}, runes("vx"), runes("y"), runes("1"), runes("n"), runes("j")}
}

func textStates(t *testing.T) []keyState {
	t.Helper()
	var out []keyState
	for _, s := range allKeyStates() {
		if stateHolders[s.name].kind() == kindText {
			out = append(out, s)
		}
	}
	return out
}

func openToType(t *testing.T, s keyState) *Model {
	t.Helper()
	m, is := s.open(t)
	m.letterHold = true
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
	m.View()
	if !is() {
		t.Fatalf("not open: notice %q", m.notice)
	}
	return m
}

func TestATextBoxKeepsEveryKeyTypedIntoIt(t *testing.T) {
	shortWaits(t)
	between := []struct {
		name string
		make func(t *testing.T, m *Model) func(i int)
	}{
		{"while another window holds the project", func(t *testing.T, m *Model) func(int) {
			holdProject(t, &projectEnv{ws: m.ws}, m.project)
			return func(int) {}
		}},
		{"with a poll, starts and a new size between", func(t *testing.T, m *Model) func(int) {
			canStart(m)
			return func(i int) {
				name := "new-" + string(rune('a'+i))
				feed(m, m.agents.PollNow())
				m.Update(started(m.project, name))
				m.Update(agentsview.AgentStartedMsg{Name: name + "x", Runtime: programs.ByID(programs.IDOpenCode).Runtime, ProjectID: m.project.ID, Err: errors.New("no room")})
				m.Update(tea.WindowSizeMsg{Width: 158 + i%3, Height: 45})
			}
		}},
		{"just after A closed by itself", func(t *testing.T, m *Model) func(int) {
			return func(int) { m.gate.closed, m.gate.closedDrawn = true, false }
		}},
	}
	for _, s := range textStates(t) {
		t.Run(s.name, func(t *testing.T) {
			m := openToType(t, s)
			for _, k := range typedKeys() {
				m.Update(k)
				m.View()
			}
			want := typedIn(m)
			if want == "" {
				t.Fatalf("nothing typed shows: notice %q\n%s", m.notice, oneScreenText(m))
			}
			for _, b := range between {
				t.Run(b.name, func(t *testing.T) {
					m := openToType(t, s)
					step := b.make(t, m)
					for i, k := range typedKeys() {
						step(i)
						m.Update(k)
						m.View()
						if strings.Contains(m.notice, "not taken") || strings.Contains(m.notice, "did nothing") {
							t.Errorf("%q: notice %q", k.String(), m.notice)
						}
					}
					if got := typedIn(m); got != want {
						t.Errorf("the box holds %q, want %q", got, want)
					}
				})
			}
		})
	}
}

func TestEnterStillWaitsWhileAnotherWindowHoldsTheProject(t *testing.T) {
	shortWaits(t)
	e := replyState(t)
	e.key("r")
	m := e.m
	m.View()
	release := holdProject(t, &projectEnv{ws: m.ws}, m.project)
	for _, k := range typedKeys() {
		m.Update(k)
	}
	m.Update(keyMsg("enter"))
	if !m.agents.ReplyOpen() || typedIn(m) != "zq vxy1nj" || !strings.Contains(m.notice, "enter did nothing") {
		t.Errorf("open %v with %q, notice %q", m.agents.ReplyOpen(), typedIn(m), m.notice)
	}
	release()
	m.Update(keyMsg("enter"))
	if m.agents.ReplyOpen() {
		t.Errorf("Enter did not send once the project was free: notice %q", m.notice)
	}
}

func TestAnAnswerToAQuestionIsNeverTakenAsText(t *testing.T) {
	for _, q := range openQuestions {
		if q.takesPaste {
			continue
		}
		t.Run(q.name, func(t *testing.T) {
			m, is := q.open(t)
			m.View()
			if !is() {
				t.Fatalf("not open: notice %q", m.notice)
			}
			for _, k := range []string{"y", "n", "1", "enter"} {
				if m.typesInto(keyMsg(k)) {
					t.Errorf("%q counts as typed text with %v open", k, holdersOf(m))
				}
			}
		})
	}
}

func mcpValueState(t *testing.T) (*Model, func() bool) {
	e := settingsEnv(t)
	m := e.m
	def, err := workspace.ParseMCPDef(json.RawMessage(`{"command": "tool", "env": {"API_KEY": ""}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ws.ChangeMCP(func(doc *workspace.MCPDoc) error {
		return doc.Put("tool", workspace.MCPEntry{All: true, Off: true, Server: def.Given})
	}); err != nil {
		t.Fatal(err)
	}
	if err := mcpview.RememberPending(filepath.Dir(m.ws.MCPPath()), "tool", def, []string{"env API_KEY"}); err != nil {
		t.Fatal(err)
	}
	goTab(t, m, settingsview.TabMCP)
	*m.keys.Cursor() = 0
	pressK(m, " ")
	return m, func() bool { return m.keys.MCPAddValues() }
}

func mcpNameState(t *testing.T) (*Model, func() bool) {
	m, _ := settingsState(typesInSettings, settingsview.TabMCP, "a")(t)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(`{"command": "tool"}`), Paste: true})
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	feed(m, cmd)
	return m, func() bool { return m.keys.MCPAddNaming() }
}

func homeFiles(t *testing.T, m *Model) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(m.ws.Home(), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		out[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNoKeySendsATextBoxWhileAnotherWindowHoldsTheProject(t *testing.T) {
	shortWaits(t)
	refuses := keysOf(holdReply, holdNoteBox, holdPrompt, holdModelName, holdSettingsText, holdRequestText)
	states := []keyState{{"a value of a server", mcpValueState}, {"the name of a server", mcpNameState}}
	for _, s := range textStates(t) {
		if refuses.has(stateHolders[s.name]) {
			states = append(states, s)
		}
	}
	for _, s := range states {
		t.Run(s.name, func(t *testing.T) {
			m, is := s.open(t)
			m.letterHold = true
			m.View()
			if !is() {
				t.Fatalf("not open: notice %q\n%s", m.notice, oneScreenText(m))
			}
			holdProject(t, &projectEnv{ws: m.ws}, m.project)
			before := homeFiles(t, m)
			m.Update(runes("zq"))
			for _, k := range []tea.KeyMsg{
				{Type: tea.KeyEnter, Alt: true}, {Type: tea.KeyCtrlJ}, {Type: tea.KeyTab}, {Type: tea.KeyShiftTab},
				{Type: tea.KeyCtrlF}, {Type: tea.KeyCtrlS}, {Type: tea.KeyCtrlX}, {Type: tea.KeyEnter},
			} {
				m.Update(k)
				m.View()
				if !is() {
					t.Fatalf("%s sent or closed it: notice %q\n%s", k.String(), m.notice, oneScreenText(m))
				}
			}
			if after := homeFiles(t, m); !maps.Equal(before, after) {
				t.Errorf("files changed: %v to %v", slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
			}
		})
	}
}

func TestLettersDoNotActOnAReviewPickerOverAReplyWhileTheProjectIsHeld(t *testing.T) {
	shortWaits(t)
	e := newReviewEnv(t)
	e.openPicker(t)
	m := e.m
	m.agents.Inner().Answer.Reply.Open = true
	m.View()
	if !m.reviewPickerOpen() || !m.agents.ReplyOpen() {
		t.Fatalf("open: %v", holdersOf(m))
	}
	holdProject(t, &projectEnv{ws: m.ws}, m.project)
	at := m.review.Cursor
	for _, k := range []string{"j", "k", "l", "q"} {
		m.Update(keyMsg(k))
		if !m.reviewPickerOpen() || m.review.Cursor != at || !strings.Contains(m.notice, "did nothing") {
			t.Fatalf("%s reached the picker: open %v, notice %q", k, m.reviewPickerOpen(), m.notice)
		}
	}
}

func TestShiftEnterKeepsItsPlaceWhileAnotherWindowHoldsTheProject(t *testing.T) {
	shortWaits(t)
	for _, name := range []string{"the reply box", "the reply box of a project", "a diff's note box", "a reply over the pipeline"} {
		t.Run(name, func(t *testing.T) {
			i := slices.IndexFunc(otherKeyStates, func(s keyState) bool { return s.name == name })
			m := openToType(t, otherKeyStates[i])
			release := holdProject(t, &projectEnv{ws: m.ws}, m.project)
			m.Update(runes("one"))
			m.Update(ui.CSIMsg{Seq: "\x1b[27;2;13~"})
			m.Update(runes("two"))
			release()
			m.Update(heldRetryMsg{})
			got := m.agents.Inner().Answer.Reply.Input.Value()
			if m.agents.NoteBoxOpen() {
				got = m.agents.Inner().Notes.Box.Input.Value()
			}
			if got != "one\ntwo" {
				t.Errorf("the box holds %q", got)
			}
		})
	}
}

func TestAServersDefinitionKeepsItsBreaksAndTabsWhileTheProjectIsHeld(t *testing.T) {
	shortWaits(t)
	m, _ := settingsState(typesInSettings, settingsview.TabMCP, "a")(t)
	m.letterHold = true
	holdProject(t, &projectEnv{ws: m.ws}, m.project)
	for _, k := range []tea.KeyMsg{runes("a"), {Type: tea.KeyEnter}, runes("b"), {Type: tea.KeyTab}, runes("c")} {
		m.Update(k)
	}
	if got := typedIn(m); got != "pasted: 2 lines, 5 characters" {
		t.Errorf("the box says %q, notice %q", got, m.notice)
	}
}
