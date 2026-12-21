package agentsview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTurnReadsOfRawStates(t *testing.T) {
	claude := map[claudecode.State]turnRead{
		claudecode.StateWorking: turnWorking, claudecode.StateIdle: turnIdle, claudecode.StateNeedsYou: turnNeedsYou,
		claudecode.StateDone: turnEnded, claudecode.StateFailed: turnEnded, claudecode.StateStopped: turnEnded,
		claudecode.StateUnknown: turnUnread, "": turnUnread,
	}
	for s, want := range claude {
		if got := claudeTurnRead(s); got != want {
			t.Errorf("claude %q reads %d, want %d", s, got, want)
		}
	}
	screen := map[CodexState]turnRead{CodexWorking: turnWorking, CodexIdle: turnIdle, CodexNeedsYou: turnNeedsYou, CodexStarting: turnUnread, "": turnUnread}
	for s, want := range screen {
		if got := screenTurnRead(s); got != want {
			t.Errorf("screen %q reads %d, want %d", s, got, want)
		}
	}
}

func TestTurnStepPollSequences(t *testing.T) {
	reads := map[byte]turnRead{'w': turnWorking, 'i': turnIdle, 'n': turnNeedsYou, 'u': turnUnread, 'e': turnEnded}
	cases := []struct {
		name  string
		polls string
		every time.Duration
		want  []string
	}{
		{"starting, unread and unknown never open", "uuuuii", 0, nil},
		{"idle alone opens nothing", "iiii", 0, nil},
		{"needs-you mid-turn keeps it open", "wnnwii", 0, []string{"start@0", "end@5"}},
		{"needs-you then idle closes at the second idle", "wwnii", 0, []string{"start@0", "end@4"}},
		{"a flicker of idle does not close", "wiwii", 0, []string{"start@0", "end@4"}},
		{"unread between two idles neither opens nor closes", "wwiui", 0, []string{"start@0", "end@4"}},
		{"one-poll turn is labelled", "wii", 0, []string{"start@0", "end@2 [may include a short earlier turn]"}},
		{"an ended state closes at once", "wwe", 0, []string{"start@0", "end@2"}},
		{"leaving the list closes after three missed polls", "ww---", 0, []string{"start@0", "end@4"}},
		{"a one-poll blip leaves the turn open", "ww-wii", 0, []string{"start@0", "end@5"}},
		{"two missed polls leave the turn open", "ww--wii", 0, []string{"start@0", "end@6"}},
		{"three unread polls are not labelled", "wwuuuii", 0, []string{"start@0", "end@6"}},
		{"a long unread stretch labels the turn", "wwuuuuii", time.Minute, []string{"start@0", "end@7 [state unread for 5 min] unclear"}},
		{"two turns", "wwiiwwii", 0, []string{"start@0", "end@3", "start@4", "end@7"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			every := c.every
			if every == 0 {
				every = 3 * time.Second
			}
			at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
			ag := turnAgents{}
			var got []string
			for i := 0; i < len(c.polls); i++ {
				var seen []turnSeen
				if c.polls[i] != '-' {
					seen = []turnSeen{{Key: "claude:a", Name: "fa", Dir: "/w/repo", Read: reads[c.polls[i]]}}
				}
				for _, e := range ag.step(seen, at.Add(time.Duration(i)*every)) {
					s := fmt.Sprintf("%s@%d", e.Edge, int(e.At.Sub(at)/every))
					if len(e.Notes) > 0 {
						s += " [" + strings.Join(e.Notes, "; ") + "]"
					}
					if e.Unclear {
						s += " unclear"
					}
					if e.Name != "fa" || e.Dir != "/w/repo" {
						t.Errorf("edge %+v", e)
					}
					got = append(got, s)
				}
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("polls %q gave %q, want %q", c.polls, got, c.want)
			}
		})
	}
}

func TestTurnReadsLeaveOutRemoteRowsHeadingsAndWorkers(t *testing.T) {
	working := &claudecode.Session{ID: "a", State: claudecode.StateWorking, Cwd: "/w/a"}
	rows := []Row{
		{Key: "", Head: true},
		{Key: "claude:a", Session: working},
		{Key: "claude:r", Session: &claudecode.Session{ID: "r", State: claudecode.StateWorking, Cwd: "/w/r"}, Remote: &RemoteRef{Machine: "far", ID: "r"}},
		{Key: "claude:w", Session: &claudecode.Session{ID: "w", State: claudecode.StateWorking, Cwd: "/w/w"}, Worker: true},
		{Key: "codex:c", TmuxName: "c", PaneDir: "/w/c"},
		{Key: "opencode:o", TmuxName: "o", PaneDir: "/w/o"},
		{Key: "claude:rel", Session: &claudecode.Session{ID: "rel", State: claudecode.StateWorking, Cwd: "rel"}},
	}
	panes := map[string]turnRead{"codex:c": turnWorking, "opencode:o": turnUnread}
	dirOf := func(r Row) string {
		if r.Session != nil {
			return r.Session.Cwd
		}
		return r.PaneDir
	}
	got := turnReadsOf(rows, false, panes, dirOf)
	want := []turnSeen{
		{Key: "claude:a", Name: "claude:a", Dir: "/w/a", Read: turnWorking},
		{Key: "codex:c", Name: "codex:c", Dir: "/w/c", Read: turnWorking},
		{Key: "opencode:o", Name: "opencode:o", Dir: "/w/o", Read: turnUnread},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reads = %+v\nwant %+v", got, want)
	}
	if got := turnReadsOf(rows[:2], true, panes, dirOf); len(got) != 1 || got[0].Read != turnUnread {
		t.Errorf("a failed Claude list reads %+v, want unread", got)
	}
}

func TestTurnJobsMergeKeepingLabels(t *testing.T) {
	end := func(who string, notes ...string) *turnJob {
		return &turnJob{edge: workspace.TurnEdgeEnd, trigger: who, agents: map[string]string{"claude:" + who: who}, notes: notes}
	}
	start := func(who string) *turnJob {
		return &turnJob{edge: workspace.TurnEdgeStart, trigger: who, agents: map[string]string{"claude:" + who: who}}
	}
	m := mergeTurnJobs(end("fa", "x"), end("fb", "y"))
	if m.edge != workspace.TurnEdgeEnd || m.trigger != "fb" || !reflect.DeepEqual(m.names(), []string{"fa", "fb"}) || !reflect.DeepEqual(m.notes, []string{"x", "y"}) || m.foldedGap {
		t.Errorf("end+end = %+v", m)
	}
	if m := mergeTurnJobs(start("fa"), end("fa")); m.edge != workspace.TurnEdgeEnd || !m.foldedGap {
		t.Errorf("start+end = %+v, want an end that folded a gap", m)
	}
	if m := mergeTurnJobs(end("fa"), start("fb")); m.edge != workspace.TurnEdgeEnd || m.trigger != "fa" || m.foldedGap || len(m.agents) != 2 {
		t.Errorf("end+start = %+v", m)
	}
	if m := mergeTurnJobs(start("fa"), start("fb")); m.edge != workspace.TurnEdgeStart {
		t.Errorf("start+start = %+v", m)
	}
}

type fakeTurnGit struct {
	mu       sync.Mutex
	roots    map[string]string
	ids      map[string]string
	log      []string
	dirty    map[string]bool
	refuse   map[string]error
	baseGone bool
	n        int
	refs     map[string]string
	records  map[string]bool
	block    chan struct{}
	active   int
	most     int
	resolved map[string]int
	listed   []string
}

func newFakeTurnGit(roots map[string]string) *fakeTurnGit {
	return &fakeTurnGit{roots: roots, ids: map[string]string{}, dirty: map[string]bool{}, refuse: map[string]error{},
		refs: map[string]string{}, records: map[string]bool{}, resolved: map[string]int{}}
}

func (f *fakeTurnGit) note(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, s)
}

func (f *fakeTurnGit) logged() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.log...)
}

func (f *fakeTurnGit) RepoRoot(_ context.Context, dir string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolved[dir]++
	if r, ok := f.roots[dir]; ok {
		return r, nil
	}
	return "", errors.New("that folder is not a git work tree")
}

func (f *fakeTurnGit) WorktreeRoots(context.Context, string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listed == nil {
		return nil, errors.New("git could not answer in that folder")
	}
	return append([]string(nil), f.listed...), nil
}

func (f *fakeTurnGit) RepoID(root string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id := f.ids[root]; id != "" {
		return id, nil
	}
	return "repo1", nil
}

func (f *fakeTurnGit) OpenStore(context.Context, string, string) (turnStore, error) { return f, nil }

func (f *fakeTurnGit) ListTurnRefs() ([]string, error) {
	f.note("list")
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for r := range f.refs {
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeTurnGit) DeleteTurnRefs(refs []string) error {
	f.note("delete " + strings.Join(refs, " "))
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range refs {
		delete(f.refs, r)
	}
	return nil
}

func (f *fakeTurnGit) HasRecord(c string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.records[c], nil
}

func (f *fakeTurnGit) Capture(_ context.Context, root, prev string) (*gitwork.TurnCapture, error) {
	f.mu.Lock()
	if err := f.refuse[root]; err != nil {
		f.mu.Unlock()
		return nil, err
	}
	if prev != "" && f.baseGone {
		f.baseGone = false
		f.mu.Unlock()
		return nil, gitwork.ErrTurnsBaseGone
	}
	f.active++
	if f.active > f.most {
		f.most = f.active
	}
	block := f.block
	f.log = append(f.log, "capture "+root+" "+prev)
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active--
	f.n++
	now := time.Now()
	c := &gitwork.TurnCapture{Base: fmt.Sprintf("base%d", f.n), Start: now, End: now}
	if prev == "" {
		return c, nil
	}
	if f.dirty[root] {
		f.dirty[root] = false
		c.Changes = []gitwork.TurnChange{{Path: "a.go", AfterMode: "100644", After: "blob"}}
	}
	c.Record = fmt.Sprintf("rec%d", f.n)
	f.records[c.Record] = true
	return c, nil
}

func (f *fakeTurnGit) UpdateTurnRef(_ context.Context, ref, record string) error {
	f.note("update " + ref)
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.refs[ref]; ok {
		return errors.New("the ref already exists")
	}
	f.refs[ref] = record
	return nil
}

func (f *fakeTurnGit) GC(context.Context) error {
	f.note("gc")
	return nil
}

type turnRig struct {
	ws *workspace.Workspace
	f  *fakeTurnGit
	e  *turnEngine
}

func newTurnRig(t *testing.T, roots map[string]string) *turnRig {
	t.Helper()
	ws := workspace.Open(t.TempDir())
	f := newFakeTurnGit(roots)
	return &turnRig{ws: ws, f: f, e: newTurnEngine(ws, f)}
}

func (r *turnRig) edge(edge, key, name, dir string) turnEdge {
	return turnEdge{Key: key, Name: name, Dir: dir, Edge: edge, At: time.Now()}
}

func (r *turnRig) send(edges ...turnEdge) {
	var seen []turnSeen
	for _, e := range edges {
		seen = append(seen, turnSeen{Key: e.Key, Name: e.Name, Dir: e.Dir})
	}
	if cmd := r.e.take(context.Background(), seen, edges); cmd != nil {
		cmd()
	}
}

func (r *turnRig) start(key, name, dir string) {
	r.send(r.edge(workspace.TurnEdgeStart, key, name, dir))
}

func (r *turnRig) end(key, name, dir string, notes ...string) {
	e := r.edge(workspace.TurnEdgeEnd, key, name, dir)
	e.Notes = notes
	r.send(e)
}

func (r *turnRig) entries(t *testing.T, root string) []workspace.TurnEntry {
	t.Helper()
	tl, err := r.ws.ReadTimeline("repo1")
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range tl.Trees {
		if tr.Root == root {
			return tr.Turns
		}
	}
	return nil
}

func describe(es []workspace.TurnEntry) []string {
	var out []string
	for _, e := range es {
		s := fmt.Sprintf("%d %s %s/%s %s %v", e.Seq, e.Kind, e.Trigger.Agent, e.Trigger.Edge, e.Attribution, e.Working)
		if e.Record != "" {
			s += " rec"
		}
		if len(e.Notes) > 0 {
			s += " [" + strings.Join(e.Notes, "; ") + "]"
		}
		out = append(out, s)
	}
	return out
}

func TestTurnsOfTwoAgentsInNestedFoldersOfOneWorkTreeAreShared(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo", "/w/repo/sub": "/w/repo", "/w/repo/nested": "/w/repo/nested"})
	r.start("claude:a", "fa", "/w/repo")
	r.start("claude:b", "fb", "/w/repo/sub")
	r.start("claude:c", "fc", "/w/repo/nested")
	r.end("claude:a", "fa", "/w/repo")
	r.end("claude:b", "fb", "/w/repo/sub")
	r.end("claude:c", "fc", "/w/repo/nested")
	got := describe(r.entries(t, "/w/repo"))
	want := []string{"1 turn fa/end shared [fa fb] rec", "2 turn fb/end shared [fb] rec"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("outer work tree:\n%q\nwant\n%q", got, want)
	}
	if got := describe(r.entries(t, "/w/repo/nested")); !reflect.DeepEqual(got, []string{"1 turn fc/end only [fc] rec"}) {
		t.Errorf("a nested repository is a work tree of its own: %q", got)
	}
}

func TestTurnsGapEntryForChangesWhileNoAgentWorked(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo"})
	r.start("claude:a", "fa", "/w/repo")
	r.end("claude:a", "fa", "/w/repo")
	r.start("claude:a", "fa", "/w/repo")
	r.end("claude:a", "fa", "/w/repo")
	r.f.dirty["/w/repo"] = true
	r.start("claude:b", "fb", "/w/repo")
	r.end("claude:b", "fb", "/w/repo", "may include a short earlier turn")
	got := describe(r.entries(t, "/w/repo"))
	want := []string{
		"1 turn fa/end only [fa] rec",
		"2 turn fa/end only [fa] rec",
		"3 gap fb/start unclear [] rec [changed while no agent was working]",
		"4 turn fb/end only [fb] rec [may include a short earlier turn]",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("timeline:\n%q\nwant\n%q", got, want)
	}
	for _, e := range r.entries(t, "/w/repo") {
		if e.Ref != gitwork.TurnRefName("/w/repo", e.Seq) || r.f.refs[e.Ref] != e.Record {
			t.Errorf("entry %d ref %q record %q, store has %q", e.Seq, e.Ref, e.Record, r.f.refs[e.Ref])
		}
	}
}

func TestTurnsOnlyTheLockHolderCaptures(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo"})
	other, ok, err := r.ws.HoldTurnsLock()
	if err != nil || !ok {
		t.Fatalf("the other window's lock: %v %v", ok, err)
	}
	r.start("claude:a", "fa", "/w/repo")
	r.end("claude:a", "fa", "/w/repo")
	if log := r.f.logged(); len(log) != 0 {
		t.Fatalf("a window without turns.lock touched the store: %q", log)
	}
	if es := r.entries(t, "/w/repo"); len(es) != 0 {
		t.Fatalf("a window without turns.lock wrote %q", describe(es))
	}
	other.Release()
	r.start("claude:a", "fa", "/w/repo")
	r.end("claude:a", "fa", "/w/repo")
	if got := describe(r.entries(t, "/w/repo")); len(got) != 1 {
		t.Errorf("after the lock came free: %q", got)
	}
}

func TestTurnsRepairRunsBeforeTheFirstCapture(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo"})
	leftover := gitwork.TurnRefName("/w/repo", 1)
	r.f.refs[leftover] = "rec-cut-short"
	r.start("claude:a", "fa", "/w/repo")
	r.end("claude:a", "fa", "/w/repo")
	log := r.f.logged()
	want := []string{"list", "delete " + leftover, "capture /w/repo ", "capture /w/repo base1", "update " + leftover}
	if !reflect.DeepEqual(log, want) {
		t.Errorf("store calls:\n%q\nwant\n%q", log, want)
	}
	if got := describe(r.entries(t, "/w/repo")); !reflect.DeepEqual(got, []string{"1 turn fa/end only [fa] rec"}) {
		t.Errorf("timeline %q", got)
	}
}

func TestTurnsQueueOneRunningOnePendingMerged(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo"})
	r.start("claude:a", "fa", "/w/repo")
	r.f.block = make(chan struct{})
	done := make(chan struct{})
	first := r.e.take(context.Background(), nil, []turnEdge{r.edge(workspace.TurnEdgeEnd, "claude:a", "fa", "/w/repo")})
	if first == nil {
		t.Fatal("no pump for an end")
	}
	go func() {
		first()
		close(done)
	}()
	waitFor(t, func() bool {
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		return r.f.active == 1
	})
	b := r.edge(workspace.TurnEdgeStart, "claude:b", "fb", "/w/repo")
	bEnd := r.edge(workspace.TurnEdgeEnd, "claude:b", "fb", "/w/repo")
	bEnd.Notes = []string{"state unread for 4 min"}
	bEnd.Unclear = true
	aStart := r.edge(workspace.TurnEdgeStart, "claude:a", "fa", "/w/repo")
	aEnd := r.edge(workspace.TurnEdgeEnd, "claude:a", "fa", "/w/repo")
	aEnd.Notes = []string{"may include a short earlier turn"}
	for _, ed := range []turnEdge{b, aStart, bEnd, aEnd} {
		if cmd := r.e.take(context.Background(), nil, []turnEdge{ed}); cmd != nil {
			t.Fatal("a second pump while one runs")
		}
	}
	r.e.mu.Lock()
	tr := r.e.trees["/w/repo"]
	pending := *tr.job
	running := tr.running
	r.e.mu.Unlock()
	if !running || pending.edge != workspace.TurnEdgeEnd || !reflect.DeepEqual(pending.names(), []string{"fa", "fb"}) ||
		!reflect.DeepEqual(pending.notes, []string{"state unread for 4 min", "may include a short earlier turn"}) || !pending.unclear {
		t.Errorf("pending = %+v (running %v)", pending, running)
	}
	close(r.f.block)
	<-done
	got := describe(r.entries(t, "/w/repo"))
	want := []string{"1 turn fa/end only [fa] rec", "2 turn fa/end shared [fa fb] rec [state unread for 4 min; may include a short earlier turn; may include changes made while no agent was working]"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("timeline:\n%q\nwant\n%q", got, want)
	}
}

func TestTurnsAtMostTwoCapturesAtOnce(t *testing.T) {
	roots := map[string]string{"/w/a": "/w/a", "/w/b": "/w/b", "/w/c": "/w/c"}
	r := newTurnRig(t, roots)
	r.f.block = make(chan struct{})
	var edges []turnEdge
	var seen []turnSeen
	for _, d := range []string{"/w/a", "/w/b", "/w/c"} {
		edges = append(edges, r.edge(workspace.TurnEdgeStart, "claude:"+d, "f"+d, d))
		seen = append(seen, turnSeen{Key: "claude:" + d, Dir: d})
	}
	cmd := r.e.take(context.Background(), seen, edges)
	done := make(chan struct{})
	go func() {
		cmd()
		close(done)
	}()
	waitFor(t, func() bool {
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		return r.f.active == 2
	})
	time.Sleep(50 * time.Millisecond)
	close(r.f.block)
	<-done
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	if r.f.most != 2 || r.f.n != 3 {
		t.Errorf("at most %d captures at once, %d in all; want 2 and 3", r.f.most, r.f.n)
	}
}

func TestTurnsRefusalsAreRecordedOncePerFolder(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/sparse": "/w/sparse"})
	r.f.refuse["/w/sparse"] = gitwork.ErrTurnsSparse
	s := &State{}
	s.agents.turns = &turnWatch{agents: turnAgents{}, engine: r.e}
	for i := 0; i < 3; i++ {
		r.start("claude:a", "fa", "/w/plain")
		r.end("claude:a", "fa", "/w/plain")
		r.start("claude:s", "fs", "/w/sparse")
		r.end("claude:s", "fs", "/w/sparse")
	}
	if n := r.f.resolved["/w/plain"]; n != 1 {
		t.Errorf("a folder that is not a work tree was looked up %d times", n)
	}
	if why := s.turnsRefusal("/w/plain"); !strings.Contains(why, "not a git work tree") {
		t.Errorf("plain folder refusal = %q", why)
	}
	if why := s.turnsRefusal("/w/sparse"); why != gitwork.ErrTurnsSparse.Error() {
		t.Errorf("sparse refusal = %q", why)
	}
	if es := r.entries(t, "/w/sparse"); len(es) != 0 {
		t.Errorf("a refused work tree got %q", describe(es))
	}
}

func TestTurnsBaseGoneTakesANewBaseline(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo"})
	r.start("claude:a", "fa", "/w/repo")
	r.f.baseGone = true
	r.end("claude:a", "fa", "/w/repo")
	r.start("claude:a", "fa", "/w/repo")
	r.end("claude:a", "fa", "/w/repo")
	got := describe(r.entries(t, "/w/repo"))
	want := []string{"1 turn fa/end unclear [fa] [the snapshot before this turn was gone, so this turn has no diff]", "2 turn fa/end only [fa] rec"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("timeline:\n%q\nwant\n%q", got, want)
	}
}

func TestTurnsSweepDropsOnlyWorktreesGitNoLongerLists(t *testing.T) {
	away := filepath.Join(t.TempDir(), "away")
	live := t.TempDir()
	if err := os.Mkdir(away, 0o700); err != nil {
		t.Fatal(err)
	}
	r := newTurnRig(t, map[string]string{away: away, live: live})
	r.start("claude:a", "fa", away)
	r.end("claude:a", "fa", away)
	r.start("claude:b", "fb", live)
	r.end("claude:b", "fb", live)
	if err := os.Remove(away); err != nil {
		t.Fatal(err)
	}
	sweep := func() {
		r.e.mu.Lock()
		r.e.lastSweep = time.Time{}
		r.e.mu.Unlock()
		r.send()
	}
	sweep()
	if len(r.entries(t, away)) != 1 {
		t.Fatal("history dropped when git could not be asked")
	}
	r.f.mu.Lock()
	r.f.listed = []string{live, away}
	r.f.mu.Unlock()
	sweep()
	if len(r.entries(t, away)) != 1 {
		t.Fatal("history dropped for an unreachable folder git still lists")
	}
	r.f.mu.Lock()
	r.f.listed = []string{live}
	r.f.mu.Unlock()
	sweep()
	if es := r.entries(t, away); len(es) != 0 {
		t.Errorf("a worktree git no longer lists keeps %q", describe(es))
	}
	if len(r.entries(t, live)) != 1 {
		t.Error("the sweep dropped a work tree git still lists")
	}
}

func TestTurnsFailedLookupIsRetriedWithABackoff(t *testing.T) {
	r := newTurnRig(t, map[string]string{})
	now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	r.e.now = func() time.Time { return now }
	s := &State{}
	s.agents.turns = &turnWatch{agents: turnAgents{}, engine: r.e}
	lookups := func() int {
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		return r.f.resolved["/w/late"]
	}
	r.start("claude:a", "fa", "/w/late")
	if lookups() != 1 || s.turnsRefusal("/w/late") == "" {
		t.Fatalf("lookups %d, refusal %q", lookups(), s.turnsRefusal("/w/late"))
	}
	now = now.Add(30 * time.Second)
	r.end("claude:a", "fa", "/w/late")
	if lookups() != 1 {
		t.Errorf("looked up again before the wait was over: %d", lookups())
	}
	now = now.Add(time.Minute)
	r.f.mu.Lock()
	r.f.roots["/w/late"] = "/w/late"
	r.f.mu.Unlock()
	r.start("claude:a", "fa", "/w/late")
	if lookups() != 2 || s.turnsWorkTree("/w/late") != "/w/late" || s.turnsRefusal("/w/late") != "" {
		t.Fatalf("after the wait: lookups %d, work tree %q, refusal %q", lookups(), s.turnsWorkTree("/w/late"), s.turnsRefusal("/w/late"))
	}
	r.end("claude:a", "fa", "/w/late")
	if got := describe(r.entries(t, "/w/late")); !reflect.DeepEqual(got, []string{"1 turn fa/end only [fa] rec"}) {
		t.Errorf("timeline %q", got)
	}
}

func TestTurnsRefusalWaitGrows(t *testing.T) {
	r := newTurnRig(t, nil)
	r.e.mu.Lock()
	defer r.e.mu.Unlock()
	var waits []time.Duration
	for i := 0; i < 7; i++ {
		r.e.refuseLocked("/w/x", "no")
		waits = append(waits, r.e.refused["/w/x"].wait)
	}
	want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 30 * time.Minute, 30 * time.Minute}
	if !reflect.DeepEqual(waits, want) {
		t.Errorf("waits %v, want %v", waits, want)
	}
}

func TestTurnsTwoAgentsWithTheSameNameAreShared(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo", "/w/repo/sub": "/w/repo"})
	r.start("claude:a", "fa", "/w/repo")
	r.start("codex:fa", "fa", "/w/repo/sub")
	r.end("claude:a", "fa", "/w/repo")
	r.end("codex:fa", "fa", "/w/repo/sub")
	got := describe(r.entries(t, "/w/repo"))
	want := []string{"1 turn fa/end shared [fa fa] rec", "2 turn fa/end shared [fa] rec"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("timeline:\n%q\nwant\n%q", got, want)
	}
}

func TestTurnsSweepKeepsAMovedAwayWorktreeAndDropsARemovedOne(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "init")
	wt := filepath.Join(base, "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "side", wt)
	ws := workspace.Open(t.TempDir())
	e := newTurnEngine(ws, nil)
	turn := func(dir string) {
		for _, edge := range []string{workspace.TurnEdgeStart, workspace.TurnEdgeEnd} {
			ed := turnEdge{Key: "claude:" + dir, Name: "fa", Dir: dir, Edge: edge, At: time.Now()}
			if cmd := e.take(context.Background(), []turnSeen{{Key: ed.Key, Dir: dir}}, []turnEdge{ed}); cmd != nil {
				cmd()
			}
		}
	}
	turn(repo)
	turn(wt)
	realRepo, _ := filepath.EvalSymlinks(repo)
	realWT, _ := filepath.EvalSymlinks(wt)
	id, err := turnRepoID(realRepo)
	if err != nil {
		t.Fatal(err)
	}
	roots := func() []string {
		tl, err := ws.ReadTimeline(id)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, tr := range tl.Trees {
			out = append(out, tr.Root)
		}
		return out
	}
	sweep := func() {
		e.mu.Lock()
		e.lastSweep = time.Time{}
		e.mu.Unlock()
		if cmd := e.take(context.Background(), nil, nil); cmd != nil {
			cmd()
		}
	}
	if got := roots(); len(got) != 2 {
		t.Fatalf("roots before %q", got)
	}
	if err := os.Rename(wt, wt+".unplugged"); err != nil {
		t.Fatal(err)
	}
	sweep()
	if got := roots(); !reflect.DeepEqual(got, []string{realRepo, realWT}) {
		t.Errorf("an unreachable worktree lost its history: %q", got)
	}
	if err := os.Rename(wt+".unplugged", wt); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "worktree", "remove", wt)
	sweep()
	if got := roots(); !reflect.DeepEqual(got, []string{realRepo}) {
		t.Errorf("a removed worktree kept its history: %q", got)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestTurnWatcherTakesTwoTurnsOfARealRepository(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "init")
	ws := workspace.Open(t.TempDir())
	e := newTurnEngine(ws, nil)
	run := func(edge string) {
		ed := turnEdge{Key: "claude:a", Name: "fa", Dir: repo, Edge: edge, At: time.Now()}
		if cmd := e.take(context.Background(), []turnSeen{{Key: "claude:a", Dir: repo}}, []turnEdge{ed}); cmd != nil {
			cmd()
		}
	}
	run(workspace.TurnEdgeStart)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(workspace.TurnEdgeEnd)
	run(workspace.TurnEdgeStart)
	if err := os.WriteFile(filepath.Join(repo, "b.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(workspace.TurnEdgeEnd)
	root, _ := filepath.EvalSymlinks(repo)
	id, err := turnRepoID(root)
	if err != nil {
		t.Fatal(err)
	}
	tl, err := ws.ReadTimeline(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.Trees) != 1 || tl.Trees[0].Root != root {
		t.Fatalf("timeline trees %+v, want one at %s", tl.Trees, root)
	}
	es := tl.Trees[0].Turns
	if len(es) != 2 {
		t.Fatalf("entries %q, want two turns", describe(es))
	}
	st := e.stores[id]
	refs, err := st.ListTurnRefs()
	if err != nil {
		t.Fatal(err)
	}
	for i, ent := range es {
		if ent.Record == "" || ent.Attribution != workspace.TurnOnly || ent.Kind != workspace.TurnKindTurn {
			t.Errorf("entry %d = %+v", i, ent)
		}
	}
	if len(refs) != 2 {
		t.Errorf("store refs %q, want two", refs)
	}
	g, err := gitwork.New(ws.Home())
	if err != nil {
		t.Fatal(err)
	}
	ts, err := g.OpenTurnStore(context.Background(), id, root)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"a.txt", "b.txt"} {
		stats, _, err := ts.DiffTurnStat(context.Background(), es[i].Record)
		if err != nil || len(stats) != 1 || stats[0].Path != want {
			t.Errorf("turn %d files %+v (%v), want %s", i+1, stats, err, want)
		}
	}
}

func TestTurnRepoIDIsSharedByTheWorktreesOfOneRepository(t *testing.T) {
	repo := t.TempDir()
	inside, beside := repoWithWorktrees(t, repo)
	main, err := turnRepoID(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, wt := range []string{inside, beside} {
		if id, err := turnRepoID(wt); err != nil || id != main {
			t.Errorf("worktree %s has id %q (%v), want %q", wt, id, err, main)
		}
	}
	other := t.TempDir()
	gitIn(t, other, "init", "-q")
	if id, _ := turnRepoID(other); id == main || id == "" {
		t.Errorf("another repository has id %q", id)
	}
	if _, err := turnRepoID(t.TempDir()); err == nil {
		t.Error("a plain folder has a repository id")
	}
}

func TestPollHookWatchesTheAgentsRawStates(t *testing.T) {
	s, _, alpha, _ := newState(t)
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	ses := session("a1", claudecode.StateWorking)
	ses.Cwd = repo
	place(s, map[string]workspace.Project{"a1": alpha}, ses)
	cmd := s.watchTurns(ClaudePollMsg{At: time.Now(), Sessions: []claudecode.Session{ses}})
	if cmd == nil {
		t.Fatal("no command for a working agent in a repository")
	}
	cmd()
	root, _ := filepath.EvalSymlinks(repo)
	if got := s.turnsWorkTree(repo); got != root {
		t.Errorf("work tree of %s = %q, want %q", repo, got, root)
	}
	if a := s.agents.turns.agents["claude:a1"]; a == nil || !a.open {
		t.Errorf("the working agent has no open turn: %+v", a)
	}
	s.handlePoll(ClaudePollMsg{At: time.Now(), Sessions: []claudecode.Session{ses}, Groups: map[string]SessionGroup{"a1": {ProjectID: alpha.ID, Found: true}}})
	if a := s.agents.turns.agents["claude:a1"]; a == nil || a.working != 2 {
		t.Errorf("the poll did not reach the watcher: %+v", a)
	}
}

func TestDiffCompanyIsEveryAgentInTheSameWorkTree(t *testing.T) {
	r := sharedRig(t)
	dir := r.node.ClaudeCwd
	sub, nested := filepath.Join(dir, "sub"), filepath.Join(dir, "nested")
	a := &r.s.agents
	a.Sessions = append(a.Sessions,
		claudecode.Session{ID: "B1", Name: "bee", Cwd: sub, Kind: claudecode.KindInteractive, State: claudecode.StateWorking},
		claudecode.Session{ID: "C1", Name: "cee", Cwd: nested, Kind: claudecode.KindInteractive, State: claudecode.StateWorking})
	a.Groups["B1"], a.Groups["C1"] = a.Groups["A1"], a.Groups["A1"]
	e := newTurnEngine(r.s.host.Workspace(), newFakeTurnGit(nil))
	e.roots[dir], e.roots[sub], e.roots[nested] = dir, dir, nested
	a.turns = &turnWatch{agents: turnAgents{}, engine: e}
	if got := r.s.folderCompany("claude:A1", dir); !reflect.DeepEqual(got, []string{"bee"}) {
		t.Errorf("company of the agent at the top = %q, want the agent in its subfolder and not the one in a nested repository", got)
	}
	r.s.SetCursorKey("claude:A1")
	r.d(t)
	pane, ok := r.s.diffPane(120, 20)
	if !ok || !strings.Contains(pane, "work by bee") || strings.Contains(pane, "cee") {
		t.Errorf("pane (%v):\n%s", ok, pane)
	}
}

func TestTurnsAFailedTimelineWriteDropsItsRefAndKeepsTheBase(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo"})
	r.start("claude:a", "fa", "/w/repo")
	dir := filepath.Join(r.ws.TurnsDir(), "repo1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	r.end("claude:a", "fa", "/w/repo")
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if es := r.entries(t, "/w/repo"); len(es) != 0 {
		t.Fatalf("an entry was written into a read-only folder: %q", describe(es))
	}
	ref := gitwork.TurnRefName("/w/repo", 1)
	r.f.mu.Lock()
	_, left := r.f.refs[ref]
	r.f.mu.Unlock()
	if left {
		t.Fatal("the ref of the turn whose entry failed is still in the store")
	}
	r.f.mu.Lock()
	r.f.log = nil
	r.f.mu.Unlock()
	r.start("claude:a", "fa", "/w/repo")
	r.end("claude:a", "fa", "/w/repo")
	if log := r.f.logged(); len(log) == 0 || log[0] != "capture /w/repo base1" {
		t.Errorf("the next capture did not start from the base before the failed one: %q", log)
	}
	if got := describe(r.entries(t, "/w/repo")); !reflect.DeepEqual(got, []string{"1 turn fa/end only [fa] rec"}) {
		t.Errorf("timeline %q", got)
	}
}

func TestTurnStartIsFreshOnlyWhenTheAgentWasReadThePollBefore(t *testing.T) {
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	run := func(reads ...turnRead) []bool {
		ag := turnAgents{}
		var fresh []bool
		for i, rd := range reads {
			var seen []turnSeen
			if rd != 255 {
				seen = []turnSeen{{Key: "claude:a", Name: "fa", Dir: "/w/repo", Read: rd}}
			}
			for _, e := range ag.step(seen, at.Add(time.Duration(i)*3*time.Second)) {
				if e.Edge == workspace.TurnEdgeStart {
					fresh = append(fresh, e.Fresh)
				}
			}
		}
		return fresh
	}
	if got := run(turnWorking); !reflect.DeepEqual(got, []bool{false}) {
		t.Errorf("working on the first read: %v", got)
	}
	if got := run(turnIdle, turnWorking); !reflect.DeepEqual(got, []bool{true}) {
		t.Errorf("idle then working: %v", got)
	}
	if got := run(turnUnread, turnWorking); !reflect.DeepEqual(got, []bool{true}) {
		t.Errorf("starting then working: %v", got)
	}
	if got := run(turnIdle, 255, turnWorking); !reflect.DeepEqual(got, []bool{false}) {
		t.Errorf("missing the poll before: %v", got)
	}
}

func TestTurnsEditJustBeforeTheFirstWorkingReadFoldsIntoTheTurn(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo"})
	r.start("claude:a", "fa", "/w/repo")
	r.end("claude:a", "fa", "/w/repo")
	r.f.mu.Lock()
	r.f.dirty["/w/repo"] = true
	r.f.log = nil
	r.f.mu.Unlock()
	fresh := r.edge(workspace.TurnEdgeStart, "claude:a", "fa", "/w/repo")
	fresh.Fresh = true
	r.send(fresh)
	r.end("claude:a", "fa", "/w/repo")
	got := describe(r.entries(t, "/w/repo"))
	want := []string{"1 turn fa/end only [fa] rec", "2 turn fa/end unclear [fa] rec [may include edits made just before it started]"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("timeline:\n%q\nwant\n%q", got, want)
	}
	if log := r.f.logged(); len(log) < 2 || log[0] != log[1] {
		t.Errorf("the turn's capture did not start from the base before the edit: %q", log)
	}
}

type realTurnRig struct {
	repo string
	ws   *workspace.Workspace
	e    *turnEngine
	ag   turnAgents
}

func newRealTurnRig(t *testing.T) *realTurnRig {
	t.Helper()
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "init")
	ws := workspace.Open(t.TempDir())
	return &realTurnRig{repo: repo, ws: ws, e: newTurnEngine(ws, nil), ag: turnAgents{}}
}

func (r *realTurnRig) poll(rd turnRead, at time.Time) {
	seen := []turnSeen{{Key: "claude:a", Name: "fa", Dir: r.repo, Read: rd}}
	if cmd := r.e.take(context.Background(), seen, r.ag.step(seen, at)); cmd != nil {
		cmd()
	}
}

func (r *realTurnRig) write(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.repo, name), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *realTurnRig) entries(t *testing.T) ([]workspace.TurnEntry, *gitwork.TurnStore) {
	t.Helper()
	root, _ := filepath.EvalSymlinks(r.repo)
	id, err := turnRepoID(root)
	if err != nil {
		t.Fatal(err)
	}
	tl, err := r.ws.ReadTimeline(id)
	if err != nil {
		t.Fatal(err)
	}
	g, err := gitwork.New(r.ws.Home())
	if err != nil {
		t.Fatal(err)
	}
	ts, err := g.OpenTurnStore(context.Background(), id, root)
	if err != nil {
		t.Fatal(err)
	}
	return tl.Trees[0].Turns, ts
}

func turnFiles(t *testing.T, ts *gitwork.TurnStore, record string) []string {
	t.Helper()
	stats, _, err := ts.DiffTurnStat(context.Background(), record)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range stats {
		out = append(out, s.Path)
	}
	return out
}

func TestTurnsRealEditOneSecondBeforeTheWorkingReadIsInTheTurn(t *testing.T) {
	r := newRealTurnRig(t)
	r.poll(turnWorking, time.Now())
	r.poll(turnIdle, time.Now())
	r.poll(turnIdle, time.Now())
	r.poll(turnUnread, time.Now())
	r.write(t, "early.txt")
	r.poll(turnWorking, time.Now())
	r.poll(turnIdle, time.Now())
	r.poll(turnIdle, time.Now())
	es, ts := r.entries(t)
	if len(es) != 2 || es[1].Kind != workspace.TurnKindTurn || es[1].Attribution != workspace.TurnUnclear || !slices.Contains(es[1].Notes, turnNoteFoldEdits) {
		t.Fatalf("entries %q, want two turns, the second unclear with the label, and no gap", describe(es))
	}
	if got := turnFiles(t, ts, es[1].Record); !reflect.DeepEqual(got, []string{"early.txt"}) {
		t.Errorf("the turn's files %q, want early.txt", got)
	}
}

func TestTurnsEditsDuringALongIdleStretchStayAGap(t *testing.T) {
	r := newRealTurnRig(t)
	at := time.Now()
	r.poll(turnWorking, at)
	r.poll(turnIdle, at)
	r.poll(turnIdle, at)
	r.write(t, "person.txt")
	for i := 1; i <= 5; i++ {
		r.poll(turnIdle, at.Add(time.Duration(i)*20*time.Minute))
	}
	r.poll(turnWorking, at.Add(2*time.Hour))
	r.write(t, "agent.txt")
	r.poll(turnIdle, at.Add(2*time.Hour+3*time.Second))
	r.poll(turnIdle, at.Add(2*time.Hour+6*time.Second))
	es, ts := r.entries(t)
	if len(es) != 3 || es[1].Kind != workspace.TurnKindGap || es[2].Kind != workspace.TurnKindTurn || es[2].Attribution != workspace.TurnOnly || slices.Contains(es[2].Notes, turnNoteFoldEdits) {
		t.Fatalf("entries %q, want a turn, a gap and a turn of the agent alone", describe(es))
	}
	if got := turnFiles(t, ts, es[1].Record); !reflect.DeepEqual(got, []string{"person.txt"}) {
		t.Errorf("the gap's files %q, want person.txt", got)
	}
	if got := turnFiles(t, ts, es[2].Record); !reflect.DeepEqual(got, []string{"agent.txt"}) {
		t.Errorf("the turn's files %q, want agent.txt", got)
	}
}

func TestTurnsAnAgentWhoseTurnOverlappedAnotherIsNeverOnly(t *testing.T) {
	r := newTurnRig(t, map[string]string{"/w/repo": "/w/repo"})
	r.start("claude:b1", "b1", "/w/repo")
	r.start("claude:b2", "b2", "/w/repo")
	r.end("claude:b1", "b1", "/w/repo")
	r.end("claude:b2", "b2", "/w/repo")
	r.start("claude:b2", "b2", "/w/repo")
	r.end("claude:b2", "b2", "/w/repo")
	got := describe(r.entries(t, "/w/repo"))
	want := []string{"1 turn b1/end shared [b1 b2] rec", "2 turn b2/end shared [b2] rec", "3 turn b2/end only [b2] rec"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("timeline:\n%q\nwant\n%q", got, want)
	}
}

func TestTurnsAClockSetBackAfterARestartIsNotRecent(t *testing.T) {
	r := newRealTurnRig(t)
	r.poll(turnWorking, time.Now())
	r.poll(turnIdle, time.Now())
	r.poll(turnIdle, time.Now())
	r.e.writer.Release()
	r.e, r.ag = newTurnEngine(r.ws, nil), turnAgents{}
	back := time.Now().Add(-time.Hour)
	r.write(t, "person.txt")
	r.poll(turnIdle, back)
	r.poll(turnWorking, back.Add(3*time.Second))
	r.write(t, "agent.txt")
	r.poll(turnIdle, back.Add(6*time.Second))
	r.poll(turnIdle, back.Add(9*time.Second))
	es, ts := r.entries(t)
	if len(es) != 3 || es[1].Kind != workspace.TurnKindGap || es[2].Attribution != workspace.TurnOnly || slices.Contains(es[2].Notes, turnNoteFoldEdits) {
		t.Fatalf("entries %q, want a turn, a gap and a turn of the agent alone", describe(es))
	}
	if got := turnFiles(t, ts, es[1].Record); !reflect.DeepEqual(got, []string{"person.txt"}) {
		t.Errorf("the gap's files %q, want person.txt", got)
	}
}
