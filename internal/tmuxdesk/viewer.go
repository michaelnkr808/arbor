package tmuxdesk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// This file is the viewer: how Arbor shows an agent of another computer
// (internal/machines) in its right pane.
//
// The idea in plain words: the other computer's agent lives in that
// computer's tmux, so there is no pane on this one to swap in. Arbor makes
// one: a small detached tmux session, the viewer, whose only pane runs ssh to
// that computer and attaches its tmux there (arbor attach). That pane is then
// shown beside Arbor with the same swap as a local agent (sidebar.go). Putting
// it back closes the viewer: it was only made to look through.
//
// Closing a viewer is a pane Arbor closes, so it needs the same proof as
// stopping an agent Arbor started (stop.go): the pane Arbor recorded, still in
// the session Arbor recorded, still running the process Arbor recorded, and
// still carrying the viewer tag. Anything else and nothing is closed.
//
// The viewer's pane stays when ssh ends (remain-on-exit, on that one pane), so
// a lost link never pulls a pane out of Arbor's window from under it: the pane
// stays, dead, until Arbor notices, puts it back, closes it, and says why from
// ssh's exit status.

const (
	// ViewerOption is the pane option that marks a viewer. Its value is the
	// tag (ViewerTag), made of local things only.
	ViewerOption = "@arbor-viewer"
	// viewerName is the name a viewer session gets (then -2, -3 ...).
	viewerName = "arbor-viewer"
	// SSHLost is ssh's exit status when it could not connect or lost the link.
	SSHLost = 255
)

// ErrNotViewer means a close was refused: what Arbor found is not the viewer
// it opened.
var ErrNotViewer = errors.New("that is not the viewer Arbor opened")

// ViewerSpec is what a new viewer runs and what its tag says.
type ViewerSpec struct {
	// Owner is the pid of the Arbor that opens it.
	Owner int
	// Machine is the saved machine's name; ID the row's id on the wire, ""
	// for the machine's own desk.
	Machine, ID string
	// Argv is the program and its arguments (ssh and the rest), run without a
	// shell.
	Argv []string
}

// Viewer is what Arbor records when it opens a viewer: the session, the pane
// and the pid tmux said, and the tag it set.
type Viewer struct {
	Session string
	Pane    string
	PID     int
	Tag     string
}

// ViewerTag is the tag of a viewer: the pid of the Arbor that opens it, the
// saved machine's name, and "desk" for the machine's own desk or "row-" and a
// hash of the row's id on the wire. The id itself never goes in: it is the
// other computer's text, and tmux could read it back differently (a trailing
// ";" is a command separator to tmux, and a client in a C locale turns
// non-ASCII into "_"), so the tag on the pane would no longer match the
// record and the close would be refused.
func ViewerTag(owner int, machine, id string) string {
	row := "desk"
	if id != "" {
		sum := sha256.Sum256([]byte(id))
		row = "row-" + hex.EncodeToString(sum[:8])
	}
	return strconv.Itoa(owner) + " " + machine + " " + row
}

// viewerMachineName is what a machine's name in a tag may look like (the
// saved names are checked the same way, machines.CheckName).
var viewerMachineName = regexp.MustCompile("^[a-z0-9-]{1,24}$")

// parseViewerTag reads a tag back. ok is false for anything ViewerTag does
// not write.
func parseViewerTag(tag string) (owner int, machine, id string, ok bool) {
	f := strings.SplitN(tag, " ", 3)
	if len(f) != 3 || f[1] == "" {
		return 0, "", "", false
	}
	n, err := strconv.Atoi(f[0])
	if err != nil || n <= 0 {
		return 0, "", "", false
	}
	return n, f[1], f[2], true
}

// valid reports whether a record can be acted on at all.
func (v Viewer) valid() bool {
	_, _, _, ok := parseViewerTag(v.Tag)
	return ValidName(v.Session) && paneIDPattern.MatchString(v.Pane) && v.PID > 0 && ok
}

// StartViewer opens a viewer: a detached session whose one pane runs the
// spec's program through env with every key variable removed (the same as an
// agent's pane, startArgs), tagged, and kept when its program ends. One tmux
// call does all three, so the program can't end before its pane is set to
// stay.
func (d *Desk) StartViewer(ctx context.Context, spec ViewerSpec) (Viewer, error) {
	if len(spec.Argv) == 0 || spec.Owner <= 0 || !viewerMachineName.MatchString(spec.Machine) {
		return Viewer{}, errors.New("not a viewer Arbor can open")
	}
	ctx, cancel := context.WithTimeout(ctx, d.StartTimeout)
	defer cancel()
	name, err := d.freeName(ctx, viewerName, nil, "")
	if err != nil {
		return Viewer{}, err
	}
	tag := ViewerTag(spec.Owner, spec.Machine, spec.ID)
	target := "=" + name + ":"
	args := []string{"new-session", "-d", "-s", name, "-P", "-F", startedFormat, "--", envProgram}
	seen := map[string]bool{}
	for _, key := range append(append([]string{}, keyVariables...), d.serverEnvStrip(ctx)...) {
		if !seen[key] {
			seen[key] = true
			args = append(args, "-u", key)
		}
	}
	for _, a := range spec.Argv {
		args = append(args, tmuxSafe(a)) // a trailing ";" would end the command for tmux
	}
	args = append(args, ";", "set-option", "-p", "-t", target, ViewerOption, tag,
		";", "set-option", "-p", "-t", target, "remain-on-exit", "on")
	out, err := d.tmux(ctx, d.StartTimeout, args...)
	v := Viewer{Session: name, Tag: tag}
	pane, pid, found := strings.Cut(strings.TrimSpace(out), "\t")
	if n, perr := strconv.Atoi(pid); found && perr == nil && n > 0 && paneIDPattern.MatchString(pane) {
		v.Pane, v.PID = pane, n
	}
	if err != nil {
		if v.Pane != "" {
			// The session was made but the rest of the call failed, maybe
			// before the tag was set: close the pane tmux just named.
			d.closeUnstarted(context.WithoutCancel(ctx), v)
		}
		return Viewer{}, err
	}
	if v.Pane == "" {
		return Viewer{}, errors.New("tmux did not say which pane it made")
	}
	return v, nil
}

// closeUnstarted closes the pane of a viewer whose start failed after
// new-session made it. It is the one close without the tag (the failure may
// have come before the tag was set), so it holds only right after the start:
// the pane tmux named in its answer, still in the session just made, still
// running the process tmux named. The kill checks the process again inside
// tmux.
func (d *Desk) closeUnstarted(ctx context.Context, v Viewer) {
	if !ValidName(v.Session) || !paneIDPattern.MatchString(v.Pane) || v.PID <= 0 {
		return
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", v.Pane, "#{pane_id}\t#{session_name}\t"+livePIDFormat+"\t#{pane_dead}")
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if err != nil || len(f) < 3 || f[0] != v.Pane || f[1] != v.Session || !samePaneProcess(f[2], field(f, 3), v.PID) {
		return
	}
	d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", v.Pane, paneProcessCond(v.PID), "kill-pane -t "+v.Pane)
}

// checkViewer is the viewer's own check before it is shown (the agent checks
// of checkTarget would refuse it: it runs ssh, not an agent): the recorded
// pane, in the recorded session, running the recorded process, with the tag.
func (d *Desk) checkViewer(ctx context.Context, v Viewer) error {
	if !v.valid() {
		return fmt.Errorf("%w: Arbor has no record of opening it", ErrNotViewer)
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", v.Pane,
		"#{pane_id}\t#{session_name}\t"+livePIDFormat+"\t#{"+ViewerOption+"}\t#{pane_dead}")
	if err != nil {
		return err
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	switch {
	case len(f) < 4 || f[0] != v.Pane:
		return fmt.Errorf("%w: its pane is gone", ErrNotViewer)
	case !samePaneProcess(f[2], field(f, 4), v.PID):
		return fmt.Errorf("%w: pane %s now runs another process", ErrNotViewer, v.Pane)
	case f[1] != v.Session:
		return fmt.Errorf("%w: its pane is in another session", ErrNotViewer)
	case f[3] != v.Tag:
		return fmt.Errorf("%w: its pane does not carry the viewer tag", ErrNotViewer)
	}
	return nil
}

// ViewerState is how a viewer's pane is doing.
type ViewerState struct {
	// Gone: the pane no longer exists (or another process has it).
	Gone bool
	// Dead: its program (ssh) ended; Status is its exit status.
	Dead   bool
	Status int
}

// ViewerState reads whether the viewer's ssh still runs. It only reads.
func (d *Desk) ViewerState(ctx context.Context, v Viewer) (ViewerState, error) {
	if !paneIDPattern.MatchString(v.Pane) {
		return ViewerState{Gone: true}, nil
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", v.Pane,
		"#{pane_id}\t"+livePIDFormat+"\t#{pane_dead}\t#{pane_dead_status}")
	if err != nil {
		if noServer(err) {
			return ViewerState{Gone: true}, nil
		}
		return ViewerState{}, err
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(f) != 4 || f[0] != v.Pane || !samePaneProcess(f[1], f[2], v.PID) {
		return ViewerState{Gone: true}, nil
	}
	if f[2] != "1" {
		return ViewerState{}, nil
	}
	status, err := strconv.Atoi(f[3])
	if err != nil {
		status = -1
	}
	return ViewerState{Dead: true, Status: status}, nil
}

// CloseViewer closes the viewer Arbor opened, and nothing else: it kills only
// that pane (its session ends with it), and only when the pane still exists,
// still sits in the recorded session, still has the recorded process and
// still carries the tag. closed is false, with no error, when the pane is
// gone already. Any other mismatch is refused with ErrNotViewer and nothing
// is closed. A viewer shown beside Arbor sits in Arbor's session, so it is
// refused until it is put back.
func (d *Desk) CloseViewer(ctx context.Context, v Viewer) (closed bool, err error) {
	if !v.valid() {
		return false, fmt.Errorf("%w: Arbor has no record of opening it (session, pane, process and tag)", ErrNotViewer)
	}
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{session_name}\t#{pane_id}\t"+livePIDFormat+"\t#{"+ViewerOption+"}\t#{pane_dead}")
	if err != nil {
		if noServer(err) {
			return false, nil
		}
		return false, err
	}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 4 || f[1] != v.Pane {
			continue
		}
		switch {
		case !samePaneProcess(f[2], field(f, 4), v.PID):
			// Pane ids are not reused while a server runs; another process
			// means a new server reused the id. Not ours.
			return false, fmt.Errorf("%w: pane %s now runs another process", ErrNotViewer, v.Pane)
		case f[0] != v.Session:
			return false, fmt.Errorf("%w: its pane is in another session (%s)", ErrNotViewer, f[0])
		case f[3] != v.Tag:
			return false, fmt.Errorf("%w: its pane does not carry the viewer tag", ErrNotViewer)
		}
		// The kill checks again inside tmux, in the same command, so a pane
		// that changed after the listing is not closed. The session, pane and
		// pid were validated above, and the tag is only tested for being set,
		// so nothing from it reaches the format.
		cond := fmt.Sprintf("#{&&:%s,#{&&:#{==:#{session_name},%s},#{%s}}}", paneProcessCond(v.PID), v.Session, ViewerOption)
		if _, err := d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", v.Pane, cond, "kill-pane -t "+v.Pane); err != nil {
			return false, err
		}
		if d.paneExists(ctx, v.Pane) {
			return false, fmt.Errorf("%w: pane %s changed just before the close; nothing was closed", ErrNotViewer, v.Pane)
		}
		return true, nil
	}
	return false, nil
}

// ToggleViewer is Toggle for a viewer: the same swap beside Arbor (or the
// put-back, when this viewer is the pane shown), with the viewer's own check
// before a show in place of the agent checks.
func (s *Sidebar) ToggleViewer(ctx context.Context, v Viewer) (Outcome, error) {
	return s.toggle(ctx, v.Pane, func(ctx context.Context) error { return s.Desk.checkViewer(ctx, v) })
}

// CleanViewers closes the viewers a crashed Arbor left behind. It runs when
// Arbor starts, after RestoreMarked has put back any pane that was shown. A
// pane counts as a leftover viewer only when it carries the viewer tag, its
// program is ssh (or it has ended: a dead pane runs nothing), it is not shown
// beside an Arbor (no @arbor-origin), and the Arbor named in the tag no
// longer runs. Anything else is left alone. It returns how many it closed.
func (s *Sidebar) CleanViewers(ctx context.Context) (int, error) {
	d := s.Desk
	if !d.Available() {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F",
		"#{pane_id}\t"+livePIDFormat+"\t#{pane_dead}\t#{pane_current_command}\t#{"+originOption+"}\t#{"+ViewerOption+"}")
	if err != nil {
		if noServer(err) {
			return 0, nil
		}
		return 0, err
	}
	var table map[int]int
	count := 0
	var firstErr error
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		f := strings.SplitN(line, "\t", 6)
		if len(f) != 6 || !paneIDPattern.MatchString(f[0]) || f[5] == "" || f[4] != "" {
			continue
		}
		owner, _, _, ok := parseViewerTag(f[5])
		dead := f[2] == "1"
		pid := 0
		if !dead {
			pid, err = strconv.Atoi(f[1])
		}
		if !ok || err != nil || (!dead && pid <= 0) {
			continue
		}
		if !dead && filepath.Base(strings.TrimPrefix(strings.TrimSpace(f[3]), "-")) != "ssh" {
			continue
		}
		if owner != s.ownPID() {
			if table == nil {
				if table, err = d.ParentTable(ctx); err != nil {
					return count, err
				}
			}
			if s.ownerAlive(ctx, table, owner) {
				continue // that Arbor runs and still uses it
			}
		}
		// Checked again inside tmux: the same process, and the tag set.
		cond := fmt.Sprintf("#{&&:%s,#{%s}}", paneProcessCond(pid), ViewerOption)
		if _, err := d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", f[0], cond, "kill-pane -t "+f[0]); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !d.paneExists(ctx, f[0]) {
			count++
		}
	}
	return count, firstErr
}
