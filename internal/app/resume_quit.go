package app

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// This file is the way out of Arbor while a w resume is under way.
//
// The idea in plain words: a resume starts the agent first and writes its
// record ("running again") when the start answers, a few seconds later. A q
// in those seconds used to end Arbor before the answer came, leaving the
// agent running with a record that still said paused. So, like a pause
// (pauseShutdown), the way out waits for each resume under way, for a
// bounded time, and records its answer under the project's lock before
// Arbor goes. A resume whose start had not begun is dropped: nothing runs,
// and its record stays paused.

// startQuitWait is how long the way out waits, in all, for the resumes of
// one project still under way (a start takes a few seconds: tmux, claude,
// and the look that it kept running).
var startQuitWait = 20 * time.Second

// startsShutdown finishes and records every w resume under way, in each
// project that has one. What could not be finished or recorded is said on
// the way out and in the log (startQuitWarn), with what to do.
func (m *Model) startsShutdown() {
	if m.startsShutDown {
		return // Shutdown runs again: the waits are over, the warning stays (startQuitWarn)
	}
	m.startsShutDown = true
	var warns []string
	for _, s := range m.usableStores() {
		id := s.proj.ID
		var answers []tea.Msg
		var late []string
		m.keysLook(id, func() {
			if m.tv.StartsUnderWay() {
				answers, late = m.tv.SettleStarts(startQuitWait)
			}
		})
		if len(late) > 0 {
			warns = append(warns, strings.Join(late, ", ")+" was still starting when Arbor quit, so its record may say paused while it runs. "+
				"If so, it is already back: its other row is it, so leave the paused row as it is")
		}
		if len(answers) == 0 {
			continue
		}
		why, release := pauseLockForQuit(m, id)
		if why == "" {
			why = m.keysIn(id, func() { m.tv.RecordStarts(answers) })
			release()
		}
		if why != "" {
			warns = append(warns, "a resume in "+s.proj.Name+" started, but its record could not be saved ("+why+"), so its row may say paused while it runs. "+
				"If so, it is already back: its other row is it, so leave the paused row as it is")
		}
	}
	if len(warns) == 0 {
		return
	}
	warn := strings.Join(warns, "; ")
	_ = m.logEventIn(m.project.Name, warn)
	m.startQuitWarn = warn
}
