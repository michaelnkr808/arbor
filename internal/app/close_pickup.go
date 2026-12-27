package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type closePick int

const (
	pickNone closePick = iota
	pickStop
	pickWait
	pickStale
)

func (p closePick) pickUp() bool { return p == pickStop || p == pickWait }

var closeReadCap int64 = 32 << 20

var (
	closeCutEvery = time.Minute
	closeCutKeep  = 7 * 24 * time.Hour
)

type closeCutMsg struct {
	notices []closeCutNotice
	tell    string
}

type closeCutNotice struct {
	key, project, text string
	drop               bool
}

var closeCutTellFor = 2 * time.Minute

type closeCutRow struct {
	session string
	nodeRow bool
}

func (m *Model) closeOwnTokens(extra string) map[string]bool {
	own := map[string]bool{}
	if extra != "" {
		own[extra] = true
	}
	for _, r := range m.closeRuns() {
		if r.token != "" {
			own[r.token] = true
		}
	}
	if b := m.closeAll; b != nil {
		for _, it := range b.items {
			if it.token != "" {
				own[it.token] = true
			}
		}
	}
	return own
}

func closeEntryCut(e workspace.CloseJournalEntry, key string, claims map[string]workspace.CloseClaim, own map[string]bool) bool {
	if own[e.Token] {
		return false
	}
	c, held := claims[key]
	return !held || (c.Token != e.Token && own[c.Token])
}

func closePickOf(e workspace.CloseJournalEntry, session string) (closePick, int64) {
	if e.OldID == "" || e.OldID != session || e.Transcript == "" {
		return pickNone, 0
	}
	at, ok := closeLineAfter(e.Transcript, e.Offset)
	if !ok {
		return pickNone, 0
	}
	switch done, stale := closeDoneAfter(e.Transcript, at); {
	case stale:
		return pickStale, at
	case done:
		return pickStop, at
	}
	return pickWait, at
}

func closeDoneAfter(path string, at int64) (done, stale bool) {
	f, err := os.Open(path)
	if err != nil {
		return false, false
	}
	defer f.Close()
	if _, err := f.Seek(at, io.SeekStart); err != nil {
		return false, false
	}
	lim := &io.LimitedReader{R: f, N: closeReadCap}
	rd := bufio.NewReader(lim)
	summary := false
	for {
		line, err := rd.ReadBytes('\n')
		if lim.N <= 0 && err != nil {
			return false, true
		}
		switch {
		case len(strings.TrimSpace(string(line))) == 0:
		case done:
			if closeTurnLine(line) {
				return true, true
			}
		default:
			if t, ok := assistantText(line); ok {
				summary = summary || closeSummary(t)
				done = summary && !asksQuestion(t)
			}
		}
		if err != nil {
			return done, false
		}
	}
}

func closeTurnLine(line []byte) bool {
	var entry struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(line, &entry) != nil {
		return true
	}
	return entry.Type == "user" || entry.Type == "assistant" || entry.Type == "response_item"
}

func closeLineAfter(path string, offset int64) (int64, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return 0, false
	}
	rd := bufio.NewReader(&io.LimitedReader{R: f, N: closeReadCap})
	at := offset
	for {
		line, err := rd.ReadBytes('\n')
		at += int64(len(line))
		if len(line) > 0 && line[len(line)-1] == '\n' && closeCommandLine(line) {
			return at, true
		}
		if err != nil {
			return 0, false
		}
	}
}

func closeCommandLine(line []byte) bool {
	if !strings.Contains(string(line), CloseText) && !strings.Contains(string(line), closeWrapUpOpening) {
		return false
	}
	if role, text, ok := codexItem(line); ok {
		return role == "user" && strings.Contains(text, closeWrapUpOpening)
	}
	var entry struct {
		Type    string `json:"type"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &entry) != nil || entry.Type != "user" {
		return false
	}
	var texts []string
	var s string
	if json.Unmarshal(entry.Message.Content, &s) == nil {
		texts = append(texts, s)
	} else {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(entry.Message.Content, &parts) != nil {
			return false
		}
		for _, p := range parts {
			if p.Type == "text" {
				texts = append(texts, p.Text)
			}
		}
	}
	for _, t := range texts {
		if strings.TrimSpace(t) == CloseText || strings.Contains(t, "<command-name>"+CloseText+"</command-name>") || strings.Contains(t, closeWrapUpOpening) {
			return true
		}
	}
	return false
}

type closeJournalErr struct{ err error }

func (e closeJournalErr) Error() string {
	return "Arbor's notes of its closes can't be read (" + common.CleanLine(e.err.Error(), 80) + "), so it can't tell whether /close went in before; Arbor types nothing until " + workspace.CloseJournalFile + " in its home is fixed or removed"
}

func (m *Model) closePickFor(key, session, token string) (closePick, int64, workspace.CloseJournalEntry, error) {
	if m.ws == nil || !m.ws.HasCloseJournal() {
		return pickNone, 0, workspace.CloseJournalEntry{}, nil
	}
	all, err := m.ws.CloseJournal()
	if err != nil {
		return pickNone, 0, workspace.CloseJournalEntry{}, closeJournalErr{err}
	}
	e, ok := all[key]
	if !ok {
		return pickNone, 0, workspace.CloseJournalEntry{}, nil
	}
	claims, err := m.ws.CloseClaims(time.Now())
	if err != nil || !closeEntryCut(e, key, claims, m.closeOwnTokens(token)) {
		return pickNone, 0, workspace.CloseJournalEntry{}, nil
	}
	pick, at := closePickOf(e, session)
	return pick, at, e, nil
}

func closeTypeGuard(ws *workspace.Workspace, key, token, session string) error {
	all, err := ws.CloseJournal()
	if err != nil {
		return closeJournalErr{err}
	}
	e, ok := all[key]
	if !ok || e.Token == token || e.OldID == "" || e.OldID != session {
		return nil
	}
	pick, _ := closePickOf(e, session)
	if pick.pickUp() {
		return closeRanError{closeRitualOf(e)}
	}
	if pick == pickNone && e.MaybeSent {
		return closeMaybeError{closeRitualOf(e)}
	}
	return nil
}

func closePickStill(ws *workspace.Workspace, key, session string, was workspace.CloseJournalEntry, want closePick) error {
	all, err := ws.CloseJournal()
	if err != nil {
		return closeJournalErr{err}
	}
	e, ok := all[key]
	if !ok || e.Token != was.Token {
		return errCloseChanged
	}
	if pick, _ := closePickOf(e, session); !pick.pickUp() || (want == pickStop && pick != pickStop) {
		return errCloseChanged
	}
	return nil
}

var (
	errCloseMaybe   error = closeMaybeError{closeRitual{text: CloseText, command: true}}
	errCloseChanged       = errors.New("it changed since the question, so nothing was typed or stopped: :close it again to see where it stands")
)

type closeMaybeError struct{ c closeRitual }

func (e closeMaybeError) Error() string {
	if !e.c.command {
		return closeWrapUpName + " may have been typed into it before, and its conversation does not show it, so Arbor types nothing: look at its pane"
	}
	return "/close may have been typed into it before, and its conversation does not show it, so Arbor types nothing: look at its pane, and type /close there yourself for :close to pick it up"
}

func (e closeMaybeError) Is(target error) bool { return target == errCloseMaybe }

type closeForgotMsg struct {
	project, name, what string
	why                 string
	dropped             bool
	err                 error
}

var closeReadyLook = func(m *Model) func(context.Context, autopilot.Target) error {
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.ready
}

func (m *Model) closeForget(r *closeState) tea.Cmd {
	msg := closeForgotMsg{project: r.projectID, name: r.shown(), what: r.ritual.shown()}
	why := m.closeChangedWhy(r)
	if rr, ok := m.closeRow(r); why == "" && ok && (rr.State != "idle" || rr.LiveWorkers > 0) {
		why = "it is not idle"
	}
	look := closeLookFor(m, r.ritual)
	if why == "" && look == nil {
		why = "tmux can't be used from this window, so Arbor can't look at its pane"
	}
	ws, key, token, session, target := m.ws, r.claimKey, r.pickEntry.Token, r.oldID, r.target
	release := m.closeClear(r)
	if why != "" {
		msg.why = why
		return closeCmds(release, m.closeForgot(msg))
	}
	forget := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := look(ctx, target); err != nil {
			msg.why = err.Error()
			return msg
		}
		msg.err = ws.ChangeCloseJournal(func(all map[string]workspace.CloseJournalEntry) error {
			e, ok := all[key]
			if !ok || e.Token != token || !e.MaybeSent || e.OldID != session {
				return nil
			}
			if pick, _ := closePickOf(e, session); pick == pickNone {
				delete(all, key)
				msg.dropped = true
			}
			return nil
		})
		return msg
	}
	return closeCmds(release, forget)
}

func (m *Model) closeForgot(msg closeForgotMsg) tea.Cmd {
	why := msg.why
	switch {
	case why != "":
	case msg.err != nil:
		why = "its notes of its closes can't be changed: " + msg.err.Error()
	case !msg.dropped:
		why = "its note changed meanwhile, or its conversation shows it now; :close it again to see where it stands"
	}
	project := m.nameOfProject(msg.project)
	if why != "" {
		why = common.CleanLine(why, 160)
		_ = m.logEventIn(project, "Close of "+common.Quoted(msg.name)+": kept the note that "+msg.what+" may have been typed ("+why+")")
		m.notice = "Not forgotten: " + msg.name + ": Arbor keeps its note that " + msg.what + " may have been typed into it (" + why + "); nothing was typed"
		return nil
	}
	_ = m.logEventIn(project, "Close of "+common.Quoted(msg.name)+": you said "+msg.what+" was not sent; Arbor forgot that it may have been")
	m.notice = msg.name + ": forgot that " + msg.what + " may have been sent. :close it again to close it"
	return nil
}

func (m *Model) closeChangedWhy(r *closeState) string {
	rr, ok := m.closeRow(r)
	if !ok {
		return "it is not on the list any more"
	}
	var cur agentops.RestartRow
	m.keysLook(r.projectID, func() {
		cur = m.tv.CurrentProcess(agentops.RestartRow(rr))
		if r.ritual.codex {
			_, cur.SessionID, _ = m.tv.RowConversation(rr.Key)
		}
	})
	switch {
	case cur.SessionID != r.oldID:
		return "its conversation is another one now"
	case cur.Pane != r.askPane || (r.pid != 0 && cur.PID != r.pid) || cur.ProcStart != r.procStart:
		return "it runs in another pane or process now"
	}
	if !r.pick.pickUp() {
		return ""
	}
	if claims, err := m.ws.CloseClaims(time.Now()); err == nil {
		if c, held := claims[r.claimKey]; held && c.Token != r.token {
			return ""
		}
	}
	pick, _, e, err := m.closePickFor(r.claimKey, cur.SessionID, r.token)
	if err != nil {
		return err.Error()
	}
	if e.Token != r.pickEntry.Token {
		return "the close cut short before is not where it was"
	}
	if !pick.pickUp() || (r.pick == pickStop && pick != pickStop) {
		return "it has worked since " + r.ritual.its() + " finished"
	}
	return ""
}

func (m *Model) closePickedUp(r *closeState) tea.Cmd {
	now := m.oneNow()
	r.offset, r.readSize, r.prose, r.cancel = r.pickOffset, -1, false, nil
	r.phase, r.seen, r.ownerSince = closeWaiting, true, time.Time{}
	r.startBy, r.until, r.lastSeen = now, now.Add(closeWait), now
	r.gen++
	if r.pick == pickStop {
		if pick, _ := closePickOf(workspace.CloseJournalEntry{OldID: r.oldID, Transcript: r.transcript, Offset: r.pickEntry.Offset}, r.oldID); pick != pickStop {
			name := r.shown()
			release := m.closeClear(r)
			m.notice = "Not closed: " + name + " changed since the question (it has worked since " + r.ritual.its() + " finished); nothing was typed or stopped: :close it again to see where it stands"
			return release
		}
		_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" picked up after Arbor quit: "+r.ritual.its()+" had finished, so it was not typed again")
		if !m.closeUnread(r) {
			return m.closeStopNow(r)
		}
		return closeTimer(closeWait, closeTimeoutMsg{token: r.token, gen: r.gen})
	}
	_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" picked up after Arbor quit: waiting for "+r.ritual.its()+", not typed again")
	m.notice = "Picked up the close of " + r.shown() + ": Arbor waits for " + r.ritual.its() + ", then starts it again as a new conversation (" + m.closeWayOut("cancels") + ")"
	r.said = m.notice
	return closeTimer(closeWait, closeTimeoutMsg{token: r.token, gen: r.gen})
}

func (m *Model) closeJournalKeep(r *closeState) bool {
	return r.maybeSent || (r.pick.pickUp() && !r.started)
}

func (m *Model) closeCutLook() tea.Cmd {
	if m.ws == nil || !m.ws.HasCloseJournal() {
		return nil
	}
	k := m.keeper()
	now := m.oneNow()
	k.mu.Lock()
	due := k.cutAt.IsZero() || now.Sub(k.cutAt) >= closeCutEvery
	if due {
		k.cutAt = now
	}
	k.mu.Unlock()
	if !due {
		return nil
	}
	rows := map[string]closeCutRow{}
	for _, rr := range m.agents.RestartRows() {
		key := workspace.CloseKey(rr.ProjectID, agentSeriesName(rr, m.askedNameOf(rr)))
		if _, seen := rows[key]; !seen || !rr.NodeRow {
			session := rr.SessionID
			if k := programs.ByRuntime(rr.Runtime); !rr.NodeRow && closesByWrapUp(k) {
				session = m.tv.RowConversationKnown(rr.Key)
			}
			rows[key] = closeCutRow{session: session, nodeRow: rr.NodeRow}
		}
	}
	own := m.closeOwnTokens("")
	ws, tell := m.ws, newCloseToken()
	return func() tea.Msg {
		out := closeCutMsg{tell: tell}
		var said []closeCutNotice
		err := ws.ChangeCloseJournal(func(all map[string]workspace.CloseJournalEntry) error {
			claims, err := ws.CloseClaims(time.Now())
			if err != nil {
				return err
			}
			for key, e := range all {
				if !e.At.IsZero() && time.Since(e.At) > closeCutKeep {
					closeNoteDrop(ws, all, key)
					continue
				}
				if e.Told || (e.TellToken != "" && e.TellUntil.After(time.Now())) || !closeEntryCut(e, key, claims, own) {
					continue
				}
				row, listed := rows[key]
				if !listed {
					continue
				}
				shown := e.Label
				if shown == "" {
					shown = e.Name
				}
				head := "The close of " + shown + " was cut short when Arbor quit"
				text, drop := "", false
				switch {
				case e.NewID != "" && row.session == e.NewID:
					text = head + ": it runs as a new conversation now"
					if e.Lead {
						text += ", but its first message was not typed: " + closeBriefHint(ws.BriefPath(e.Project))
					}
					drop = true
				case row.nodeRow:
					if e.Stage != workspace.CloseStopping && e.Stage != workspace.CloseStarting {
						continue
					}
					text = head + ": Arbor had stopped it, and it was not started again"
				case row.session != e.OldID || e.OldID == "":
					closeNoteDrop(ws, all, key)
					continue
				default:
					its := closeRitualOf(e).its()
					switch pick, _ := closePickOf(e, row.session); pick {
					case pickStop:
						text = head + ": " + its + " finished. :close " + shown + " picks it up"
					case pickWait:
						text = head + ": " + its + " was still running. :close " + shown + " picks it up"
					case pickStale:
						text = head + ": " + its + " finished, but it has worked since. :close " + shown + " closes it again from the start"
					case pickNone:
						text = head + " before " + its + " ran. :close " + shown + " closes it from the start"
					}
				}
				e.TellToken, e.TellUntil = tell, time.Now().Add(closeCutTellFor)
				all[key] = e
				said = append(said, closeCutNotice{key: key, project: e.Project, text: text, drop: drop})
			}
			return nil
		})
		if err == nil {
			out.notices = said
		}
		return out
	}
}

func closeNoteDrop(ws *workspace.Workspace, all map[string]workspace.CloseJournalEntry, key string) {
	if ws.ReleaseClose(key, all[key].Token, time.Now()) == nil {
		delete(all, key)
	}
}

func (m *Model) closeCutTake(msg closeCutMsg) tea.Cmd {
	if len(msg.notices) == 0 {
		return nil
	}
	var texts []string
	for _, n := range msg.notices {
		_ = m.logEventIn(m.nameOfProject(n.project), n.text)
		texts = append(texts, n.text)
	}
	m.AddNotice(strings.Join(texts, "; "))
	ws, notices, tell := m.ws, msg.notices, msg.tell
	return func() tea.Msg {
		_ = ws.ChangeCloseJournal(func(all map[string]workspace.CloseJournalEntry) error {
			for _, n := range notices {
				e, ok := all[n.key]
				if !ok || e.TellToken != tell {
					continue
				}
				e.Told = true
				all[n.key] = e
				if n.drop {
					closeNoteDrop(ws, all, n.key)
				}
			}
			return nil
		})
		return nil
	}
}
