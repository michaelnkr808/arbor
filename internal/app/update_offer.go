package app

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/selfupdate"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	updateRetry    = time.Hour
	updateStopWait = 5 * time.Second
	updateRecheck  = time.Second

	updateStopping = "Stopping the update"
	updateChanges  = "github.com/michaelnkr808/arbor/releases"
)

type updateState struct {
	src     *selfupdate.Updater
	found   selfupdate.Found
	next    time.Time
	tried   time.Time
	looking bool
	byHand  bool
	shown   string

	getting string
	cancel  context.CancelFunc
	done    chan struct{}
	keys    int

	ready  string
	later  bool
	waits  bool
	asks   bool
	why    string
	reopen bool
}

type updateLookedMsg struct {
	found  selfupdate.Found
	err    error
	byHand bool
	off    bool
}

type updateDoneMsg struct {
	version string
	found   selfupdate.Found
	err     error
	moved   error
}

func (m *Model) EnableUpdates(src *selfupdate.Updater) { m.home.update.src = src }

func (m *Model) Reopen() bool { return m.home.update.reopen }

func (m *Model) updateWanted() bool { return m.keys.State != nil && m.keys.Settings.UpdateLook() }

func (m *Model) updateDue() (time.Time, bool) {
	u := &m.home.update
	switch {
	case u.waits:
		return u.tried.Add(updateRecheck), true
	case u.src == nil || u.src.Off != "" || u.looking || u.getting != "" || u.ready != "":
		return time.Time{}, false
	case m.updateOffered() && !u.found.Told:
		return u.tried.Add(waitRewriteEvery), true
	}
	return u.next, m.updateWanted()
}

func (m *Model) updateTick(now time.Time) tea.Cmd {
	u := &m.home.update
	if u.src == nil || u.src.Off != "" {
		return nil
	}
	u.tried = now
	if u.waits {
		if u.keys != m.one.arrivals && m.updateOnHome() {
			u.keys = m.one.arrivals
			return nil
		}
		return m.updateWait(false)
	}
	told := m.updateTell()
	if u.looking || u.getting != "" || u.ready != "" || now.Before(u.next) || !m.updateWanted() {
		return told
	}
	return tea.Batch(told, m.updateLook(false))
}

func (m *Model) updateLook(byHand bool) tea.Cmd {
	u := &m.home.update
	u.looking = true
	src, path := *u.src, m.keys.SettingsPath
	return func() tea.Msg {
		off := false
		src.Allowed = func() bool {
			saved, err := keys.LoadSettings(path)
			off = err == nil && !saved.UpdateLook()
			return err == nil && !off
		}
		found, err := src.Look(context.Background(), byHand)
		return updateLookedMsg{found: found, err: err, byHand: byHand, off: off}
	}
}

func (m *Model) updateGot(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case updateLookedMsg:
		m.updateLooked(msg)
	case updateDoneMsg:
		return m.updateDone(msg)
	}
	return nil
}

func (m *Model) updateLooked(msg updateLookedMsg) {
	u := &m.home.update
	u.looking = false
	if msg.off {
		m.keys.Settings.UpdateLookOff = true
	}
	u.next = msg.found.Next
	if soonest := m.waitClock().Add(updateRetry); u.next.Before(soonest) {
		u.next = soonest
	}
	if u.getting != "" || u.ready != "" {
		return
	}
	u.found, u.byHand = msg.found, msg.byHand
	switch {
	case !msg.byHand:
	case errors.Is(msg.err, selfupdate.ErrNoRelease) && msg.found.Version == "":
		m.notice = "There is no Arbor release to update to yet"
	case errors.Is(msg.err, selfupdate.ErrNoRelease):
		m.notice = "GitHub names no release right now; Home still offers Arbor " + msg.found.Version + ", which it named before"
	case errors.Is(msg.err, selfupdate.ErrHeld):
		m.notice = "Another Arbor is looking for a new version or updating right now: try again in a moment"
	case msg.err != nil:
		m.notice = "GitHub did not say which Arbor is newest: check your connection, then try :update again"
	case msg.found.Version == "":
		m.notice = "Arbor " + u.src.Install.Version + " is the newest version"
	default:
		m.notice = ""
	}
}

func (m *Model) updateOffered() bool {
	u := &m.home.update
	return u.found.Version != "" && !u.found.Left && (u.byHand || m.updateWanted())
}

func updateFits(width int, long, short string) string {
	if ansi.StringWidth(long) > width {
		return short
	}
	return long
}

func (m *Model) updateNotes(width int) []string {
	u := &m.home.update
	if u.src == nil {
		return nil
	}
	switch {
	case u.getting != "":
		return []string{"Getting Arbor " + u.getting + ". Ctrl+C stops it"}
	case u.waits && !u.asks:
		return []string{updateFits(width, "Arbor "+u.ready+" is in place and reopens when this is through (n leaves that):", "Arbor "+u.ready+" reopens after this (n leaves it):"), ansi.Truncate(u.why, width, "…")}
	case u.ready != "" && !u.later:
		notes := []string{updateFits(width, "Arbor "+u.ready+" is in place. y reopens Arbor with it, n leaves that for later", "Arbor "+u.ready+" is in place. y reopen, n later")}
		if u.asks {
			notes = append(notes, ui.WrapText(ui.ShortPaths(u.why), max(1, width))...)
		}
		return notes
	case u.ready != "" || !m.updateOffered():
		return nil
	}
	out := "Arbor " + u.found.Version + " is out. "
	if u.src.Install.Kind == selfupdate.Download {
		if line := out + "y update, n skip. " + updateChanges; ansi.StringWidth(line) <= width {
			return []string{line}
		}
		return []string{out + "y update, n skip", "See " + updateChanges}
	}
	notes := []string{out + "n skip. " + updateChanges}
	if ansi.StringWidth(notes[0]) > width {
		notes = []string{out + "n skip", "See " + updateChanges}
	}
	if cmd := u.src.Install.Command(); cmd != "" {
		notes = append(notes, "To update: "+cmd)
	}
	return notes
}

func (m *Model) updateOnHome() bool {
	return m.one.overlay == ovHome && m.pageOpen() && !m.helpOpen && !m.switcherOpen() && !m.line.open()
}

func (m *Model) updateAsks() bool {
	return m.home.update.getting == "" && m.updateOnHome() && len(m.updateNotes(m.width)) > 0
}

func (m *Model) updateDrawn(lines []string) {
	u := &m.home.update
	u.shown = ""
	if notes := m.updateNotes(ui.HomeFootWidth(m.width) - 1); len(notes) > 0 {
		for _, l := range lines {
			if strings.TrimSpace(ansi.Strip(l)) == notes[0] {
				u.shown = notes[0]
			}
		}
	}
}

func (m *Model) updateNotSeen() bool {
	notes := m.updateNotes(ui.HomeFootWidth(m.width) - 1)
	if m.gate.open == m.gateID() && m.gate.drawn && m.oneNow().Sub(m.gate.shownAt) >= common.AnswerHold && m.home.update.shown == notes[0] {
		return false
	}
	m.notice = oneHoldNotice
	return true
}

func (m *Model) updateAnswer(yes bool) tea.Cmd {
	u := &m.home.update
	switch {
	case u.ready != "" && yes:
		u.waits = true
		return m.updateWait(true)
	case u.ready != "":
		u.later = true
		m.updateWaitEnds()
		m.notice = "Arbor " + u.ready + " runs the next time you open Arbor"
		return nil
	case !yes:
		u.found.Left = true
		m.notice = "Arbor " + u.found.Version + " is skipped; :update brings it back"
		src, version := u.src, u.found.Version
		return func() tea.Msg { _ = src.Leave(version); return nil }
	case u.src.Install.Kind != selfupdate.Download:
		m.notice = "Arbor can't replace this copy itself: update it the way you installed it, then quit Arbor and open it again"
		if cmd := u.src.Install.Command(); cmd != "" {
			m.notice = "Run this in a terminal, then quit Arbor and open it again: " + cmd
		}
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	src, version, done := u.src, u.found.Version, make(chan struct{})
	u.getting, u.cancel, u.done, u.keys = version, cancel, done, m.one.arrivals
	return func() tea.Msg {
		defer close(done)
		err := src.Update(ctx, version)
		return updateDoneMsg{version: version, found: src.Saved(), err: err, moved: src.Replaced()}
	}
}

func (m *Model) updateDone(msg updateDoneMsg) tea.Cmd {
	u := &m.home.update
	u.cancel()
	u.getting, u.cancel = "", nil
	if msg.err != nil {
		u.found = msg.found
		switch said := "Arbor was not updated: " + ui.OneLine(msg.err.Error()); {
		case msg.moved != nil:
			m.notice = "This window changed nothing: " + ui.OneLine(msg.moved.Error())
		case errors.Is(msg.err, selfupdate.ErrBusy):
			m.notice = said
		case errors.Is(msg.err, selfupdate.ErrStopped):
			m.notice = "Stopped. Arbor " + u.src.Install.Version + " stays as it was"
		default:
			m.notice = said + ". " + u.src.Install.Version + " stays as it was"
		}
		return nil
	}
	u.ready = msg.version
	if m.updateOnHome() && u.keys == m.one.arrivals {
		u.waits = true
		return m.updateWait(false)
	}
	if m.notice == updateStopping {
		m.notice = ""
	}
	if !m.updateOnHome() && m.notice == "" {
		m.notice = "Arbor " + u.ready + " is in place: " + homeOpenKey + ", then y, reopens Arbor with it"
	}
	return nil
}

func (m *Model) updateWait(yes bool) tea.Cmd {
	u := &m.home.update
	if m.quitAsk || !m.updateOnHome() {
		m.updateWaitEnds()
		return nil
	}
	u.keys = m.one.arrivals
	yes = yes && u.asks
	u.asks = false
	if u.why = m.owedNow(); u.why != "" {
		return nil
	}
	fresh := m.quitFile()
	if fresh {
		m.unsentLeave()
	}
	if u.why = strings.ReplaceAll(m.quitTextsWords(m.unsentTexts()), "if you quit", "if Arbor reopens"); u.why != "" && (fresh || !yes) {
		u.asks = true
		return nil
	}
	u.waits, u.reopen = false, true
	_, cmd := m.quit()
	return cmd
}

func (m *Model) updateWaitEnds() {
	u := &m.home.update
	if !m.quitAsk {
		m.quitUnfile()
	}
	u.waits, u.asks = false, false
}

func (m *Model) updateStop() bool {
	u := &m.home.update
	if u.getting == "" {
		return false
	}
	u.cancel()
	m.notice = updateStopping
	return true
}

func (m *Model) updateShutdown() {
	u := &m.home.update
	if u.getting == "" {
		return
	}
	u.cancel()
	select {
	case <-u.done:
	case <-time.After(updateStopWait):
	}
}

func (m *Model) updateTell() tea.Cmd {
	u := &m.home.update
	if !m.updateOffered() || u.found.Told || u.getting != "" || u.ready != "" {
		return nil
	}
	if !m.updateOnHome() {
		if m.notice != "" || m.takesText() || m.questionOpen() {
			return nil
		}
		m.notice = "Arbor " + u.found.Version + " is out: Home (" + homeOpenKey + ") offers it"
	}
	u.found.Told = true
	src, version := u.src, u.found.Version
	return func() tea.Msg { _ = src.Told(version); return nil }
}

func (m *Model) updateCommand() tea.Cmd {
	u := &m.home.update
	switch {
	case u.src == nil || u.src.Install.Kind == selfupdate.Source:
		m.notice = "This Arbor was built from source, not from a release: pull the newest code and build it again"
		return nil
	case u.src.Off != "":
		m.notice = ui.OneLine(u.src.Off)
		return nil
	}
	u.later = false
	cmd := m.openOverlay(ovHome)
	if u.getting != "" || u.ready != "" {
		return cmd
	}
	m.notice = "Asking GitHub for the newest Arbor"
	return tea.Batch(cmd, m.updateLook(true))
}
