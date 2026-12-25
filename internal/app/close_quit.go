package app

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// Quitting Arbor while closes are under way.
//
// The idea in plain words: a close needs this window to finish. Once
// /close was typed, only this window stops the agent and starts it again;
// quitting leaves the agent with its /close done and nobody to start it
// again. So q asks once before it quits, and also when diff notes or messages
// are not sent, a command of the person's own runs, or another computer has
// not answered yet (quit_owed.go). Whatever way Arbor quits (y to that
// question, Ctrl+C, :quit), this window's close claims are given back on
// the way out, so :close works again at once, from any window, on the
// agents it held. The next start tells which close was cut short.

// closesUnderWay is how many agents quitting would leave closed but never
// started again: each close past its question whose agent has not been
// started again yet (a lead waiting for its first message has been), and
// each agent of a project's close still waiting its turn.
func (m *Model) closesUnderWay() int {
	n := 0
	for _, r := range m.closeRuns() {
		if r.phase != closeConfirm && r.phase != closeGreeting {
			n++
		}
	}
	if b := m.closeAll; b != nil && !b.confirm {
		for _, it := range b.items {
			if !it.done && it.run == nil {
				n++
			}
		}
	}
	return n
}

// quitOrAsk is q (and :quit): it quits, or asks first while closes run
// or something would be lost.
func (m *Model) quitOrAsk() (tea.Model, tea.Cmd) {
	m.quitFile()
	notes := m.quitLostWords() != ""
	if m.closesUnderWay() == 0 && !m.pauseAllRunning() && !notes { // a project's pause asks too (pause_project.go)
		return m.quit()
	}
	m.quitAsk = true
	m.quitForNotes = m.closesUnderWay() == 0 && !m.pauseAllRunning()
	m.quitForPause = m.closesUnderWay() == 0 && !m.quitForNotes // what the question is about, once it is over too
	m.quitRun = m.pauseAll
	return m, nil
}

// quitQuestion is q's question on the bottom line (the count is the one of
// the moment: the closes may end while it is up).
func (m *Model) quitQuestion() string {
	notes := m.quitLostWords()
	if notes == "" {
		return m.quitCloseQuestion()
	}
	if m.closesUnderWay() == 0 && !m.pauseAllRunning() {
		return notes + " Quit anyway? y/n"
	}
	return notes + " " + m.quitCloseQuestion()
}

func (m *Model) quitLostWords() string {
	return strings.TrimSpace(m.quitNotesWords() + " " + m.quitOwedWords())
}

// quitNotesWords says that diff notes are not sent and where their text is, or
// that it is lost when it could not be filed; "" with no unsent notes.
func (m *Model) quitNotesWords() string {
	n, agents := m.agents.UnsentNotes()
	if n == 0 {
		return ""
	}
	s, its := common.Plural(n, "diff note")+" ("+common.Plural(agents, "agent")+") are not sent", "their"
	switch {
	case agents == 0:
		s, its = "The diff note you were writing is not sent", "its"
	case n == 1:
		s, its = "1 diff note (1 agent) is not sent", "its"
	}
	_, notes, _ := m.unsentSplit()
	path, lost := "", 0
	for _, t := range notes {
		if filed := m.quitFiled[t]; filed == "" {
			lost++
		} else {
			path = filed
		}
	}
	switch {
	case len(notes) == 0:
		return s + "."
	case path == "":
		return s + " and " + its + " text is lost if you quit."
	case len(notes) == 1:
		return s + "; " + its + " text is in " + path + "."
	}
	s += "; their texts are in " + filepath.Dir(path)
	if lost > 0 {
		s += "; the text for " + common.Plural(lost, "agent") + " is lost if you quit"
	}
	return s + "."
}

func (m *Model) quitCloseQuestion() string {
	switch n := m.closesUnderWay(); {
	case n == 0 && m.quitForNotes:
		return "Quit? y/n"
	case n == 0 && m.pauseAllRunning():
		return m.pauseQuitQuestion()
	case n == 0 && m.quitForPause && m.quitRun != nil:
		return m.quitRun.runName() + " is no longer under way. Quit? y/n"
	case n == 0 && m.quitForPause:
		return "The pause is no longer under way. Quit? y/n"
	case n == 0:
		return "No close is under way any more. Quit? y/n"
	case n == 1:
		return "1 close is under way; it will not be restarted if you quit. Quit anyway? y/n"
	default:
		return strconv.Itoa(n) + " closes are under way; they will not be restarted if you quit. Quit anyway? y/n"
	}
}

// quitAnswer takes the answer to q's question: y quits, any other key keeps
// Arbor running.
func (m *Model) quitAnswer(msg tea.KeyMsg) tea.Cmd {
	if msg.String() == "y" {
		if m.quitFile() {
			return nil
		}
		m.quitAsk = false
		_, cmd := m.quit()
		return cmd
	}
	m.quitAsk = false
	owed := m.quitOwedWords() != ""
	m.quitUnfile()
	m.notice = "Not quit; the closes go on"
	switch {
	case m.closesUnderWay() == 0 && !m.pauseAllRunning() && m.quitForNotes && owed:
		m.notice = "Not quit; nothing is lost"
	case m.closesUnderWay() == 0 && !m.pauseAllRunning() && m.quitForNotes:
		m.notice = "Not quit; your diff notes stay"
	case m.closesUnderWay() == 0 && m.pauseAllRunning() && m.pauseAll.resume:
		m.notice = "Not quit; bringing back " + m.pauseAll.project + " goes on"
	case m.closesUnderWay() == 0 && m.pauseAllRunning():
		m.notice = "Not quit; the pause goes on"
	case m.closesUnderWay() == 0 && m.quitForPause:
		m.notice = "Not quit" // the run ended while the question was up: nothing goes on
	}
	return nil
}

// closeHeld is a claim this window holds: what to give back on the way out.
type closeHeld struct{ key, token string }

// closeLetGo is what a quit gives back: the claims, and the project's close
// whose claims may still be in the writing (its claimMu).
type closeLetGo struct {
	claims []closeHeld
	batch  *closeBatch
}

// closeDropAll ends every close of this window where it stands, on the way
// out: each typing command is cancelled, and each close is cleared (as
// closeClear clears it), so a message or timer that arrives after this finds
// no close to act on (no /close is typed after the quit began), and a second
// quit has nothing left to give back. It returns the claims to give back.
func (m *Model) closeDropAll() closeLetGo {
	var out closeLetGo
	for _, r := range m.closeRuns() {
		if r.cancel != nil {
			r.cancel()
		}
		if r.token != "" {
			out.claims = append(out.claims, closeHeld{r.claimKey, r.token})
		}
		*r = closeState{}
	}
	if b := m.closeAll; b != nil {
		out.batch = b
		for _, it := range b.items {
			if it.token != "" {
				out.claims = append(out.claims, closeHeld{it.claimKey, it.token})
				it.token = ""
			}
		}
		m.closeAll = nil
	}
	return out
}

// giveBack gives the claims back (off the screen thread, or on the way out).
// patient: a quit waits for a busy claim file a little (releaseClaim); the
// last-chance give-back at shutdown tries each once.
func (l closeLetGo) giveBack(m *Model, patient bool) {
	m.keeper().shutdown() // no renewal comes after the give-back
	if b := l.batch; b != nil {
		b.claimMu.Lock() // a claim command still writing finishes first; one not started yet writes nothing
		b.quitting = true
		defer b.claimMu.Unlock()
	}
	began := time.Now()
	for _, c := range l.claims {
		if patient && time.Since(began) >= closeGiveBackBudget {
			break
		}
		if patient {
			_ = releaseClaim(m.ws, c.key, c.token)
		} else {
			_ = m.ws.ReleaseClose(c.key, c.token, time.Now())
		}
	}
}

// closeQuit runs on every quit through Arbor's own keys (q, :quit, Ctrl+C).
// Each close under way stops where it is (a /close already typed runs on in
// the agent, and nothing starts it again), each agent of a project's close
// still waiting its turn is let go, and the command it returns gives back
// every close claim of this window before the quit. The project's log says
// what was left.
func (m *Model) closeQuit() tea.Cmd {
	m.quitAsk = false
	m.pauseQuit() // a project's pause starts no more agents; the log says which (pause_project.go)
	for _, r := range m.closeRuns() {
		if r.phase != closeConfirm {
			_ = m.closeLog(r, "Arbor quit while closing "+common.Quoted(r.shown())+"; nothing starts it again ("+r.ritual.its()+" may have run)")
		}
	}
	if b := m.closeAll; b != nil && !b.confirm {
		var queued []string
		for _, it := range b.items {
			if !it.done && it.run == nil {
				queued = append(queued, it.name)
			}
		}
		if len(queued) > 0 {
			_ = m.logEventIn(m.nameOfProject(b.projectID), "Arbor quit during the close of "+common.Quoted(b.project)+"; not started: "+strings.Join(queued, ", "))
		}
	}
	l := m.closeDropAll()
	if len(l.claims) == 0 && l.batch == nil {
		return nil
	}
	return func() tea.Msg { l.giveBack(m, true); return nil }
}

// closeShutdown is the last chance on the way out (Shutdown runs on every
// way out of Arbor it can catch: a quit, SIGTERM, SIGHUP, an error, a
// recovered panic): every claim still held is given back, one quick try
// each. A quit through Arbor's keys gave them back already.
func (m *Model) closeShutdown() {
	m.closeDropAll().giveBack(m, false)
}

type quitQuestion bool

func (q quitQuestion) QuestionOpen() bool { return bool(q) }
