package app

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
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
