package agentsview

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// This file is the quiet check: finding the agent that says
// "working" but has gone still.
//
// The idea in plain words: an agent that is really working keeps changing
// what is on its screen, apart from the spinner and the clock that always
// move. So every other poll Arbor looks at the screen of each working agent,
// throws away the parts that always move, and keeps only a fingerprint of the
// rest. If the fingerprint is the same for quiet_minutes (Settings, Alerts),
// the row says "quiet 23m" and you get one notification: the agent is probably
// stuck, or waiting on something it didn't say.
//
// The fingerprints live in memory only. The screen text itself is thrown away
// inside the goroutine that read it; only the hash comes back.

const (
	// quietLines is how many lines back from the bottom of a pane are read.
	quietLines = previewLines
	// maxQuietReads caps how many panes are read per check, so a pile of
	// agents cannot make a poll slow; the others get their turn at the next
	// checks, longest wait first.
	maxQuietReads = 16
	// quietStatusMark is the status line that holds the spinner and the
	// elapsed time. A line with it is left out of the fingerprint whole.
	quietStatusMark = "esc to interrupt"
	grokStopMark    = "[stop]"
	// quietGlyphs are the marks that animate besides the braille spinner
	// (which is the whole block U+2800 to U+28FF, see isSpinnerRune).
	quietGlyphs = "·•●○◐◓◑◒◴◵◶◷✻✽✶✳✢✺⏺"
)

// quietTrack is what is remembered about one working agent's screen.
type quietTrack struct {
	Hash     string    // the fingerprint at the last check
	Changed  time.Time // when the fingerprint last differed from the one before
	Marked   bool      // quiet for long enough: the row says so
	Notified bool      // this quiet spell has been announced
	Pane     PaneLook
	Resized  bool
	Redrawn  bool
}

type PaneLook struct{ ID, Size string }

func (p PaneLook) resizedFrom(was PaneLook) bool {
	return p.ID == was.ID && p.Size != "" && was.Size != "" && p.Size != was.Size
}

// QuietTarget is one pane to read: the pane an agent runs in, and the name of
// its tmux session, which is the key of the fingerprint.
type QuietTarget struct {
	Name   string
	PaneID string
}

// QuietResult is what one poll's quiet check read: nothing (ran false), or the
// fingerprint of each pane that could be read.
type QuietResult struct {
	Ran    bool
	Prints map[string]string
	Panes  map[string]PaneLook
}

// ---- reading ----

// QuietTargets picks the panes to read: the tmux agents that are working.
// Claude agents come from the sessions Arbor lists, mapped to a tmux session
// through names (a "terminal" session that Arbor cannot map is left alone). Codex agents come from the panes
// already found. Nothing else is ever read: not the owner's other sessions.
//
// Arbor's own pane is never read (ownPane); another pane of its session is.
// When tmux does not say which pane Arbor is (ownPane ""), its whole session
// (ownSession) is left out, since any pane of it could be Arbor.
func QuietTargets(sessions []claudecode.Session, names, paneIDs map[string]string, ownPane, ownSession string, panes []CodexPane) []QuietTarget {
	isArbor := func(name, pane string) bool {
		if ownPane != "" {
			return pane == ownPane
		}
		return ownSession != "" && name == ownSession
	}
	var out []QuietTarget
	claude := map[string]bool{}
	for _, name := range names {
		claude[name] = true
	}
	seen := map[string]bool{}
	for _, s := range sessions {
		name, paneID := names[s.ID], paneIDs[s.ID]
		// A Claude agent is read through the pane it runs in, never through its
		// session's active pane (which may be a shell, an editor or Arbor).
		if s.State != claudecode.StateWorking || name == "" || paneID == "" || isArbor(name, paneID) || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, QuietTarget{Name: name, PaneID: paneID})
	}
	for _, p := range panes {
		if p.State != CodexWorking || claude[p.Name] || isArbor(p.Name, p.PaneID) || seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		out = append(out, QuietTarget{Name: p.Name, PaneID: p.PaneID})
	}
	return out
}

// AskQuiet reads the targets one after the other (tmux's capture-pane takes
// one pane at a time, so a loop is as cheap as it gets) and returns their
// fingerprints. It runs in the poll command (a goroutine), never in Update.
// A pane that cannot be read is left out, so its old fingerprint stays.
func AskQuiet(ctx context.Context, desk *tmuxdesk.Desk, run bool, targets []QuietTarget) QuietResult {
	if !run || desk == nil || !desk.Available() {
		return QuietResult{}
	}
	res := QuietResult{Ran: true, Prints: map[string]string{}, Panes: map[string]PaneLook{}}
	panes := make([]string, len(targets))
	for i, t := range targets {
		panes[i] = t.PaneID
	}
	turn := desk.QuietTurn(panes, maxQuietReads)
	for _, t := range targets {
		if !slices.Contains(turn, t.PaneID) {
			continue
		}
		// Joined lines: a narrow pane wraps the status line, and the half
		// without "esc to interrupt" would otherwise be taken for output.
		screen, err := desk.CapturePaneJoined(ctx, t.PaneID, quietLines)
		if err == nil {
			res.Prints[t.Name] = Fingerprint(screen)
			res.Panes[t.Name] = PaneLook{ID: t.PaneID}
		}
	}
	if len(res.Panes) == 0 {
		return res
	}
	sizes, err := desk.PaneSizes(ctx)
	if err != nil {
		return res
	}
	for name, p := range res.Panes {
		p.Size = sizes[p.ID]
		res.Panes[name] = p
	}
	return res
}

// Fingerprint is a hash of what is on a screen that is not always moving. It
// cleans the text like the preview does, then drops every line with the
// status text "esc to interrupt" (the spinner and the elapsed time live
// there), the spinner glyphs and every digit (counters, clocks, token
// counts), and squeezes the spaces that dropping leaves. Two screens that
// differ only in those things have the same Fingerprint; new output
// changes it.
func Fingerprint(screen string) string {
	h := sha1.New()
	for _, line := range strings.Split(cleanScreen(screen), "\n") {
		if movingStatus(line) {
			continue
		}
		line = strings.Join(strings.Fields(strings.Map(dropMoving, line)), " ")
		if line != "" {
			h.Write([]byte(line))
			h.Write([]byte{'\n'})
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

var quietStatusMarks = []string{quietStatusMark, openCodeInterrupt, openCodeInterruptAgain, antigravitySpinner}

func movingStatus(line string) bool {
	for _, mark := range quietStatusMarks {
		if strings.Contains(line, mark) {
			return true
		}
	}
	return strings.HasSuffix(strings.TrimSpace(line), grokStopMark)
}

// dropMoving is a strings.Map function that removes the runes of a screen
// that change without anything having been done: digits and spinner glyphs.
func dropMoving(r rune) rune {
	if unicode.IsDigit(r) || isSpinnerRune(r) || strings.ContainsRune(quietGlyphs, r) {
		return -1
	}
	return r
}

// isSpinnerRune is true for the braille patterns, the block terminal spinners
// draw their frames from.
func isSpinnerRune(r rune) bool { return r >= 0x2800 && r <= 0x28FF }

// ---- the timer ----

// QuietAfter is how long a working agent's screen may stay the same before it
// is marked. The test hook wins when set; without settings (in tests
// that don't ask for it) the check is off.
func (m *State) QuietAfter() time.Duration {
	if m.agents.QuietAfter > 0 {
		return m.agents.QuietAfter
	}
	if after, ok := m.host.QuietSetting(); ok {
		return after
	}
	return 0
}

// QuietNow is the clock of the check: the time the poll that read the screens
// began (at), or the test hook when one is set. With neither, the real time.
func (m *State) QuietNow(at time.Time) time.Time {
	switch {
	case m.agents.Now != nil:
		return m.agents.Now()
	case !at.IsZero():
		return at
	}
	return time.Now()
}

// runQuietCheck says whether this poll reads the screens: every other poll,
// the ones the worktree read skips, and only when the check is on.
func (m *State) runQuietCheck() bool {
	return m.QuietAfter() > 0 && m.agents.PollCount%2 == 0
}

// ApplyQuiet takes in one poll's fingerprints. It forgets agents that are no
// longer working (that is what clears the mark when the state changes), starts
// a new spell for a screen that changed (a change that comes with a new pane
// size keeps the spell), marks a screen that has stood still
// for the threshold, and returns one event per spell for the poll to give to
// the listeners. The mark follows the threshold on every check: raise it in
// the middle of a spell and the mark clears until the new time is reached, and
// that crossing is announced again. It runs in Update.
func (m *State) ApplyQuiet(res QuietResult, at time.Time) []common.AgentEvent {
	a := &m.agents
	after := m.QuietAfter()
	working := map[string]bool{}
	if after > 0 {
		for _, t := range QuietTargets(a.Sessions, a.TmuxNames, a.TmuxPanes, m.ownPane(), a.OwnSession, slices.Concat(a.CodexPanes, a.OpenCodePanes, a.BasicPanes)) {
			working[t.Name] = true
		}
	}
	for name := range a.Quiet {
		if !working[name] {
			delete(a.Quiet, name)
		}
	}
	if after == 0 || !res.Ran {
		return nil
	}
	if a.Quiet == nil {
		a.Quiet = map[string]*quietTrack{}
	}
	now := m.QuietNow(at)
	var events []common.AgentEvent
	for _, name := range slices.Sorted(maps.Keys(res.Prints)) {
		hash, track, pane := res.Prints[name], a.Quiet[name], res.Panes[name]
		resized := track != nil && pane.ID == track.Pane.ID && (pane.resizedFrom(track.Pane) || track.Redrawn)
		switch {
		case !working[name]:
		case track == nil || pane.ID != track.Pane.ID || track.Hash != hash && !resized && !track.Resized:
			a.Quiet[name] = &quietTrack{Hash: hash, Changed: now, Pane: pane} // a new spell starts: unmarked, unannounced
		default:
			if pane.Size == "" && pane.ID == track.Pane.ID {
				pane.Size = track.Pane.Size
			}
			drawn := track.Hash != hash && !track.Marked
			track.Hash, track.Pane, track.Resized, track.Redrawn = hash, pane, resized, false
			quiet := now.Sub(track.Changed) >= after && !drawn
			track.Marked = quiet
			if quiet && !track.Notified {
				events = append(events, quietEvent(name, after))
			}
			track.Notified = quiet // leaving quiet re-arms the notice
		}
	}
	return events
}

// quietEvent is the notification for an agent that went quiet. Its name is the
// tmux session, which is the name the row shows.
func quietEvent(tmux string, after time.Duration) common.AgentEvent {
	name := common.CleanLine(tmux, common.MaxTitleRunes)
	return common.AgentEvent{
		Kind: common.EventQuiet,
		Text: name + " has been quiet for " + strconv.Itoa(int(after/time.Minute)) + " min",
		Name: name,
		Tmux: tmux,
	}
}

// markQuiet turns a working row into a quiet one when its agent's screen has
// stood still long enough: "quiet 23m" in the warning colour, sorted just
// under "needs you".
func (m *State) markQuiet(row *Row, tmux string) {
	track := m.agents.Quiet[tmux]
	if track == nil || !track.Marked || m.QuietAfter() == 0 {
		return
	}
	row.State, row.Warn, row.Rank = "quiet "+QuietAge(m.QuietNow(time.Time{}).Sub(track.Changed)), true, RankQuiet
}

// QuietAge is how long an agent has been quiet: "23m", or "1h05m" past an hour.
func QuietAge(d time.Duration) string {
	mins := int(d / time.Minute)
	if mins < 60 {
		return strconv.Itoa(mins) + "m"
	}
	rest := strconv.Itoa(mins % 60)
	if len(rest) < 2 {
		rest = "0" + rest
	}
	return strconv.Itoa(mins/60) + "h" + rest + "m"
}
