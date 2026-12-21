package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/setupscan"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This window's part of "arbor setup"'s pending moves (setupscan moves.go
// and movesrun.go).
//
// The idea in plain words: setup wrote down "once this session ends,
// continue its conversation in Arbor". Every Arbor window keeps those
// promises: after a poll (so on start, and every few seconds while it runs)
// it hands the pending moves to setupscan's Mover, off the screen thread.
// The Mover decides, takes the conversation's claim every window shares and
// checks again right before it starts anything; the start itself is the
// same one R uses to bring back an agent a restart stopped
// (agentsview.RestoreAgent: claude --resume in Arbor's tmux, in the
// conversation's folder, with --name, tagged with the project the folder
// belongs to). Back on the screen thread the start goes into this window's
// start journal (NoteRestarted), so the next poll records it as an agent
// Arbor started, in that project, through internal/tracking. A dropped or
// expired move says why in a notice and in the daily log.

// setupMovesEvery is the least time between two passes of this window.
const setupMovesEvery = 3 * time.Second

// setupMovesTimeout bounds one pass (a start waits for tmux and claude).
const setupMovesTimeout = 3 * time.Minute

// setupMovesState is what this window keeps about the passes.
type setupMovesState struct {
	busy  bool // a pass runs now
	last  time.Time
	mover *setupscan.Mover
}

// setupMovesMsg is what one pass did.
type setupMovesMsg struct {
	outcomes []setupscan.MoveOutcome
}

// setupMovesTick starts a pass after a poll that worked, at most every
// setupMovesEvery, when there are pending moves at all.
func (m *Model) setupMovesTick() tea.Cmd {
	s := &m.setupMoves
	now := time.Now()
	if s.busy || (!s.last.IsZero() && now.Sub(s.last) < setupMovesEvery) || m.ws == nil || !(setupscan.Pending(m.ws.Home()) || (s.mover != nil && s.mover.HasUnnoted())) {
		return nil
	}
	if s.mover == nil {
		s.mover = &setupscan.Mover{Sys: setupscan.Real(m.userHome, m.ws.Home()), WS: m.ws, Self: os.Getpid(), Start: m.startMove}
	}
	s.busy, s.last = true, now
	mover := s.mover
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), setupMovesTimeout)
		defer cancel()
		return setupMovesMsg{outcomes: mover.Pass(ctx)}
	}
}

// moveSpec is the restore start of a move.
func moveSpec(l setupscan.MoveLaunch) agentsview.RestoreSpec {
	return agentsview.RestoreSpec{Runtime: tree.RuntimeClaude, ID: l.Move.SessionID, Dir: l.Move.Cwd, Name: l.Name,
		Model: l.Model, Permission: l.Permission, OwnerName: l.OwnerName,
		OldPID: l.Move.PID, OldStart: l.Move.Start, ProjectID: l.Project.ID}
}

// startMove is the Mover's start: the restore start, which checks once more
// that the old process is gone and that no process runs the conversation.
// It runs off the screen thread, as a restore's start does.
//
// The name it starts under is one no tmux session has now: the restore start
// may reuse an idle shell left under an agent's own name, and a moved
// session never had a name of Arbor's, so a session of that name is never
// its leftover (it may be the user's own shell).
func (m *Model) startMove(ctx context.Context, l setupscan.MoveLaunch) (setupscan.MoveRunning, error) {
	// A move never starts a new conversation. The restore start starts one
	// when it finds no transcript where it looks (the folder's conversations
	// under ~/.claude), so the transcript must be there right now.
	if !restoreFinds(m.userHome, l.Move.Cwd, l.Move.SessionID) {
		return setupscan.MoveRunning{}, errors.New("Arbor's start looks for the conversation in " + filepath.Join(claudecode.ConfigDir(m.userHome), "projects") + " and it is not there, and a move never starts a new conversation")
	}
	d := m.agents.Desk()
	if d == nil {
		return setupscan.MoveRunning{}, errors.New("Arbor has no tmux to start it in")
	}
	sessions, err := d.Sessions(ctx)
	if err != nil {
		return setupscan.MoveRunning{}, fmt.Errorf("Arbor could not list its tmux sessions: %w", err)
	}
	taken := map[string]bool{}
	for _, s := range sessions {
		taken[s.Name] = true
	}
	l.Name = unusedName(l.Name, taken)
	res, err := m.agents.RestoreAgent(ctx, moveSpec(l))
	return setupscan.MoveRunning{Session: res.Name, Pane: res.Pane, PID: res.PID, Fresh: res.Fresh}, err
}

// restoreFinds reports whether the restore start finds the conversation id
// of the folder dir: its transcript in that folder's conversations under
// ~/.claude.
func restoreFinds(home, dir, id string) bool {
	if home == "" || dir == "" || id == "" || strings.ContainsAny(id, "/\\.") {
		return false
	}
	real := dir
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		real = r
	}
	info, err := os.Stat(claudecode.TranscriptPath(home, crew.Slug(real), id))
	return err == nil && info.Mode().IsRegular()
}

// unusedName is name, or the first name-N, that no tmux session has.
func unusedName(name string, taken map[string]bool) string {
	if !taken[name] {
		return name
	}
	for n := 2; n < 100; n++ {
		if c := name + "-" + strconv.Itoa(n); !taken[c] {
			return c
		}
	}
	return name + "-" + strconv.FormatInt(time.Now().Unix()%100000, 10)
}

// handleSetupMoves takes a pass's outcomes: a start goes into the start
// journal, and every outcome is said in a notice and in the daily log.
func (m *Model) handleSetupMoves(msg setupMovesMsg) {
	m.setupMoves.busy = false
	var said []string
	for _, o := range msg.outcomes {
		folder := setupscan.Tilde(o.Move.Cwd, m.userHome)
		conv := shortConv(o.Move.SessionID)
		project := o.Launch.Project.Name
		if project == "" && o.Move.Cwd != "" {
			if p, ok, _ := m.ws.ProjectFor(o.Move.Cwd); ok {
				project = p.Name
			}
		}
		if project == "" {
			project = m.project.Name
		}
		switch o.Kind {
		case setupscan.MoveMoved:
			m.agents.NoteRestarted(moveSpec(o.Launch), agentsview.Restored{Name: o.Running.Session, Pane: o.Running.Pane, PID: o.Running.PID})
			note := "Moved in from where it was left: the session you quit in " + folder + " goes on in Arbor as " + common.CleanLine(o.Running.Session, 40) + ", in project " + common.CleanLine(project, 30)
			if o.Running.Fresh {
				note += " (as a new conversation: Claude Code had none saved to continue)"
			}
			said = append(said, note)
			_ = m.logEventIn(project, "Setup move: the session in "+folder+" (conversation "+conv+") moved in as "+common.CleanLine(o.Running.Session, 40)+" after its process "+strconv.Itoa(o.Move.PID)+" ended")
		case setupscan.MoveDropped:
			// The notice stays short and whole; the daily log has the why
			// and, on its own line, the whole command that continues it.
			said = append(said, "Not moved in: the session in "+folder+": "+o.Why+seeSetup)
			_ = m.logEventIn(project, "Setup move dropped: the session in "+folder+" (conversation "+conv+", process "+strconv.Itoa(o.Move.PID)+"): "+o.Why)
			m.logNextStep(project, o)
		case setupscan.MoveExpired:
			said = append(said, "Not moved in: the session in "+folder+" "+o.Why+seeSetup)
			_ = m.logEventIn(project, "Setup move expired: the session in "+folder+" (conversation "+conv+", process "+strconv.Itoa(o.Move.PID)+") "+o.Why)
			m.logNextStep(project, o)
		case setupscan.MoveProblem:
			said = append(said, "Arbor setup's moves: "+o.Why)
			_ = m.logEventIn(project, "Setup moves: "+o.Why)
		}
	}
	if len(said) > 0 {
		m.notice = strings.Join(said, "; ")
	}
}

// seeSetup ends a dropped move's notice: the command that continues it by
// hand holds the conversation id, which the daily log hides as it hides
// keys, so "arbor setup" shows it whole (it lists dropped moves).
const seeSetup = `. Run "arbor setup" to see the command that continues it`

// nextStep is the daily-log line that says what the person can do about a
// move that was dropped or expired.
func nextStep(o setupscan.MoveOutcome) string {
	if o.Move.SessionID == "" || o.Move.Cwd == "" {
		return ""
	}
	return `Next: run "arbor setup" to see the command that continues it by hand (it lists dropped moves for ` + days(setupscan.DroppedKept) + `); once it runs nowhere else, run it, or tick it again in "arbor setup".`
}

// logNextStep writes nextStep to the daily log.
func (m *Model) logNextStep(project string, o setupscan.MoveOutcome) {
	if line := nextStep(o); line != "" {
		_ = m.logEventIn(project, line)
	}
}

// days is a duration in whole days, in words.
func days(d time.Duration) string {
	n := int(d / (24 * time.Hour))
	if n == 1 {
		return "1 day"
	}
	return strconv.Itoa(n) + " days"
}

// shortConv is the first part of a conversation id.
func shortConv(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
