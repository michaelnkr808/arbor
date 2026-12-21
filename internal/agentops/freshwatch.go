package agentops

import (
	"context"
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// A new conversation Arbor gave an id (:close's start, a restore's fresh
// start) is watched a moment after its record was saved: one whose claude
// ended right after it started gets a notice. The watch never changes the
// record: the record stays on the new conversation, and the poll decides
// what becomes of it, as for any agent that ended. The notice says only
// what is true then; it names no cause, since a person who typed /exit at
// once looks the same as a claude that could not start.

// WatchFreshStart watches the process pid (start time start) of a new
// conversation a moment, as a w resume is watched (resumeEndedAtOnce): an
// error says it ended right after it started. A var so tests can stand in
// for it.
var WatchFreshStart = func(ctx context.Context, identify func(context.Context, int) (string, string), pid int, start string) error {
	var why string
	if start == "" && pid > 1 && ProcessGone(pid) {
		why = "gone before its start time could be read"
	} else {
		why, _ = resumeEndedAtOnce(ctx, identify, pid, start, nil)
	}
	if why == "" {
		return nil
	}
	return errors.New("it ended right after it started")
}

// OnlyTells reports whether an answer of the engine records nothing in the
// tree, only tells the owner: the watch of a restore's new conversation.
// One that waits for the project's lock is not a change that waits.
func OnlyTells(msg tea.Msg) bool {
	_, ok := msg.(restoreWatchedMsg)
	return ok
}

// EndedRow is what became of the row of an agent whose new conversation
// ended right after it started, read from its record.
type EndedRow int

const (
	EndedRowWaits   EndedRow = iota // the polls have not decided yet
	EndedRowStopped                 // a stopped row on the new conversation: w on it starts it again
	EndedRowEnded                   // the record ended (or is gone): nothing is promised about a row
	EndedRowChanged                 // something else started, paused or moved it since: nothing is said
)

// EndedRowOf reads the record n of an agent whose new conversation newID,
// in process pid, ended right after it started.
func EndedRowOf(n *tree.Node, newID string, pid int) EndedRow {
	switch {
	case n == nil || n.Status == tree.StatusKilled || n.Status == tree.StatusFolded:
		return EndedRowEnded
	case n.ResumeID != newID || n.Process.TmuxPID != pid || n.Paused || n.EndedByYou:
		return EndedRowChanged
	case n.StoppedByRestart:
		return EndedRowStopped
	}
	return EndedRowWaits
}

// EndedRowWait is how long a watch that saw the new conversation end waits,
// in steps of EndedRowStep, for the polls to decide its row before the
// notice says only that it ended. Vars so tests can shorten them.
var (
	EndedRowStep = time.Second
	EndedRowWait = 30 * time.Second
)

// EndedRowLater is msg again after EndedRowStep: the next look at the row.
func EndedRowLater(msg tea.Msg) tea.Cmd {
	return tea.Tick(EndedRowStep, func(time.Time) tea.Msg { return msg })
}

// EndedNotice is the notice about NAME whose new conversation ended right
// after it started: did is what Arbor did ("Closed", "Restored"), so is what
// follows from it (", so its first message was not typed"), "" for none.
// It names the key that starts the row again only once the row is a stopped
// row; "" when the record changed meanwhile (nothing to say).
func EndedNotice(did, name, so string, row EndedRow) string {
	s := did + " " + name + ", but its new conversation ended right after it started" + so
	switch row {
	case EndedRowStopped:
		return s + "; its row stays: w on it starts it again"
	case EndedRowWaits, EndedRowEnded:
		return s
	case EndedRowChanged:
	}
	return ""
}
