package app

import (
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	closeTurnWait  = 30 * time.Minute
	closeSaidStays = 20 * time.Second
)

const (
	closeWaitsWorking = "working"
	closeWaitsList    = "Claude Code's list of agents can't be read"
	closeWaitsScreen  = "its screen was not read"
	closeWaitsWindow  = "another window's close"
)

type closeTurn struct {
	name, why string
	until     time.Time
}

func (m *Model) closeTurnOver(it *closeItem) bool {
	return !it.turnAt.IsZero() && m.oneNow().Sub(it.turnAt) >= closeTurnWait
}

func (m *Model) closeTurnHold(it *closeItem, why string) tea.Cmd {
	var timer tea.Cmd
	if it.turnAt.IsZero() {
		it.turnAt = m.oneNow()
		timer = closeTimer(closeTurnWait+time.Second, closeTimeoutMsg{token: it.ownToken, gen: -1})
	}
	b := m.closeAll
	b.turns = append(b.turns, closeTurn{name: it.name, why: why, until: it.turnAt.Add(closeTurnWait)})
	return timer
}

func (m *Model) closeTurnWhy(it *closeItem) string {
	switch {
	case m.closeItemWaitsForList(it):
		return closeWaitsList
	case m.closeItemWaitsForScreen(it):
		return closeWaitsScreen
	case it.worksAt != closeWorker{} && it.worksAt == m.closeWorkerOf(it.key) && m.keeper().lostHow(it.token) == lostNone,
		m.oneNow().Before(it.againAt):
		return closeWaitsWorking
	}
	return ""
}

type closeWorker struct {
	session, pane, conversation, started string
	pid                                  int
}

func (m *Model) closeWorkerOf(key string) closeWorker {
	for _, r := range m.agents.RestartRows() {
		if r.Key == key && r.State == "working" {
			return closeWorker{r.TmuxName, r.Pane, r.SessionID, r.ProcStart, r.PID}
		}
	}
	return closeWorker{}
}

func (m *Model) closeTurnAgain(r *closeState) bool {
	it := m.closeItemOf(r)
	if it == nil || m.closeTurnOver(it) {
		return false
	}
	if r.cancel != nil {
		r.cancel()
	}
	it.token, it.claimUntil, it.againAt = r.token, r.claimUntil, m.oneNow().Add(closeTypeRetry)
	it.run = nil
	return true
}

func closeTurnMinutes() string {
	return common.Plural(int(closeTurnWait.Minutes()), "minute")
}

func (b *closeBatch) turnsWords() string {
	if len(b.turns) == 0 {
		return ""
	}
	var whys []string
	names := map[string][]string{}
	var until time.Time
	for _, t := range b.turns {
		if names[t.why] == nil {
			whys = append(whys, t.why)
		}
		names[t.why] = append(names[t.why], t.name)
		if t.until.After(until) {
			until = t.until
		}
	}
	var parts []string
	for _, why := range whys {
		parts = append(parts, strings.Join(names[why], ", ")+" ("+why+")")
	}
	return "waits for " + strings.Join(parts, ", ") + " until " + until.Local().Format("15:04") + " at most"
}

func closeWhyInner(why string) string {
	if inner, ok := strings.CutPrefix(why, "Arbor typed nothing into it ("); ok {
		if end := strings.LastIndex(inner, "); "); end >= 0 {
			return inner[:end]
		}
	}
	return why
}

func closeWhyShort(why string) string {
	why, _ = closeRemedy(closeWhyInner(why))
	short, _, _ := strings.Cut(closeOutsideQuotes(why), "; ")
	return why[:len(short)]
}

func closeAtWorkErr(err error) bool {
	if err == nil || errors.Is(err, tmuxdesk.ErrPasteTried) || errors.Is(err, tmuxdesk.ErrScreenChanged) {
		return false
	}
	for _, why := range []string{tmuxdesk.WorkingWhy, tmuxdesk.OpenCodeWorkingWhy, tmuxdesk.GrokWorkingWhy} {
		if strings.HasPrefix(err.Error(), why) {
			return true
		}
	}
	return false
}

type closeSaid struct {
	line    string
	until   time.Time
	leftOut string
	onHome  bool

	projectID, project, head string
	closed                   []string
	left, bare               []closeLeft
	leftPage, barePage       closePage
}

func (m *Model) closeSay(line, leftOut string) {
	m.notice = line
	m.home.closeSaid = closeSaid{line: line, until: m.oneNow().Add(closeSaidStays), leftOut: leftOut}
}

func (m *Model) closeSaidOnKey() {
	s := &m.home.closeSaid
	if s.line == "" && s.leftOut == "" && len(s.bare) == 0 {
		return
	}
	read := s.onHome && m.one.overlay == ovHome
	if read && s.turnPage() {
		read, s.onHome = false, false
	}
	if m.oneNow().Before(s.until) {
		return
	}
	s.line = ""
	if read {
		s.leftOut, s.left, s.bare = "", nil, nil
	}
}

func (m *Model) closeSaidHome() []string {
	s := &m.home.closeSaid
	var lines []string
	width := ui.HomeNoteWidth(m.width) + 1
	switch saying := m.statusMessage() == s.line && s.line != ""; {
	case s.leftOut == "" && len(s.bare) == 0:
		return nil
	case !saying && s.leftOut != "":
		lines = s.leftPage.home("Not closed", s.project, s.leftOut, s.left, width)
		s.onHome = true
	case saying:
		s.leftPage.next = len(s.left)
		s.onHome = s.lineNamesAll()
	default:
		s.onHome = true
	}
	if len(s.bare) > 0 {
		head := "Started without an identity"
		lines = append(lines, s.barePage.home(head, s.project, closeHomeWords(head, s.project, s.bare), s.bare, width)...)
	}
	return lines
}
