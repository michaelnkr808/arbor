package tmuxdesk

import (
	"context"
	"strconv"
	"strings"
)

// This file is how every Arbor window knows an agent pane that some Arbor
// window shows beside itself, not only the window that shows it.
//
// The idea in plain words: showing an agent swaps its pane into an Arbor
// window and leaves a stand-in where it was. From then on tmux says the pane
// belongs to that Arbor's session ("winA"), which made another Arbor window
// list the agent as winA, type /close under that name, and refuse to stop it
// ("its pane has moved to another session"). Two marks still say whose pane it
// is: the pane's @arbor-origin names the session it came from, and the
// stand-in Arbor left in that session carries this pane's id. With both, the
// pane is listed, named, typed into and stopped as that agent, wherever it is
// shown.

// shownFormat is what one list-panes -a reads about every pane for it: the
// pane and its process, its session (name and id), the stand-in tag and the
// origin mark (last: the window name in it can hold any character).
const shownFormat = "#{pane_id}\t#{pane_pid}\t#{session_name}\t#{session_id}\t#{" + holderOption + "}\t#{" + originOption + "}"

// shownPanes is a list-panes answer in shownFormat, read: every pane shown
// beside an Arbor (parseShown's proof), and the pane processes of each
// session.
type shownPanes struct {
	marks map[string]marker // pane id -> its marker
	in    map[string]string // pane id -> the session it sits in now
	pids  map[string][]int  // session -> the processes of its panes
}

// parseShown reads a list-panes answer in shownFormat and keeps every pane
// that is shown beside an Arbor, with its marker. A pane counts only when its
// marker parses, it sits in another session than the one its marker names,
// and the stand-in its marker names exists, carries this pane's id, and sits
// in the session the marker names (by name and by id). Anything else (no
// stand-in, a stand-in for another pane, a stand-in moved elsewhere) is left
// out. Whether the session it sits in is an Arbor's is shownMarkers' check.
func parseShown(out string) shownPanes {
	type paneLine struct{ session, sessionID, holderTag string }
	panes := map[string]paneLine{}
	marks := map[string]marker{}
	res := shownPanes{marks: map[string]marker{}, in: map[string]string{}, pids: map[string][]int{}}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 6)
		if len(f) != 6 || !paneIDPattern.MatchString(f[0]) {
			continue
		}
		panes[f[0]] = paneLine{session: f[2], sessionID: f[3], holderTag: f[4]}
		if pid, err := strconv.Atoi(f[1]); err == nil && pid > 1 {
			res.pids[f[2]] = append(res.pids[f[2]], pid)
		}
		if strings.TrimSpace(f[5]) == "" {
			continue
		}
		if mk, ok := parseMarker(f[5]); ok {
			marks[f[0]] = mk
		}
	}
	for pane, mk := range marks {
		p := panes[pane]
		h, ok := panes[mk.Holder]
		if !ok || mk.Holder == pane || h.holderTag != pane || h.session != mk.Session || h.sessionID != mk.SessionID || p.session == mk.Session {
			continue
		}
		res.marks[pane], res.in[pane] = mk, p.session
	}
	return res
}

// arborIn reports whether the Arbor that wrote mk runs in session: its
// process (the marker's owner) is the process of one of the session's panes,
// or runs below one. So a pane counts as shown beside an Arbor window only in
// that Arbor's own session, not after it was moved into a session of the
// owner's. parents is read once, when needed (nil until then).
func (s shownPanes) arborIn(session string, mk marker, parents func() map[int]int) bool {
	pids := s.pids[session]
	if mk.Owner <= 1 {
		return false
	}
	for _, pid := range pids {
		if pid == mk.Owner {
			return true
		}
	}
	table := parents()
	if table == nil {
		return false
	}
	_, ok := walkToPane(table, mk.Owner, func(p int) bool {
		for _, pid := range pids {
			if p == pid {
				return true
			}
		}
		return false
	})
	return ok
}

// shownMarkers is every pane an Arbor window shows beside itself right now,
// with its marker: parseShown's proof, and the session it sits in is that
// Arbor's (arborIn). One tmux call, and one ps call only when an Arbor's
// process is not itself a pane's.
func (d *Desk) shownMarkers(ctx context.Context) (map[string]marker, error) {
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", shownFormat)
	if err != nil {
		return nil, err
	}
	s := parseShown(out)
	var table map[int]int
	read := false
	parents := func() map[int]int {
		if !read {
			read = true
			table, _ = d.ParentTable(ctx)
		}
		return table
	}
	shown := map[string]marker{}
	for pane, mk := range s.marks {
		if s.arborIn(s.in[pane], mk, parents) {
			shown[pane] = mk
		}
	}
	return shown, nil
}

// ShownOrigins maps every pane that an Arbor window (this one or another)
// shows beside itself right now to the session it came from, with the proof
// of parseShown, read with one list-panes and nothing else. The poll uses it
// so the agent keeps its own name in every Arbor window, not only in the one
// that shows it. nil when tmux can't be asked.
func (d *Desk) ShownOrigins(ctx context.Context) map[string]string {
	shown, err := d.shownMarkers(ctx)
	if err != nil {
		return nil
	}
	origins := make(map[string]string, len(shown))
	for pane, mk := range shown {
		origins[pane] = mk.Session
	}
	return origins
}

// StillShown reports whether pane still exists and still carries an
// @arbor-origin mark, as a pane an Arbor shows beside itself does. false
// when tmux says it is gone or unmarked (or can't be asked).
func (d *Desk) StillShown(ctx context.Context, pane string) bool {
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id}\t#{"+originOption+"}")
	if err != nil {
		return true // can't tell: keep it
	}
	id, mark, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	return id == pane && strings.TrimSpace(mark) != ""
}

// shownAway reports whether pane is an agent of session want that an Arbor
// window shows beside itself (parseShown's proof, read now), with its marker.
func (d *Desk) shownAway(ctx context.Context, pane, want string) (marker, bool) {
	shown, err := d.shownMarkers(ctx)
	if err != nil {
		return marker{}, false
	}
	mk, ok := shown[pane]
	if !ok || mk.Session != want {
		return marker{}, false
	}
	return mk, true
}
