package agentsview

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// The search for a stale record's new process (agents_repair.go). A
// lead's record once still named pane %316 (pid 76500) while the
// agent ran as pid 89033 in pane %342, and :close refused it. A record may
// follow the new process only when that process provably is the agent.

const staleStart = "Fri Nov 27 08:55:01 2026"

// staleRig is an agent Arbor started in project alpha's folder, recorded as
// pid 100 (gone) in conversation conv, and the live process 900 it runs as
// now: in pane %9 of its own tmux session "head" (tagged with alpha), in its
// folder, started with Arbor's prompt file for it.
type staleRig struct {
	in       repairInput
	node     staleNode
	cards    map[int]claudecode.Card
	sessions []claudecode.Session
	tm       tmuxResult
	argv     map[int][]string
	reads    int // command-line reads
	procs    *fakeProcs
	now      time.Time
}

func newStaleRig(t *testing.T) *staleRig {
	t.Helper()
	home, dir, arbor := t.TempDir(), t.TempDir(), t.TempDir()
	prompts := filepath.Join(arbor, "projects", "alpha-1", "prompts")
	r := &staleRig{
		node: staleNode{ID: "1.2", ProjectID: "alpha-1", ResumeID: "conv", Dir: dir, Session: "head", PID: 100,
			Start: "Fri Nov 27 08:29:42 2026", Prompts: prompts},
		cards: map[int]claudecode.Card{},
		tm:    tmuxResult{Ok: true, Names: map[string]string{}, Panes: map[string]string{}, Projects: map[string]string{}, Own: "arbor"},
		procs: &fakeProcs{starts: map[int]string{}},
		now:   time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC),
	}
	r.argv = map[int][]string{900: {"claude", "--model", "opus", "--append-system-prompt-file", filepath.Join(prompts, "head-989c70.md"),
		"--name", "arbor-a1", "--resume", "conv"}}
	r.in = repairInput{home: home, ps: r.procs.ps, tried: map[string]time.Time{}, argv: func(pid int) ([]string, error) {
		r.reads++
		if a, ok := r.argv[pid]; ok {
			return a, nil
		}
		return nil, os.ErrNotExist
	}}
	r.listed(900, "conv", dir, "%9", "head", "interactive")
	r.tm.Projects["term-900"] = "alpha-1"
	return r
}

// listed puts a live card, and its listing in a tmux pane of session name.
func (r *staleRig) listed(pid int, sid, cwd, pane, name, kind string) {
	r.cards[pid] = claudecode.Card{PID: pid, SessionID: sid, Cwd: cwd, ProcStart: staleStart, Kind: kind, Tmux: name + ":@1." + pane}
	id := "term-" + strconv.Itoa(pid)
	r.sessions = append(r.sessions, claudecode.Session{ID: id, PID: pid, SessionID: sid, Cwd: cwd, Kind: claudecode.KindInteractive})
	r.tm.Names[id], r.tm.Panes[id] = name, pane
	r.procs.starts[pid] = staleStart
}

func (r *staleRig) find() (LiveProcess, bool) {
	r.in.nodes = []staleNode{r.node}
	found, tried := findRestarted(r.in, r.cards, r.sessions, r.tm, map[int]string{}, map[int]bool{100: true}, r.now)
	r.in.tried = tried
	f, ok := found[repairKey(r.node.ProjectID, r.node.ID)]
	return f.Process, ok
}

func TestAStaleRecordFindsTheOneProcessItsAgentRunsAsNow(t *testing.T) {
	r := newStaleRig(t)
	p, ok := r.find()
	if want := (LiveProcess{Session: "head", Pane: "%9", PID: 900, Start: staleStart}); !ok || p != want {
		t.Fatalf("got %+v %v, want %+v", p, ok, want)
	}
	// With no prompt file, its --name in a session tagged with this project.
	r.argv[900] = []string{"claude", "--name", "head", "--resume", "conv"}
	if _, ok := r.find(); !ok {
		t.Error("the agent's own --name in its tagged session was not taken")
	}
	r.node.Title = "arbor-a1"
	r.argv[900] = []string{"claude", "--name", "arbor-a1", "--resume", "conv"}
	if _, ok := r.find(); !ok {
		t.Error("the agent's title as --name was not taken")
	}
}

// A conversation that went on by a /clear is followed, as a resume follows it.
func TestAStaleRecordFollowsAClearedConversation(t *testing.T) {
	r := newStaleRig(t)
	c := r.cards[900]
	c.SessionID = "conv-2"
	r.cards[900] = c
	sdir := claudeSessionDir(r.in.home, r.node.Dir)
	if err := os.MkdirAll(sdir, 0o700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(sdir, "conv.jsonl"), "{}"+"\n")
	putFile(t, filepath.Join(sdir, "conv-2.jsonl"), `{"type":"derived-from","sessionId":"conv-2","sessions":[{"id":"conv","via":"clear"}]}`+"\n")
	if p, ok := r.find(); !ok || p.PID != 900 {
		t.Errorf("got %+v %v, want pid 900", p, ok)
	}
}

func TestAStaleRecordAdoptsNothingAmbiguousOrForeign(t *testing.T) {
	for name, change := range map[string]func(r *staleRig){
		"two processes in the conversation": func(r *staleRig) { r.listed(901, "conv", r.node.Dir, "%10", "head-2", "interactive") },
		// a background claude -p --resume in the conversation makes it two
		// processes too.
		"a background process in the conversation": func(r *staleRig) { r.listed(902, "conv", r.node.Dir, "%11", "bg", "background") },
		"no card":                func(r *staleRig) { r.cards = map[int]claudecode.Card{} },
		"another folder":         func(r *staleRig) { setCard(r, func(c *claudecode.Card) { c.Cwd = os.TempDir() }) },
		"another conversation":   func(r *staleRig) { setCard(r, func(c *claudecode.Card) { c.SessionID = "other" }) },
		"not in a tmux pane":     func(r *staleRig) { r.tm.Panes = map[string]string{} },
		"in Arbor's own session": func(r *staleRig) { r.tm.Own = "head" },
		"the card names another pane": func(r *staleRig) {
			setCard(r, func(c *claudecode.Card) { c.Tmux = "head:@1.%44" })
		},
		// a card that names no pane can't be paired with the listing's pane.
		"the card names no pane": func(r *staleRig) { setCard(r, func(c *claudecode.Card) { c.Tmux = "" }) },
		// shown beside another Arbor window, the pane is in that window's
		// session; its home can't be proven from the listing.
		"in another Arbor window's session": func(r *staleRig) { r.tm.Names["term-900"] = "arbor-2" },
		"the card started in another session": func(r *staleRig) {
			setCard(r, func(c *claudecode.Card) { c.Tmux = "elsewhere:@1.%9" })
		},
		"the process ended since the cards were read": func(r *staleRig) { r.procs.kill(900) },
		"a prompt file Arbor did not write for this project": func(r *staleRig) {
			r.argv[900] = []string{"claude", "--append-system-prompt-file", "/somewhere/else/prompts/head.md", "--resume", "conv"}
		},
		// a foreign prompt file refuses even with the agent's --name.
		"another project's prompt file with the agent's --name": func(r *staleRig) {
			other := filepath.Join(filepath.Dir(filepath.Dir(r.node.Prompts)), "beta-1", "prompts", "head.md")
			r.argv[900] = []string{"claude", "--append-system-prompt-file", other, "--name", "head", "--resume", "conv"}
		},
		// --name alone needs the session's project tag.
		"--name in a session not tagged with this project": func(r *staleRig) {
			r.argv[900] = []string{"claude", "--name", "head", "--resume", "conv"}
			delete(r.tm.Projects, "term-900")
		},
		"--name in a session tagged with another project": func(r *staleRig) {
			r.argv[900] = []string{"claude", "--name", "head", "--resume", "conv"}
			r.tm.Projects["term-900"] = "beta-1"
		},
		"another --name":             func(r *staleRig) { r.argv[900] = []string{"claude", "--name", "mine", "--resume", "conv"} },
		"a plain claude":             func(r *staleRig) { r.argv[900] = []string{"claude", "--resume", "conv"} },
		"an unreadable command line": func(r *staleRig) { delete(r.argv, 900) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newStaleRig(t)
			change(r)
			if p, ok := r.find(); ok {
				t.Errorf("adopted %+v", p)
			}
		})
	}
}

func setCard(r *staleRig, f func(c *claudecode.Card)) {
	c := r.cards[900]
	f(&c)
	r.cards[900] = c
}

// After a poll whose tmux read failed the poll judges no
// record at all, and the last answer is dropped.
func TestAPollWithAFailedTmuxReadRepairsNothing(t *testing.T) {
	s, h, alpha, _ := newState(t)
	n, err := h.tree.AddAgentNode(tree.RootID, "head", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ResumeID, n.Process.TmuxPID = "conv", 100
	found := map[string]repairFound{repairKey(alpha.ID, n.ID): {ProjectID: alpha.ID, ResumeID: "conv", OldPID: 100, Process: LiveProcess{Session: "head", Pane: "%9", PID: 900, Start: staleStart}}}
	s.agents.restore.take(ClaudePollMsg{Repairs: found, RepairsRead: true})
	if p, ok := s.RestartedProcessOf(alpha.ID, n); !ok || p.PID != 900 {
		t.Fatalf("got %+v %v", p, ok)
	}
	s.agents.restore.take(ClaudePollMsg{}) // tmux could not be asked
	if _, ok := s.RestartedProcessOf(alpha.ID, n); ok {
		t.Error("an answer survived a poll whose tmux read failed")
	}
	// An answer is only for the record as the poll saw it.
	s.agents.restore.take(ClaudePollMsg{Repairs: found, RepairsRead: true})
	n.Process.TmuxPID = 300
	if _, ok := s.RestartedProcessOf(alpha.ID, n); ok {
		t.Error("an answer for another recorded process was given")
	}
}

// A refused candidate is not read again on every poll, only
// once repairRetry has passed or when the candidate changes.
func TestARefusedCandidateIsNotReadAgainOnEveryPoll(t *testing.T) {
	r := newStaleRig(t)
	r.argv[900] = []string{"claude", "--name", "mine", "--resume", "conv"}
	for i := 0; i < 5; i++ {
		if _, ok := r.find(); ok {
			t.Fatal("adopted a foreign candidate")
		}
	}
	if r.reads != 1 {
		t.Fatalf("the command line was read %d times in five polls, want once", r.reads)
	}
	r.now = r.now.Add(repairRetry)
	r.find()
	if r.reads != 2 {
		t.Errorf("not read again after %v: %d reads", repairRetry, r.reads)
	}
	// Another candidate process is read at once.
	r.cards = map[int]claudecode.Card{}
	r.sessions = nil
	r.listed(950, "conv", r.node.Dir, "%9", "head", "interactive")
	r.tm.Projects["term-950"] = "alpha-1"
	r.find()
	if r.reads != 3 {
		t.Errorf("a new candidate was not read: %d reads", r.reads)
	}
}

// Node ids repeat across projects: two stale records at the same position in
// two projects each find their own new process, and neither answer hides the
// other's.
func TestStaleRecordsAtTheSamePositionInTwoProjectsBothFindTheirProcess(t *testing.T) {
	r := newStaleRig(t)
	dir2 := t.TempDir()
	second := staleNode{ID: r.node.ID, ProjectID: "beta-1", ResumeID: "conv2", Dir: dir2, Session: "head2", PID: 101,
		Start: "Fri Nov 27 08:29:42 2026"}
	r.listed(901, "conv2", dir2, "%10", "head2", "interactive")
	r.tm.Projects["term-901"] = "beta-1"
	r.argv[901] = []string{"claude", "--name", "head2", "--resume", "conv2"}
	r.in.nodes = []staleNode{r.node, second}
	found, _ := findRestarted(r.in, r.cards, r.sessions, r.tm, map[int]string{}, map[int]bool{100: true, 101: true}, r.now)
	a, okA := found[repairKey(r.node.ProjectID, r.node.ID)]
	b, okB := found[repairKey(second.ProjectID, second.ID)]
	if !okA || !okB || a.Process.PID != 900 || b.Process.PID != 901 {
		t.Fatalf("found %+v, want 900 for %s and 901 for %s at the same position", found, r.node.ProjectID, second.ProjectID)
	}
}
