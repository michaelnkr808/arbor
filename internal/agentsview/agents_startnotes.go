package agentsview

import (
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// startNoteTTL is how long a start's reason (StartNote) is kept for the
// :restart that started it: that answer comes within seconds. startNoteNow is
// its clock (tests set it).
var (
	startNoteTTL = 2 * time.Minute
	startNoteNow = time.Now
)

// startWhy is a start's reason, with when it was kept.
type startWhy struct {
	why string
	at  time.Time
}

// startNotes holds what a start in a command goroutine leaves for the Update
// goroutine (tmuxdesk.Started.Note and Left: a wrapper shell left in the
// agent's pane was busy, so the agent started under another name). The log
// and the start records belong to the Update goroutine, so the next poll's
// answer takes them in (handlePoll).
type startNotes struct {
	mu    sync.Mutex
	lines []string
	left  []string
	// why holds, by the name a start ended up under, why it is not the
	// agent's own (StartNote), for startNoteTTL.
	why map[string]startWhy
}

// add keeps one line about agent name, when the start has a note (log is
// false when the caller writes the note itself, as :close does), and the
// session a start left to a shell.
func (n *startNotes) add(name string, st startNoted, log bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if st.Note != "" && log {
		n.lines = append(n.lines, "Agent "+common.Quoted(name)+": "+st.Note+" ("+st.Name+")")
	}
	if st.Left == st.Name {
		st.Left = "" // it runs in that session: never forget it
	}
	if st.Left != "" {
		n.left = append(n.left, st.Left)
	}
	now := startNoteNow()
	for name, w := range n.why { // reasons nobody asked for in time go
		if now.Sub(w.at) > startNoteTTL {
			delete(n.why, name)
		}
	}
	// A later start in the same session replaces an older reason: a start
	// with none clears it, so a clean :restart never shows an old one.
	delete(n.why, st.Name)
	if st.Left != "" && log { // :close says it in its own notice
		if n.why == nil {
			n.why = map[string]startWhy{}
		}
		why := "the shell left in its pane " + st.Why
		if st.KeptOpen {
			why = "another pane keeps the tmux session " + st.Left + " open"
		}
		n.why[st.Name] = startWhy{why: why, at: now}
	}
}

// projectOfDir is the id of the project folder dir belongs to (one of
// Arbor's worktrees belongs to its project, projectForDir), "" when none:
// the tag a start again gives the agent's session when no start record says.
func (m *State) projectOfDir(dir string) string {
	ws := m.host.Workspace()
	if ws == nil || dir == "" {
		return ""
	}
	if p, ok, err := projectForDir(ws, dir); err == nil && ok && tmuxdesk.UsableProjectID(p.ID) {
		return p.ID
	}
	return ""
}

// StartNote is, for the session a restart just started an agent in, why that
// is not the agent's own session ("the shell left in its pane is busy"), ""
// when it is. It is handed out once. :restart's notice says it (agentops).
func (m *State) StartNote(session string) string {
	n := &m.notes
	n.mu.Lock()
	defer n.mu.Unlock()
	w, ok := n.why[session]
	delete(n.why, session)
	if !ok || startNoteNow().Sub(w.at) > startNoteTTL {
		return ""
	}
	return w.why
}

func (n *startNotes) because(session, why string) {
	if session == "" || why == "" {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, ok := n.why[session]; ok {
		return
	}
	if n.why == nil {
		n.why = map[string]startWhy{}
	}
	n.why[session] = startWhy{why: why, at: startNoteNow()}
}

// take hands over the lines kept so far.
func (n *startNotes) take() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	lines := n.lines
	n.lines = nil
	return lines
}

// takeLeft hands over the sessions starts left to a shell.
func (n *startNotes) takeLeft() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	left := n.left
	n.left = nil
	return left
}

// startNoted is what add reads of a start: its name, its note, the session
// it left to a shell and what was wrong with that shell.
func notedOf(st tmuxdesk.Started) startNoted {
	return startNoted{Name: st.Name, Note: st.Note, Left: st.Left, Why: st.LeftWhy, KeptOpen: st.KeptOpen}
}

type startNoted struct {
	Name, Note, Left, Why string
	KeptOpen              bool
}
