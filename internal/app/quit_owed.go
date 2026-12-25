package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const quitHoldWait = 3 * time.Second

type quitText struct {
	to, text string
	notes    int
	changed  bool
}

func (m *Model) unsentTexts() (texts []quitText, going map[quitText]bool) {
	all := m.agents.UnsentTexts(true)
	s := &m.remote
	there := func(d remoteDraft) string { return d.name + " on " + common.CleanLine(d.who.machine, 30) }
	writing := s.mode == remoteReply && strings.TrimSpace(s.area().Value()) != ""
	for _, d := range s.drafts {
		again := s.sending != nil && d.who.same(s.sending.who)
		if !again && (!writing || !s.back || !d.who.same(s.who)) {
			all = append(all, agentsview.UnsentText{To: there(d), Text: d.text})
		}
	}
	if s.sending != nil {
		all = append(all, agentsview.UnsentText{To: there(*s.sending), Text: s.sending.text, Going: true})
	}
	if writing {
		all = append(all, agentsview.UnsentText{To: there(remoteDraft{who: s.who, name: s.name}), Text: s.area().Value()})
	}
	going = map[quitText]bool{}
	seen := map[quitText]bool{}
	for _, t := range all {
		if t.Project != "" {
			t.To = "the agents of " + common.CleanLine(m.nameOfProject(t.Project), 40)
		}
		k := quitText{to: t.To, text: t.Text, notes: t.Notes, changed: t.Changed}
		going[k] = going[k] || t.Going
		if !seen[k] {
			seen[k] = true
			texts = append(texts, k)
		}
	}
	return texts, going
}

func (m *Model) unsentSplit() (messages, notes []quitText, going map[quitText]bool) {
	texts, going := m.unsentTexts()
	for _, t := range texts {
		if t.notes > 0 {
			notes = append(notes, t)
		} else {
			messages = append(messages, t)
		}
	}
	return messages, notes, going
}

func (m *Model) quitFile() (fresh bool) {
	if m.ws == nil || m.quitFiledLast {
		return false
	}
	m.agents.SettleHolds(quitHoldWait)
	texts, _ := m.unsentTexts()
	was := m.quitFiled
	m.quitFiled, m.quitWhy = map[quitText]string{}, map[quitText]string{}
	for _, t := range texts {
		path, had := was[t]
		fresh = fresh || !had
		if path == "" {
			var err error
			if path, err = m.ws.KeepUndelivered(workspace.NewHeldID(), "you", t.to, t.text, m.oneNow()); err != nil {
				path, m.quitWhy[t] = "", whyNot(err)
			}
		}
		m.quitFiled[t] = path
		delete(was, t)
	}
	for _, path := range was {
		if path != "" {
			_ = os.Remove(path)
		}
	}
	return fresh
}

func (m *Model) quitUnfile() {
	if m.quitFiledLast {
		return
	}
	for _, path := range m.quitFiled {
		if path != "" {
			_ = os.Remove(path)
		}
	}
	m.quitFiled = nil
}

func (m *Model) quitTextWhat(t quitText, going bool) string {
	switch {
	case t.notes == 1:
		return "Your diff note for " + t.to + " is not sent"
	case t.notes > 1:
		return "Your " + common.Plural(t.notes, "diff note") + " for " + t.to + " are not sent"
	case t.changed:
		return "Your change to the message held for " + t.to + " is not saved (the one held before stays as it was)"
	case going:
		return "Your message to " + t.to + " is still on its way"
	}
	return "Your message to " + t.to + " is not sent"
}

func (m *Model) quitTextLine(t quitText, going bool) string {
	s, its := m.quitTextWhat(t, going), "its"
	if t.notes > 1 {
		its = "their"
	}
	if path := m.quitFiled[t]; path != "" {
		return s + "; " + its + " text is in " + path
	}
	return s + " and " + its + " text is lost if you quit"
}

func (m *Model) quitTextsWords(texts []quitText, going map[quitText]bool) string {
	switch len(texts) {
	case 0:
		return ""
	case 1:
		return m.quitTextLine(texts[0], going[texts[0]]) + "."
	default:
		dir, lost, way, what := "", 0, false, "message"
		var to []string
		for _, t := range texts {
			to = append(to, t.to)
			way = way || going[t]
			if t.notes > 0 {
				what = "text"
			}
			if path := m.quitFiled[t]; path == "" {
				lost++
			} else {
				dir = filepath.Dir(path)
			}
		}
		to = eachOnce(to)
		names := strings.Join(to[:min(2, len(to))], ", ")
		if n := len(to) - 2; n > 0 {
			names += " and " + strconv.Itoa(n) + " more"
		}
		s := common.Plural(len(texts), what) + " (to " + names + ") are not sent" + map[bool]string{true: " or still on their way"}[way]
		if dir != "" {
			s += "; their texts are in " + dir
		}
		if lost > 0 {
			gone := "the text of " + common.Plural(lost, "message") + " is"
			if what == "text" {
				gone = "the text for " + strconv.Itoa(lost) + " of them is"
			}
			s += "; " + gone + " lost if you quit"
		}
		return s + "."
	}
}

func (m *Model) quitOwedWords() string {
	var said []string
	messages, _, going := m.unsentSplit()
	if s := m.quitTextsWords(messages, going); s != "" {
		said = append(said, s)
	}
	switch names := m.ownRunnerOf().shells(); len(names) {
	case 0:
	case 1:
		said = append(said, "Your command "+names[0]+" is still running and ends if you quit.")
	default:
		said = append(said, strconv.Itoa(len(names))+" of your commands are still running and end if you quit.")
	}
	if s := m.askedElsewhere(); s != "" {
		said = append(said, s+"; you won't hear it if you quit.")
	}
	return strings.Join(said, " ")
}

func (m *Model) askedElsewhere() string {
	s := &m.remote
	where := common.CleanLine(s.machine, 30)
	switch {
	case s.busy && s.busyAct == machines.ActStart:
		return where + " has not said yet whether the agent you asked for started"
	case s.busy && s.busyAct == machines.ActClose:
		return where + " has not said yet whether " + s.name + " is closed"
	}
	return ""
}

func (m *Model) quitTextsShutdown() {
	if m.quitFiledLast || m.ws == nil {
		return
	}
	m.quitFile()
	m.quitFiledLast = true
	texts, going := m.unsentTexts()
	var said []string
	var left []workspace.UnsentLeft
	for _, t := range texts {
		line := ui.OneLine(strings.Replace(m.quitTextLine(t, going[t]), "text is lost if you quit", "text is lost", 1))
		logged := line
		if why := m.quitWhy[t]; why != "" {
			logged += ": it could not be written to a file (" + why + ")"
		}
		_ = m.logEvent("Arbor quit. " + logged)
		said = append(said, line)
		left = append(left, m.unsentLeftOf(t, going[t]))
	}
	m.quitTextsWarn = strings.Join(said, "\n")
	if m.startNotice != "" && !m.startShown {
		left = append(m.unsentLeft, left...)
	}
	m.unsentWrite(left)
}

func (m *Model) unsentLeftOf(t quitText, going bool) workspace.UnsentLeft {
	l := workspace.UnsentLeft{To: t.to, Going: going, At: m.oneNow().UTC()}
	if path := m.quitFiled[t]; path != "" {
		l.File = filepath.Base(path)
	}
	return l
}

func (m *Model) unsentLeave() {
	texts, going := m.unsentTexts()
	var left []workspace.UnsentLeft
	for _, t := range texts {
		if l := m.unsentLeftOf(t, going[t]); l.File != "" {
			left = append(left, l)
		}
	}
	m.unsentWrite(left)
}

func (m *Model) unsentWrite(left []workspace.UnsentLeft) {
	if err := m.ws.LeaveUnsent(left); err != nil {
		_ = m.logEvent("The next start can't say where unsent text is: " + common.CleanLine(err.Error(), 200))
	}
}

func (m *Model) QuitNote() string { return m.quitTextsWarn }

func (m *Model) unsentStart() {
	if m.ws == nil {
		return
	}
	m.unsentLeft = m.ws.TakeUnsent()
	if later := m.startNotice; later != "" && len(m.unsentLeft) > 0 {
		m.startNotice = ""
		defer m.AddNotice(later)
	}
	var filed []workspace.UnsentLeft
	var lost, to []string
	maybe := false
	for _, l := range m.unsentLeft {
		who := common.CleanLine(l.To, common.MaxTitleRunes)
		if l.File == "" {
			lost = append(lost, who)
			continue
		}
		filed, to, maybe = append(filed, l), append(to, who), maybe || l.Going
	}
	hadnt := map[bool]string{true: "that may not have been sent", false: "you hadn't sent"}[maybe]
	switch len(filed) {
	case 0:
	case 1:
		m.AddNotice("Text " + hadnt + " (to " + to[0] + ") is in " + m.wholePath(m.ws.UndeliveredPath(filed[0].File)))
	default:
		m.AddNotice(common.Plural(len(filed), "text") + " " + hadnt + " (to " + fewNames(to) + ") are in " + m.wholePath(filepath.Dir(m.ws.UndeliveredPath(filed[0].File))))
	}
	if len(lost) > 0 {
		m.AddNotice("Text you hadn't sent (to " + fewNames(lost) + ") was lost when Arbor quit: it could not be written to a file")
	}
}

func eachOnce(names []string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func fewNames(names []string) string {
	names = eachOnce(names)
	if len(names) <= 3 {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:2], ", ") + " and " + strconv.Itoa(len(names)-2) + " more"
}

func (m *Model) wholePath(path string) string {
	if short := common.DisplayPath(path, m.userHome); short != path {
		return short
	}
	return strconv.Quote(path)
}

func (m *Model) quitRows() int {
	switch {
	case m.height < 8:
		return 1
	case m.height < 12 || m.notice != "":
		return 2
	case m.height < 16 || !m.quitAsk:
		return 3
	}
	return 5
}

func (m *Model) quitFitted(rows int) string {
	full := m.quitQuestion()
	fits := func(s string) bool {
		s = ui.ShortPaths(ui.OneLine(s))
		return ansi.StringWidth(" "+s) <= m.width || rows > 1 && len(ui.WrapText(s, max(1, m.width-2))) <= rows
	}
	if m.width == 0 || m.quitLostWords() == "" || fits(full) {
		return full
	}
	short := []string{"Something you typed or started is lost or ends if you quit. Quit anyway? y/n", "Not all is sent or done. Quit? y/n"}
	messages, notes, _ := m.unsentSplit()
	dir := m.quitDir(append(slices.Clone(messages), notes...))
	in := map[bool]string{true: "files", false: "a file"}[len(messages)+len(notes) > 1]
	kept := "messages"
	switch {
	case len(messages) == 0:
		kept = "diff notes"
	case len(notes) > 0:
		kept = "messages and diff notes"
	}
	rest := len(m.ownRunnerOf().shells()) > 0 || m.askedElsewhere() != "" || m.closesUnderWay() > 0 || m.pauseAllRunning()
	switch {
	case dir != "" && rest:
		short = []string{"Your unsent " + kept + " are kept in " + dir + "; what still runs is not. Quit anyway? y/n", "Your unsent text is kept in " + in + ", the rest is not. Quit? y/n", "Not all is kept. Quit? y/n"}
	case dir != "":
		short = []string{"Your unsent " + kept + " are kept in " + dir + ". Quit anyway? y/n", "Your unsent text is kept in " + in + ". Quit? y/n", "Unsent text is kept. Quit? y/n"}
	}
	for _, s := range short {
		if fits(s) {
			return s
		}
	}
	return "Quit? y/n"
}

func (m *Model) quitDir(texts []quitText) string {
	dir := ""
	for _, t := range texts {
		path := m.quitFiled[t]
		if path == "" {
			return ""
		}
		dir = filepath.Dir(path)
	}
	return dir
}

func whyNot(err error) string {
	var no syscall.Errno
	if errors.As(err, &no) {
		return no.Error()
	}
	return common.CleanLine(err.Error(), 200)
}
