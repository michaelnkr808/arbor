package app

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

var clickKeys = map[string]tea.KeyMsg{
	"↵":     {Type: tea.KeyEnter},
	"Enter": {Type: tea.KeyEnter},
	"Esc":   {Type: tea.KeyEsc},
	"Tab":   {Type: tea.KeyTab},
	"?":     runeKey("?"),
	"~":     runeKey(homeOpenKey),
	"W":     runeKey(nextUpKey),
}

func runeKey(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

var spaceKey = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}

func sendKey(k tea.KeyMsg) tea.Cmd { return func() tea.Msg { return k } }

func (m *Model) mouseClick(x, y int) tea.Cmd {
	if !m.mouseCalm() || x < 0 || y < 0 || x >= m.width || y >= m.height {
		return nil
	}
	m.motion.clear()
	if m.onHome() {
		return m.clickHome(x, y)
	}
	if y == m.height-1 {
		if k, ok := m.clickedHint(m.frameLine(y), x); ok {
			if m.onPipeline() {
				m.lastClickAt, m.lastClickActed = clickClock(), true
			}
			return sendKey(k)
		}
	}
	switch {
	case m.pageOpen():
		if y == 0 && strings.HasPrefix(m.frameLine(0), " arbor › ") {
			return sendKey(tea.KeyMsg{Type: tea.KeyEsc})
		}
		if m.pipelineClicks() {
			return m.clickPipeline(x, y)
		}
	case m.listClickable():
		return m.clickList(x, y)
	}
	return nil
}

var stopsMouse = keysOfKind(kindAsk).plus(ofRemote).plus(ofPicker).plus(ofReview).plus(ofPrompt).
	with(holdLabel, holdFoldKey, holdDiffGone, holdLine, holdReply, holdNoteBox, holdDiffKeys, holdFoldPane)

func (m *Model) mouseCalm() bool { return !m.anyHolds(stopsMouse) }

func (m *Model) listClickable() bool {
	return m.view == common.ViewAgents && !m.oneOverlayOpen() && !m.helpOpen && !m.switcherOpen() &&
		!m.inbox.Open && m.listPanelKind() == panelNone && !m.holds(holdPipelineSwap)
}

func (m *Model) frameLine(y int) string {
	lines := strings.Split(m.frame, "\n")
	if y < 0 || y >= len(lines) {
		return ""
	}
	return ansi.Strip(lines[y])
}

func (m *Model) onHome() bool {
	return m.pageOpen() && m.one.overlay == ovHome && !m.helpOpen && !m.switcherOpen()
}

func (m *Model) onPipeline() bool {
	return m.pageOpen() && m.one.overlay == ovPipeline && !m.helpOpen && !m.switcherOpen()
}

func (m *Model) pipelineClicks() bool { return m.onPipeline() && !m.holds(holdPipelineSwap) }

func (m *Model) clickedHint(line string, x int) (tea.KeyMsg, bool) {
	if m.statusMessage() != "" || m.pendingKeys() != "" || m.closeLine() != "" || m.agents.StatusNote() != "" {
		return tea.KeyMsg{}, false
	}
	word := hintWordAt(line, x)
	k, ok := clickKeys[word]
	if !ok && m.pipelineClicks() {
		switch {
		case word == "d":
			k, ok = runeKey(word), true
		case word == "[":
			if at := ansi.Cut(line, x, x+1); at == "[" || at == "]" {
				k, ok = runeKey(at), true
			}
		}
	}
	if k.Type == tea.KeyEnter && (m.oneOverlayOpen() || m.listPicked()) {
		return tea.KeyMsg{}, false
	}
	return k, ok
}

func hintWordAt(line string, x int) string {
	type part struct {
		from, to int
		text     string
	}
	var parts []part
	col, gap := 0, 0
	for _, r := range line {
		w := ansi.StringWidth(string(r))
		if r == ' ' {
			gap++
			col += w
			continue
		}
		switch {
		case len(parts) == 0 || gap >= 2:
			parts = append(parts, part{from: col})
		case gap == 1:
			parts[len(parts)-1].text += " "
		}
		gap = 0
		p := &parts[len(parts)-1]
		p.text += string(r)
		p.to = col + w
		col += w
	}
	for _, p := range parts {
		if x >= p.from && x < p.to {
			return strings.Fields(p.text)[0]
		}
	}
	return ""
}

func (m *Model) clickHome(x, y int) tea.Cmd {
	if y < 0 || y >= len(m.homeSpots) {
		return nil
	}
	spot := m.homeSpots[y]
	switch {
	case spot.Place >= 0:
		m.home.cursor = spot.Place
		return sendKey(tea.KeyMsg{Type: tea.KeyEnter})
	case spot.Foot >= 0 && spot.Foot == m.homeKeysRow:
		if k, ok := clickKeys[hintWordAt(m.frameLine(y), x)]; ok {
			return sendKey(k)
		}
	}
	return nil
}

const clickSettle = 500 * time.Millisecond

var clickClock = time.Now

func (m *Model) clickList(x, y int) tea.Cmd {
	lines, s := m.listScreen()
	if !m.clickSettled(listLayout(lines, s, m.height)) {
		return nil
	}
	at := ui.OneScreenRowAt(s, x, y)
	if at < 0 || !lines[at].selectable {
		return nil
	}
	target := lines[at]
	sel := oneSelectable(lines)
	if cur := m.oneCursorIndex(sel); cur >= 0 && sel[cur].key == target.key && sel[cur].pinned == target.pinned {
		m.lastClickActed = true
		if target.row.Kind == ui.OneProject {
			return sendKey(spaceKey)
		}
		return sendKey(tea.KeyMsg{Type: tea.KeyEnter})
	}
	if m.heldKeyRefused(runeKey("j")) || m.refuseOnRemote("j") {
		return nil
	}
	m.oneGo(target)
	after := tea.Batch(m.agentsAfterKey(), m.treeAfterKey())
	if target.row.Kind == ui.OneProject {
		m.lastClickActed = true
		return tea.Batch(after, sendKey(spaceKey))
	}
	lines, s = m.listScreen()
	m.lastClickLayout = listLayout(lines, s, m.height)
	return after
}

func (m *Model) clickSettled(layout string) bool {
	now := clickClock()
	lastAt, lastLayout, lastActed := m.lastClickAt, m.lastClickLayout, m.lastClickActed
	m.lastClickAt, m.lastClickLayout, m.lastClickActed = now, layout, false
	if !lastAt.IsZero() && now.Sub(lastAt) < clickSettle && (lastActed || lastLayout != layout) {
		m.lastClickActed = lastActed
		return false
	}
	return true
}

func (m *Model) clickPipeline(x, y int) tea.Cmd {
	if m.pipe.whole.id != "" {
		return nil
	}
	x, y = x-ui.PageBodyX, y-ui.PageBodyY
	hit := m.pipe.hit
	if !m.clickSettled(hit.layout()) {
		return nil
	}
	var key tea.KeyMsg
	aim := pipeClick{aimed: true}
	switch {
	case m.pipe.doneOpen:
		if x < 0 || y < 0 || y >= len(hit.done) || hit.done[y] < 0 {
			return nil
		}
		key, aim.row = runeKey("j"), hit.done[y]
	case hit.page != nil:
		id, on := hit.page.BoxAt(x, y)
		if team, _, _, ok := m.pipelineTeam(); !on || !ok || team.Index(id) < 0 {
			return nil
		}
		if id == m.pipe.box && m.pipe.left == "" {
			m.lastClickActed = true
			return sendKey(tea.KeyMsg{Type: tea.KeyEnter})
		}
		key, aim.box = runeKey("j"), id
	default:
		return nil
	}
	m.pipe.click = aim
	_, cmd := m.routeKey(key)
	m.pipe.click = pipeClick{}
	return tea.Batch(cmd, m.agentsAfterKey(), m.treeAfterKey())
}

func (m *Model) listScreen() ([]oneLine, ui.OneScreen) {
	lines := m.oneLines()
	rows := make([]ui.OneRow, len(lines))
	needs := m.oneNeedsCount()
	for i, l := range lines {
		rows[i] = l.row
	}
	return lines, ui.OneScreen{
		Rows: rows, ListWidth: m.oneListOuter(), Width: m.width, Height: m.height,
		Bottom: m.oneBottom(needs), Float: m.floatRows, HideSummaries: m.keys.Settings.HideSummaries,
		ListTop: m.oneListTop(), ListPlace: m.motion.onePlace,
	}
}

func listLayout(lines []oneLine, s ui.OneScreen, height int) string {
	var b strings.Builder
	for y := range height {
		if at := ui.OneScreenRowAt(s, 1, y); at >= 0 {
			b.WriteString(lines[at].key)
			if lines[at].pinned {
				b.WriteString("^")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}
