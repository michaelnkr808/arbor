package agentsview

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

// groupPoll is the rig's poll with the projects' parents worked out, as the
// real poll does.
func groupPoll(r *filingRig, sessions []claudecode.Session) {
	ws := r.h.ws
	msg := ClaudePollMsg{
		Sessions: sessions, Groups: groupSessions(ws, sessions), Projects: projectsByID(ws), At: time.Now(),
		Tmux: tmuxResult{Ok: true, Names: map[string]string{}, Panes: map[string]string{}, PanePIDs: map[string]int{}, Live: map[string]bool{}},
	}
	for _, s := range sessions { // each lives in tmux, so its state counts
		msg.Tmux.Names[s.ID] = s.ID
	}
	msg.Parents = projectParents(msg.Projects)
	r.s.handlePoll(msg)
}

func groupSession(id, cwd string, state claudecode.State) claudecode.Session {
	return claudecode.Session{ID: id, SessionID: id, Name: id, Cwd: cwd, Kind: claudecode.KindInteractive, State: state, Started: time.Now()}
}

// groupHeadings lists the headings of the list in order, each with its level.
func groupHeadings(s *State) []string {
	var out []string
	for _, r := range s.AgentRows() {
		if r.Head {
			out = append(out, strings.Repeat(">", r.Level)+r.ProjectID)
		}
	}
	return out
}

// A child project sits right under its parent, one level in, and the groups
// are in name order: the window's own project (the child here) does not pull
// its group to the top. The parent
// counts the child's agents too, and folding the parent hides the child.
func TestChildSitsUnderItsParentInNameOrderAndTheParentCountsIt(t *testing.T) {
	r, parent, sub, _ := startProjectRig(t)
	r.h.project = sub
	groupPoll(r, []claudecode.Session{
		groupSession("in-parent", parent.Path, claudecode.StateWorking),
		groupSession("in-sub", sub.Path, claudecode.StateNeedsYou),
		groupSession("in-beta", r.beta.Path, claudecode.StateWorking),
	})
	got := groupHeadings(r.s)
	at := slices.Index(got, parent.ID)
	if at < 0 || at+1 >= len(got) || got[at+1] != ">"+sub.ID {
		t.Fatalf("headings %v: want the child one level in right after its parent", got)
	}
	var names []string
	for _, h := range got {
		if !strings.HasPrefix(h, ">") {
			names = append(names, strings.ToLower(r.s.projectNameOf(h)))
		}
	}
	if !slices.IsSorted(names) {
		t.Errorf("top-level projects not in name order: %v", names)
	}
	if projectOf(r.s, "claude:in-parent") != parent.ID || projectOf(r.s, "claude:in-sub") != sub.ID {
		t.Errorf("the agents are filed wrong: parent's agent under %q, sub's under %q", projectOf(r.s, "claude:in-parent"), projectOf(r.s, "claude:in-sub"))
	}
	var head Row
	for _, row := range r.s.AgentRows() {
		if row.Key == "head:"+parent.ID {
			head = row
		}
		if row.ProjectID == sub.ID && row.Level != 1 {
			t.Errorf("a row of the child is at level %d: %+v", row.Level, row)
		}
	}
	if !strings.HasPrefix(head.Summary, "2 agents") || !head.Warn || !strings.Contains(head.Summary, "needs you") {
		t.Errorf("the parent's heading should count the child's waiting agent: %q warn %v", head.Summary, head.Warn)
	}
	r.s.setFolded(parent.ID, true)
	for _, row := range r.s.AgentRows() {
		if row.ProjectID == sub.ID {
			t.Errorf("a folded parent still shows its child's row %q", row.Name)
		}
	}
	// Opening the child (W, Enter on the parent, m) opens the parent too.
	r.s.setFolded(sub.ID, false)
	if projectOf(r.s, "claude:in-sub") != sub.ID {
		t.Error("opening a child left its parent folded")
	}
}

// With no project inside another, the list is exactly as before: the open
// project first, the others by name, every level 0.
func TestNoNestingKeepsTheFlatOrder(t *testing.T) {
	r := newFilingRig(t)
	groupPoll(r, []claudecode.Session{
		groupSession("a1", r.alpha.Path, claudecode.StateWorking),
		groupSession("b1", r.beta.Path, claudecode.StateWorking),
	})
	got := groupHeadings(r.s)
	if len(got) < 2 || got[0] != r.alpha.ID || got[1] != r.beta.ID {
		t.Errorf("headings %v", got)
	}
	for _, h := range got {
		if strings.HasPrefix(h, ">") {
			t.Errorf("a nested heading without nesting: %v", got)
		}
	}
}

// The m list shows a child indented under its parent.
func TestFilingListIndentsChildren(t *testing.T) {
	r, parent, sub, _ := startProjectRig(t)
	sess := r.outsideSession("term-1", "scratch")
	groupPoll(r, []claudecode.Session{sess})
	r.s.agents.TmuxNames = map[string]string{"term-1": "scratch"}
	p := r.s.filingChoices(Row{Key: "claude:term-1", TmuxName: "scratch", Name: "scratch"})
	at := map[string]int{}
	for i, c := range p.Choices {
		at[c.Name] = i
	}
	pi, okP := at[parent.Name]
	si, okS := at["  "+sub.Name]
	if !okP || !okS || si != pi+1 {
		t.Errorf("want %q then %q indented right under it, got %+v", parent.Name, sub.Name, p.Choices)
	}
}
