package app

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

func (m *Model) lineOverQuestion() bool { return m.line.open() && m.line.ask == nil }

func (m *Model) questionLineKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if m.line.open() && m.line.ask == nil && (m.line.under != nil || m.questionOpen()) {
		if msg.Type == tea.KeyEnter && strings.TrimSpace(m.line.text) != "" && !m.line.dropped {
			return m.runOverQuestion(), true
		}
		under := m.line.under
		cmd := m.handleLineKey(msg)
		if !m.line.open() && under != nil {
			m.line = lineEdit{kind: common.LineCommand, ask: under}
		}
		return cmd, true
	}
	if msg.String() != ":" || !m.questionOpen() || m.requestTyping() {
		return nil, false
	}
	under := m.line.ask
	m.openLine(common.LineCommand)
	m.line.under = under
	return nil, true
}

func (m *Model) reviewRefuses(text string) bool {
	if !m.reviewHasKeys() {
		return false
	}
	word, _, _ := strings.Cut(text, " ")
	matches := m.paletteMatches(word)
	return len(matches) == 0 || !reviewWords[matches[0].name]
}

const questionPutAwayNote = "The question was put away unanswered"

func (m *Model) runOverQuestion() tea.Cmd {
	kind, text, under := m.line.kind, strings.TrimSpace(m.line.text), m.line.under
	if m.reviewRefuses(text) {
		m.line = lineEdit{}
		return m.runLine(kind, text)
	}
	m.line = lineEdit{}
	if under != nil {
		m.line = lineEdit{kind: common.LineCommand, ask: under}
	}
	var cmds []tea.Cmd
	asked := m.questionOpen()
	for _, k := range []tea.KeyMsg{{Type: tea.KeyEsc}, {Type: tea.KeyRunes, Runes: []rune("n")}} {
		if !m.questionOpen() {
			break
		}
		_, cmd := m.routeKey(k)
		cmds = append(cmds, cmd)
	}
	said := m.notice
	if said == "" && asked {
		said = questionPutAwayNote
	}
	m.notice = ""
	cmds = append(cmds, m.runLine(kind, text))
	switch {
	case said == "":
	case m.notice == "":
		m.notice = said
	default:
		m.notice = said + " · " + m.notice
	}
	return tea.Batch(cmds...)
}
