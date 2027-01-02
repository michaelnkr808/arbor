package app

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the one guard between another machine's rows and every local
// action (internal/machines, agentsview/agents_machines.go).
//
// The idea in plain words: a remote row stands for an agent on another
// computer, and its tmux pane id (%12, say) also exists on this one. So a key
// that acts on "the agent under the cursor" must never run for a remote row,
// or it would act on whatever local pane has the same id. Rather than teach
// every action about remote rows, the keys and the palette words are stopped
// here, before any of them runs: on a remote row (or a machine's heading) only
// the keys that move the cursor, fold, say why the row stays put (s), resize the
// list, put a shown agent back (Esc), open Settings (,), show an agent by its
// label, and open (Enter, which goes to agentsview's openRemote) get through,
// and only the palette words that do not act on the row under the cursor.
// Everything else says "That works on NAME itself." and does nothing. Both
// lists say what may pass, so a key or a word added later is refused until it
// is put here on purpose. r, A and :close on another machine's agent row are
// the exception: they go to that machine over ssh (remote_act.go), which acts
// on its own agent with its own checks, and never reach a local action. So is
// c on any of that machine's rows but its own heading: it asks that machine
// what can start there and has its running desk start it (remote_start.go).
//
// A label never reads the row under the cursor: it shows whichever agent
// holds it. That is this computer's agent through the local show, or another
// machine's agent through openRemote and nothing else (agentsview's LabelKey
// sends a remote row to showRemoteLabelled, and showLabelled, the local show,
// refuses one). So a remote row's pane id never reaches a local action by a
// label either. The proof is in the tests: internal/app/machines_test.go (every
// key on a remote row and a machine's heading), internal/app/remote_labels_test.go
// and internal/agentsview/remote_labels_test.go (a remote label opens only a
// viewer and never names or toggles a local pane), and
// internal/app/remote_crew_test.go (a remote lead's workers line only folds).

// remoteKeys are the keys that may pass on a remote row, with why each is
// safe. Every one of them only moves the cursor, folds, changes how the list
// is drawn, opens through openRemote, or opens one of Arbor's own screens that
// acts on no row.
var remoteKeys = map[string]string{
	"j": "moves", "k": "moves", "down": "moves", "up": "moves",
	"W":     "jumps to the next agent that needs you (moves the cursor)",
	"`":     "shows this computer's agent that was shown before; reads no row",
	" ":     "folds a machine's heading, or opens and closes a remote lead's workers or finished line (only this computer's memory); on a remote agent row it only says what it folds",
	"z":     "starts the fold chord za zo zc (a machine's heading, or a remote lead's workers or finished line, from the line, the lead or a worker; only this computer's memory)",
	"s":     "says that this computer keeps the order of its own rows only; picks up nothing (agentsview's Orders.StaysPut)",
	"enter": "opens, through openRemote; on a remote lead's workers or finished line it only opens and closes that line (agentsview's foldRemoteLine, no pane)",
	"esc":   "puts back the agent shown beside Arbor (whichever it is), closes a panel (back to Home when Home opened it), or with nothing else to do opens Home; acts on no row",
	"<":     "makes the list narrower (Arbor's own pane); acts on no row",
	">":     "makes the list wider (Arbor's own pane); acts on no row",
	",":     "opens Settings; acts on no row",
	"~":     "opens Home (home.go); acts on no row",
	"?":     "the key list",
	":":     "the palette, whose words are checked one by one (remotePaletteWords)",
	"q":     "quits Arbor",
	"tab":   "switches between the list and the inbox (inbox.go); acts on no row",
}

func init() {
	// The label keys show the agent that holds the label: this computer's
	// through the local show, another machine's through openRemote only. They
	// never read the row under the cursor. O and I may only start the wait for
	// a second letter.
	for _, k := range ui.LabelKeys {
		remoteKeys[k] = "shows the agent that holds that label (a local one, or another machine's through openRemote); reads no row"
	}
}

// remoteVimKeys may pass too while vim mode is on: its motions only move the
// cursor (l is Enter, which goes to openRemote) and / and n N search the list.
var remoteVimKeys = map[string]bool{
	"G": true, "g": true, "ctrl+d": true, "ctrl+u": true, "ctrl+f": true, "ctrl+b": true, "{": true, "}": true, "h": true, "l": true,
	"/": true, "n": true, "N": true,
	"0": true, "1": true, "2": true, "3": true, "4": true, "5": true, "6": true, "7": true, "8": true, "9": true,
}

// remotePaletteWords classifies every palette word (paletteCmds): true for a
// word that does not act on the row under the cursor, so it may run while the
// cursor is on a remote row; false for one that does, which is refused there.
// A word that is not here is refused.
var remotePaletteWords = map[string]bool{
	// Arbor's own screens and settings, the project list, the machines:
	// none of them reads the row under the cursor.
	"identities": true, "usage": true, "home": true, "guide": true, "mcp": true,
	"project":   true,
	"worktrees": true, "machines": true, "machine": true, "quit": true,
	// The Pipeline page: read only; Enter there moves the cursor to a local
	// agent's row, o opens a pull request in the browser.
	"pipeline": true,
	"search":   true,
	// Every idle agent of this computer, after a question; never a remote
	// row (the list it reads leaves the machines out).
	"restart": true,
	// This computer's tmux sessions; never a row.
	"sweep":  true,
	"update": true,
	// Picks the agent under the cursor to type into: never from a remote row.
	"autopilot": false,
	"close":     true,

	// These act on the agent or project under the cursor.
	"adopt": false, "lead": false, "specialist": false,
	"mute": false, "brief": false, "team": false, "review": false,
}

// refuseOnRemote is the guard. what is a key (as tea.KeyMsg.String() gives
// it) or a palette word with its ":" in front. It returns true, with the
// notice set, when the cursor is on another machine's row and what may not
// run there.
func (m *Model) refuseOnRemoteWord(word, arg string) bool {
	if word == "close" && strings.TrimSpace(arg) != "" {
		return false
	}
	return m.refuseOnRemote(":" + word)
}

func (m *Model) refuseOnRemote(what string) bool {
	if m.rowGuardPasses(what) {
		return false
	}
	row, ok := m.agents.CursorRow()
	if !ok || row.Remote == nil {
		return false
	}
	word, isWord := strings.CutPrefix(what, ":")
	if isWord && word == "close" {
		m.remoteCloseAsk(row)
		return true
	}
	if isWord && word != "" {
		if remotePaletteWords[word] {
			return false
		}
	} else {
		if _, safe := remoteKeys[what]; safe {
			return false
		}
		if m.Vim() && remoteVimKeys[what] {
			return false
		}
	}
	m.notice = "That works on " + common.CleanLine(row.Remote.Machine, 30) + " itself."
	m.motion.clear()
	return true
}

func (m *Model) rowGuardPasses(what string) bool {
	if m.view == common.ViewSettings {
		return true
	}
	if word, isWord := strings.CutPrefix(what, ":"); isWord && word != "" {
		return false
	}
	return m.inboxShowing() || m.motion.chordEnd(what) || m.agents.FoldPrefixPending()
}
