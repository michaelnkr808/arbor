package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// :close (close.go): the refusals, the question, "/close" typed through the
// checked path, the wait for it to be seen working (a needs-you stretch does
// not run the deadline down), done and idle (never seen working, or a
// timeout, restarts nothing; Esc cancels), then the stop :restart makes and a
// NEW conversation with the same name and folder, the old conversation's id
// kept on the node, and only a lead's first message typed. The fake tmux and
// a stand-in start: no real Claude starts.

// closeEnv is a leadEnv with three agents Arbor started in the project folder
// (their nodes hold the tmux record, their conversations are saved, no
// background command): boss the lead, spec a specialist and solo a plain
// agent; and a start that records what it was asked.
type closeEnv struct {
	*leadEnv
	starts []string // "dir name" of each start
	skips  []bool   // whether each start skipped the permission prompts
	ids    []string // the conversation id each start was given
	stops  int
	nodes  map[string]string // node ids by name
	// realStop runs the stop's tmux part too (on the fake tmux it finds the
	// agent already gone, so the stop fails).
	realStop bool
	timers   []tea.Msg // the waits' timers, delivered by hand
}

// The agents' listing ids; the new conversation's pane and process.
var closeIDs = map[string]string{"boss": "ag000010", "spec": "ag000011", "solo": "ag000012"}

const (
	closeNewID   = "ag000040"
	closeNewPane = "%60040"
	closeNewPID  = 70004
)

func newCloseEnv(t *testing.T) *closeEnv {
	t.Helper()
	l := newLeadEnv(t)
	t.Setenv("HOME", l.userHome) // where :restart's check looks for the saved conversation
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	r := &closeEnv{leadEnv: l, nodes: map[string]string{}}
	r.list(nil)
	r.poll(t)
	dir := filepath.Dir(l.transcript)
	for name, id := range closeIDs {
		n := l.m.tv.ClaudeNodeFor(id)
		if n == nil {
			t.Fatalf("no node for %s", name)
		}
		var pane string
		for _, x := range l.m.agents.RestartRows() {
			if x.ListID == id {
				pane = x.Pane
			}
		}
		// The record of the process the listing shows (its pid, pane and
		// conversation), as Arbor wrote it when it started the agent.
		pid := 0
		for _, s := range l.m.agents.Inner().Sessions {
			if s.ID == id {
				pid = s.PID
			}
		}
		n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.ClaudeCwd, n.ResumeID = name, pane, pid, l.a.Path, "sess-"+name
		r.nodes[name] = n.ID
		if name == "boss" {
			n.AgentRole = "Lead"
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, "sess-"+name+".jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.poll(t) // the poll after the start reads the processes the records hold
	selectAgent(t, l.m, "spec")
	colon(l.m, "specialist")
	if row, _ := l.m.agents.CursorRow(); !l.m.agents.IsSpecialist(row) {
		t.Fatalf("spec is no specialist: %q", l.m.notice)
	}
	t.Cleanup(func() { r.m.keeper().shutdown() }) // no renewal outlives the test's home
	closeAuto = false                             // the steps are driven one by one (afterPoll)
	t.Cleanup(func() { closeAuto = true })
	wasStop, wasStart := closeStop, closeStart
	// The stop is :restart's own (StopLikeRestart: its checks, the node held
	// as paused); its tmux part, which the fake tmux can't play, is stood in
	// for by what a stop that worked leaves: the node stopped by a restart.
	closeStop = func(m *Model, key string) tea.Cmd {
		r.stops++
		cmd := wasStop(m, key)
		if cmd == nil || r.realStop {
			return cmd
		}
		node := m.closing.node
		for _, c := range m.closeRuns() { // a project's close: the close of this agent
			if c.key == key {
				node = c.node
			}
		}
		return func() tea.Msg {
			if n := m.tree.Get(node); n != nil {
				n.Paused, n.StoppedByRestart = false, true
			}
			return nil
		}
	}
	closeStart = func(*Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
		return func(_ context.Context, dir, name string, skip bool, id string) (tmuxdesk.Started, error) {
			r.starts = append(r.starts, dir+" "+name)
			r.skips = append(r.skips, skip)
			r.ids = append(r.ids, id)
			return tmuxdesk.Started{Name: name, Pane: closeNewPane, PID: closeNewPID, SessionID: id}, nil
		}
	}
	wasTimer := closeTimer
	closeTimer = func(_ time.Duration, msg tea.Msg) tea.Cmd { r.timers = append(r.timers, msg); return nil }
	t.Cleanup(func() { closeStop, closeStart, closeTimer = wasStop, wasStart, wasTimer })
	return r
}

// list makes the three agents the listing, each idle unless states says
// working, needs-you or gone; newOf lists that agent's new conversation (in
// the new pane, idle) in its place.
func (r *closeEnv) list(states map[string]string, newOf ...string) {
	var all []fakeSession
	for _, name := range []string{"boss", "spec", "solo"} {
		id := closeIDs[name]
		s := fakeSession{ID: id, Name: name, Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-" + name}
		switch states[name] {
		case "working":
			s = working(id, name, r.a.Path)
		case "needs-you":
			s = blocked(id, name, r.a.Path)
		case "gone":
			continue
		}
		if len(newOf) > 0 && newOf[0] == name {
			// The new conversation is listed under the id :close gave it.
			conv := "sess-new"
			if len(r.ids) > 0 && r.ids[len(r.ids)-1] != "" {
				conv = r.ids[len(r.ids)-1]
			}
			s = fakeSession{ID: closeNewID, Name: name, Cwd: r.a.Path, State: "idle", Status: "idle", Age: time.Minute, SessionID: conv}
		}
		all = append(all, s)
	}
	r.listing(all...)
}

// closeSummaryText is the end of /close's report, as the owner's skill writes it.
const closeSummaryText = "Memory: nothing new\nBrief: not a lead\nGit: abc1234 Close out the session\nTimeline: appended to .claude/timeline.md\nOpen loops: none\nSuggested: /rename tidy-up"

// says appends an assistant message to the agent's conversation, as Claude
// Code writes it.
func (r *closeEnv) says(t *testing.T, name, text string) {
	t.Helper()
	line, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant",
		"content": []map[string]string{{"type": "text", "text": text}}}})
	f, err := os.OpenFile(filepath.Join(filepath.Dir(r.transcript), "sess-"+name+".jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
}

// finish has the agent write /close's summary and be idle again.
func (r *closeEnv) finish(t *testing.T, name string) {
	t.Helper()
	r.says(t, name, closeSummaryText)
	r.set(t, name, "idle")
}

// set lists the agents with one of them in this state, polls, and runs the
// close's look after the poll.
func (r *closeEnv) set(t *testing.T, name, state string) {
	t.Helper()
	r.list(map[string]string{name: state})
	r.poll(t)
	r.afterPoll()
}

// closeStep runs a command to the end and hands its messages to the model,
// and theirs, a few rounds.
func closeStep(m *Model, cmd tea.Cmd) {
	for round := 0; round < 4 && cmd != nil; round++ {
		var next []tea.Cmd
		for _, msg := range messages(cmd) {
			switch msg.(type) {
			case closeTypedMsg, closeSummaryMsg, closeStoppedMsg, closeStartedMsg, closeWatchedMsg, closeGreetedMsg, closeRenewedMsg, closeAllClaimedMsg:
				_, c := m.Update(msg)
				next = append(next, c)
			default:
				if _, ok := m.tv.Update(msg); ok {
					continue // the stop's own answer, taken by the Tree
				}
			}
		}
		cmd = tea.Batch(next...)
	}
}

// afterPoll runs the close's look after a poll.
func (r *closeEnv) afterPoll() {
	for _, c := range r.m.closeRuns() {
		c.busy = false // a poll's own commands are not run in these tests
	}
	closeStep(r.m, r.m.closeAfterPoll())
}

// ask runs :close on the agent and y, and checks that "/close" was typed into
// its pane.
func (r *closeEnv) ask(t *testing.T, name string) {
	t.Helper()
	selectAgent(t, r.m, name)
	colon(r.m, "close")
	if r.m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", r.m.notice)
	}
	if b := bottomLine(r.m); !strings.Contains(b, "Close "+name+"? It runs /close, then starts again as a new conversation. y/n") {
		t.Errorf("bottom line %q", b)
	}
	before := len(r.send.all())
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.m.closing.phase != closeWaiting {
		t.Fatalf("after y: phase %v, notice %q", r.m.closing.phase, r.m.notice)
	}
	sent := r.send.all()
	if len(sent) != before+1 || sent[before].text != "/close" || sent[before].pane != r.m.closing.target.Pane {
		t.Fatalf("typed %v", sent)
	}
}

// closes runs a close of name through working, a needs-you stretch longer
// than the whole wait, and idle again, up to the new conversation.
func (r *closeEnv) closes(t *testing.T, name string) {
	t.Helper()
	r.ask(t, name)
	m := r.m
	// Still idle on the first poll: /close has not started yet; nothing stops.
	r.set(t, name, "idle")
	if r.stops != 0 || m.closing.phase != closeWaiting {
		t.Fatalf("stopped before /close ran: %d %v %q", r.stops, m.closing.phase, m.notice)
	}
	m.notice = ""
	if b := bottomLine(m); !strings.Contains(b, "Closing "+name+": waiting for /close to start") {
		t.Errorf("bottom line %q", b)
	}
	r.set(t, name, "working")
	m.notice = ""
	if b := bottomLine(m); !strings.Contains(b, "Closing "+name+": waiting for /close to finish and "+name+" to be idle again") {
		t.Errorf("bottom line %q", b)
	}
	// It asks the owner (commit on main?), for longer than the whole wait.
	r.set(t, name, "needs-you")
	m.notice = ""
	if b := bottomLine(m); !strings.Contains(b, "Closing "+name+": /close waits for you in "+name) {
		t.Errorf("bottom line %q", b)
	}
	for i := 0; i < 3; i++ {
		r.clock.jump(closeWait)
		r.set(t, name, "needs-you")
		for _, tm := range r.timers {
			m.Update(tm) // the timers too: they set themselves again
		}
	}
	if r.stops != 0 || m.closing.phase != closeWaiting {
		t.Fatalf("the wait for the owner ran the deadline out: %d %v %q", r.stops, m.closing.phase, m.notice)
	}
	// The owner answered; it works on, then asks a question in plain words
	// and goes idle: that is no summary, so it waits for the owner too.
	r.clock.jump(closeWait / 2)
	r.set(t, name, "working")
	if m.closing.phase != closeWaiting {
		t.Fatalf("after the owner: %v %q", m.closing.phase, m.notice)
	}
	r.says(t, name, "You are on main. Should I commit there, or create a branch first?")
	r.set(t, name, "idle")
	for i := 0; i < 3; i++ {
		r.clock.jump(closeWait)
		r.set(t, name, "idle")
	}
	m.notice = ""
	if b := bottomLine(m); r.stops != 0 || m.closing.phase != closeWaiting || !strings.Contains(b, "Closing "+name+": /close waits for you in "+name) {
		t.Fatalf("a question in plain words: stops %d phase %v bottom %q notice %q", r.stops, m.closing.phase, b, m.notice)
	}
	// The owner answers; it works, writes its summary and is idle: stopped
	// as :restart stops it, started as a new conversation.
	r.clock.jump(closeWait / 2)
	r.set(t, name, "working")
	r.finish(t, name)
	if r.stops != 1 {
		t.Fatalf("stops %d, notice %q", r.stops, m.notice)
	}
	if len(r.starts) != 1 || r.starts[0] != r.a.Path+" "+name {
		t.Fatalf("starts %v, notice %q, phase %v", r.starts, m.notice, m.closing.phase)
	}
	n := m.tree.Get(r.nodes[name])
	// The new conversation's id is the one Arbor gave the start, known at
	// once (a reboot before the next poll still has it to restore).
	if len(r.ids) != 1 || !closeUUID.MatchString(r.ids[0]) {
		t.Fatalf("the start was given the conversation id %q", r.ids)
	}
	if n == nil || len(n.PrevResumeIDs) != 1 || n.PrevResumeIDs[0] != "sess-"+name || n.ResumeID != r.ids[0] || n.GivenID != r.ids[0] ||
		n.Process.TmuxSession != name || n.Process.TmuxPane != closeNewPane || n.Process.TmuxPID != closeNewPID || n.Paused || n.StoppedByRestart {
		t.Fatalf("node %+v", n)
	}
	// The record is written whole (tracking.WriteProcess): the new process
	// is the agent's, and the one it replaced is noted until the poll stops
	// listing it.
	if n.Process.AgentPID != closeNewPID || n.Process.ProcAt == 0 || n.Process.ReplacedPID <= 1 || n.Process.ReplacedPID == closeNewPID {
		t.Errorf("identity after :close: agent %d at %d replaced %d", n.Process.AgentPID, n.Process.ProcAt, n.Process.ReplacedPID)
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "closed") || !strings.Contains(string(data), "sess-"+name) {
		t.Errorf("log:\n%s", data)
	}
}

// A specialist and a plain agent: /close, working, a needs-you stretch, idle,
// then a new conversation with nothing typed into it.
func TestCloseSpecialistAndPlainAgentComeBackClean(t *testing.T) {
	for _, name := range []string{"spec", "solo"} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			r.closes(t, name)
			m := r.m
			if m.closing.phase != closeNone || m.notice != "Closed "+name+": it starts again as a new conversation" {
				t.Fatalf("after: %v %q", m.closing.phase, m.notice)
			}
			if m.ws.ClosingAgent(name, "", time.Now()) {
				t.Error("the claim outlived the close")
			}
			// Its new conversation is listed, idle: nothing is typed.
			r.list(nil, name)
			r.poll(t)
			r.afterPoll()
			if sent := r.send.all(); len(sent) != 1 {
				t.Errorf("typed %v", sent)
			}
		})
	}
}

// The cursor stays on the closed agent's row through the whole flow: its
// session's row, the paused row while it stops and starts, then its new
// conversation's row (a pause with p goes through the same rows).
func TestCloseKeepsTheCursorOnTheAgent(t *testing.T) {
	r := newCloseEnv(t)
	r.closes(t, "solo")
	row, ok := r.m.agents.CursorRow()
	if !ok || row.TmuxName != "solo" && row.Name != "solo" {
		t.Fatalf("after the close the cursor is on %+v (%v)", row, ok)
	}
	r.list(nil, "solo")
	r.poll(t)
	r.afterPoll()
	if row, ok := r.m.agents.CursorRow(); !ok || row.Key != "claude:"+closeNewID {
		t.Fatalf("once its new conversation is listed the cursor is on %q (%v)", row.Key, ok)
	}
}

// An old record stopped by a restart (a server kill left it) shares the name
// of the agent being closed and sits above it. After the close, and once the
// new conversation is listed, the cursor is on the closed agent's row, never
// on the old record's and never nowhere.
func TestCloseKeepsTheCursorWithAnOldRecordOfTheSameName(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	// (Its title differs only so that the test's selectAgent, which goes by the
	// shown name, picks the live agent; the tmux name is the same.)
	old, err := m.tree.AddAgentNode(m.tree.State().RootID, "solo old", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	old.Process.TmuxSession, old.StoppedByRestart, old.Kept, old.ClaudeCwd, old.ResumeID = "solo", true, true, r.a.Path, "sess-old"
	r.list(nil)
	r.poll(t)
	oldKey := agentsview.NodeRowKey(r.a.ID, old.ID)
	seen := false
	for _, row := range m.agents.AgentRows() {
		seen = seen || row.Key == oldKey
	}
	if !seen {
		t.Fatal("the old record has no row")
	}
	r.closes(t, "solo")
	check := func(when string) {
		t.Helper()
		row, ok := m.agents.CursorRow()
		if !ok || row.Key == oldKey {
			t.Fatalf("%s: the cursor is on %q (%v), the old record is %q", when, row.Key, ok, oldKey)
		}
	}
	check("after the close")
	r.list(nil, "solo")
	r.poll(t)
	r.afterPoll()
	check("once the new conversation is listed")
	if row, _ := m.agents.CursorRow(); row.Key != "claude:"+closeNewID {
		t.Fatalf("the cursor is on %q, want the new conversation's row", row.Key)
	}
}

// An agent its record says was started with the permission prompts skipped
// comes back from :close with them skipped, also when this run of Arbor has
// no start record of it: the way the bug was hit, the skip is only in
// session.json, written by an earlier run (Arbor quit and opened again), and
// this window reads it from there. One without stays without.
func TestCloseKeepsSkipPermissionsFromTheRecord(t *testing.T) {
	for _, skip := range []bool{true, false} {
		r := newCloseEnv(t)
		m := r.m
		m.tree.Get(r.nodes["solo"]).Kept = true // an agent Arbor started is a kept record
		if err := m.saveTree(); err != nil {
			t.Fatal(err)
		}
		// The earlier run's record, on disk only.
		saved, err := tree.Load(m.savePath)
		if err != nil {
			t.Fatal(err)
		}
		rec := saved.Nodes[r.nodes["solo"]]
		if rec == nil {
			var ids []string
			for id, n := range saved.Nodes {
				ids = append(ids, id+"="+n.Title)
			}
			t.Fatalf("no record of solo (%s) in %s: %v; in memory %v", r.nodes["solo"], m.savePath, ids, m.tree.Get(r.nodes["solo"]) != nil)
		}
		rec.SkipPermissions = skip
		if err := tree.Save(m.savePath, saved); err != nil {
			t.Fatal(err)
		}
		// Reopened: no start record in this run, nothing in memory yet.
		clear(m.agents.Inner().Started)
		if m.tree.Get(r.nodes["solo"]).SkipPermissions {
			t.Fatal("the skip is in memory before the record was read")
		}
		r.set(t, "solo", "idle") // a poll: the window takes the saved record in
		if got := m.tree.Get(r.nodes["solo"]).SkipPermissions; got != skip {
			t.Fatalf("the record read from session.json has skip %v, want %v", got, skip)
		}
		r.closes(t, "solo")
		if len(r.skips) != 1 || r.skips[0] != skip {
			t.Errorf("recorded skip %v: the start skipped %v", skip, r.skips)
		}
		if got := m.agents.StartedWithSkip("solo"); got != skip {
			t.Errorf("recorded skip %v: the new start's record says %v", skip, got)
		}
	}
}

// The agent whose first start showed the folder trust dialog, the way it was
// hit: the read of its pane flagged the dialog while it was not listed yet;
// it is listed with the dialog still up (:close refuses), then trusted and
// talking. The next read clears the flag and :close goes ahead.
func TestCloseAfterTheTrustDialogWasAnswered(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	var pane string
	var pid int
	for _, x := range m.agents.RestartRows() {
		if x.Name == "solo" {
			pane, pid = x.Pane, x.PID
		}
	}
	started := m.agents.Inner().Started
	started["solo"] = agentsview.StartedAgent{At: time.Now().Add(-time.Minute), ProjectID: r.a.ID, Pane: pane, PID: pid, Program: tmuxdesk.ProgramClaude}
	// probe runs a poll with solo in this state, then the reads of the panes
	// it asks for (only those: the poll's other commands are timers).
	probe := func(state string) {
		t.Helper()
		st := started["solo"]
		st.ProbedAt = time.Time{}
		started["solo"] = st
		r.list(map[string]string{"solo": state})
		for _, msg := range trustReads(r.poll(t)) {
			m.Update(msg)
		}
	}
	setCapture(t, " Quick safety check: Is this a project you created or one you trust?\n ❯ No, exit\n   Yes, I trust this folder\n Enter to confirm · Esc to cancel\n")
	probe("gone") // not listed yet: the read finds the dialog
	if !m.agents.OnStartupPrompt("solo") {
		t.Fatal("the dialog was not seen")
	}
	probe("idle") // listed, the dialog still up
	selectAgent(t, m, "solo")
	colon(m, "close")
	if m.closing.phase != closeNone || !strings.Contains(m.notice, "waiting on a startup question") {
		t.Fatalf("on the dialog: phase %v notice %q", m.closing.phase, m.notice)
	}
	setCapture(t, "\n────────────────────────────────\n❯ \n────────────────────────────────\n  ? for shortcuts\n")
	probe("idle") // trusted, idle at its box
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("after the dialog was answered: phase %v notice %q", m.closing.phase, m.notice)
	}
}

// trustReads runs the commands of a batch, each for a moment only (a timer
// is left behind), and returns the pane reads' answers.
func trustReads(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(2 * time.Second):
		return nil
	}
	switch v := msg.(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range v {
			out = append(out, trustReads(c)...)
		}
		return out
	case agentsview.TrustProbeMsg:
		return []tea.Msg{v}
	}
	return nil
}

// A lead: the same, and its new conversation gets the first message.
func TestCloseLeadTypesTheFirstMessage(t *testing.T) {
	r := newCloseEnv(t)
	r.closes(t, "boss")
	m := r.m
	if m.closing.phase != closeGreeting {
		t.Fatalf("phase %v %q", m.closing.phase, m.notice)
	}
	if n := m.tree.Get(r.nodes["boss"]); n.AgentRole != "Lead" {
		t.Errorf("role %q", n.AgentRole)
	}
	r.list(nil, "boss")
	r.poll(t)
	r.afterPoll()
	sent := r.send.all()
	if len(sent) != 2 || sent[1].pane != closeNewPane {
		t.Fatalf("typed %v (notice %q)", sent, m.notice)
	}
	first := sent[1].text
	for _, want := range []string{"You were closed by Arbor. Read your brief (" + r.brief + ") and the team file, then the decisions log if there is one (",
		"and carry on. Your previous conversation is at ", "sess-boss.jsonl if you need a detail."} {
		if !strings.Contains(first, want) {
			t.Errorf("first message lacks %q: %q", want, first)
		}
	}
	if m.closing.phase != closeNone || m.notice != "Closed boss: it starts again from its brief" {
		t.Errorf("after: %v %q", m.closing.phase, m.notice)
	}
	// The old transcript holds only what the agent wrote.
	if data, err := os.ReadFile(r.transcript); err != nil || !strings.HasPrefix(string(data), "{}\n") || strings.Count(string(data), "\n") != 3 {
		t.Errorf("old transcript %q %v", data, err)
	}
}

// Never seen working (/close is no command there, say): nothing restarted,
// by a poll or by the timer alone.
func TestCloseNeverSeenWorkingRestartsNothing(t *testing.T) {
	for _, by := range []string{"poll", "timer"} {
		t.Run(by, func(t *testing.T) {
			r := newCloseEnv(t)
			r.ask(t, "spec")
			r.set(t, "spec", "idle")
			r.clock.jump(closeSeenWait + time.Second)
			if by == "poll" {
				r.set(t, "spec", "idle")
			} else {
				if len(r.timers) != 1 {
					t.Fatalf("timers %v", r.timers)
				}
				_, cmd := r.m.Update(r.timers[0])
				closeStep(r.m, cmd) // the claim goes back in a command
			}
			if r.stops != 0 || len(r.starts) != 0 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "it was not seen working on /close in 2 minutes (is /close a command there?); nothing was restarted") {
				t.Errorf("stops %d starts %v phase %v notice %q", r.stops, r.starts, r.m.closing.phase, r.m.notice)
			}
			if r.m.ws.ClosingAgent("spec", "", time.Now()) {
				t.Error("the claim outlived the close")
			}
		})
	}
}

// The overall deadline: still working after it, nothing restarted; the timer
// ends it with no poll; an old wait's timer does nothing; a wait for the
// owner that no poll has listed for the whole wait ends too.
func TestCloseDeadline(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "solo")
	r.set(t, "solo", "working")
	r.clock.jump(closeWait + time.Minute)
	r.set(t, "solo", "working")
	if r.stops != 0 || len(r.starts) != 0 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "timed out") {
		t.Errorf("poll: stops %d starts %v phase %v notice %q", r.stops, r.starts, r.m.closing.phase, r.m.notice)
	}

	r = newCloseEnv(t)
	r.ask(t, "solo")
	r.set(t, "solo", "working")
	r.m.Update(closeTimeoutMsg{gen: r.m.closing.gen - 1}) // an earlier wait's
	if r.m.closing.phase != closeWaiting {
		t.Fatal("an old timer ended the wait")
	}
	r.m.Update(r.timers[0]) // before the deadline: it sets itself again
	if r.m.closing.phase != closeWaiting || len(r.timers) != 2 {
		t.Fatalf("an early timer: phase %v timers %d", r.m.closing.phase, len(r.timers))
	}
	r.clock.jump(closeWait + time.Minute)
	r.m.Update(r.timers[1]) // no poll at all
	if r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "timed out") || r.stops != 0 {
		t.Errorf("timer: phase %v notice %q stops %d", r.m.closing.phase, r.m.notice, r.stops)
	}

	r = newCloseEnv(t)
	r.ask(t, "solo")
	r.set(t, "solo", "needs-you")
	r.clock.jump(closeWait + time.Minute) // no poll since
	for _, tm := range r.timers {
		r.m.Update(tm)
	}
	if r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "has not seen it listed") || r.stops != 0 {
		t.Errorf("unlisted: phase %v notice %q stops %d", r.m.closing.phase, r.m.notice, r.stops)
	}
}

// A poll moves a waiting close on by itself: here its time is up.
func TestClosePollTimesOut(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	closeAuto = true
	r.clock.jump(closeWait + time.Minute)
	r.poll(t)
	if r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "nothing was restarted") || r.stops != 0 {
		t.Errorf("phase %v notice %q stops %d", r.m.closing.phase, r.m.notice, r.stops)
	}
}

// Esc while it waits, or :close off, cancels: nothing restarted.
func TestCloseCancel(t *testing.T) {
	for _, how := range []string{"esc", "off"} {
		t.Run(how, func(t *testing.T) {
			r := newCloseEnv(t)
			r.ask(t, "spec")
			r.set(t, "spec", "needs-you")
			// The claim goes back in the command the key or :close off returns.
			if how == "esc" {
				closeStep(r.m, pressCmd(r.m, "esc"))
			} else {
				closeStep(r.m, command(r.m, "close off"))
			}
			r.set(t, "spec", "idle")
			if r.stops != 0 || len(r.starts) != 0 || r.m.closing.phase != closeNone || r.m.notice != "Close of spec cancelled; nothing was restarted" {
				t.Errorf("stops %d starts %v phase %v notice %q", r.stops, r.starts, r.m.closing.phase, r.m.notice)
			}
			if r.m.ws.ClosingAgent("spec", "", time.Now()) {
				t.Error("the claim outlived the close")
			}
		})
	}
}

// Esc that closes a panel, the key list or the palette does not cancel a
// waiting close; Esc with nothing open does.
func TestCloseEscInAPanelDoesNotCancel(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "boss")
	colon(r.m, "settings")
	press(r.m, "esc")
	if r.m.closing.phase != closeWaiting {
		t.Fatalf("Esc in Settings cancelled: %q", r.m.notice)
	}
	press(r.m, "?")
	press(r.m, "esc")
	if r.m.closing.phase != closeWaiting || r.m.helpOpen {
		t.Fatalf("Esc in the key list: phase %v help %v", r.m.closing.phase, r.m.helpOpen)
	}
	press(r.m, ":")
	press(r.m, "esc")
	if r.m.closing.phase != closeWaiting {
		t.Fatal("Esc on the palette line cancelled")
	}
	press(r.m, "esc")
	if r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "cancelled") {
		t.Errorf("Esc with nothing open: phase %v notice %q", r.m.closing.phase, r.m.notice)
	}
}

func TestCloseRefusals(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	// A background command: :restart's own reason.
	restore := agentsview.SetBackgroundCommands(func(int) ([]string, error) { return []string{"npm"}, nil })
	selectAgent(t, m, "spec")
	colon(m, "close")
	restore()
	if m.closing.phase != closeNone || !strings.Contains(m.notice, "Not closed: spec: a background command is still running (npm)") {
		t.Errorf("background command: %v %q", m.closing.phase, m.notice)
	}
	// Working: :restart's own reason.
	r.list(map[string]string{"solo": "working"})
	r.poll(t)
	selectAgent(t, m, "solo")
	colon(m, "close")
	if m.closing.phase != closeNone || !strings.Contains(m.notice, "Not closed: solo: working right now") {
		t.Errorf("working: %v %q", m.closing.phase, m.notice)
	}
	// An agent Arbor did not start (its node has no tmux record).
	r.list(nil)
	r.poll(t)
	if n := m.tree.Get(r.nodes["solo"]); n != nil {
		n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "", "", 0
	}
	selectAgent(t, m, "solo")
	colon(m, "close")
	if m.closing.phase != closeNone || !strings.HasPrefix(m.notice, "Not closed: ") {
		t.Errorf("not Arbor's: %v %q", m.closing.phase, m.notice)
	}
	// An autopilot run owns it.
	var row agentsview.RestartRow
	for _, x := range m.agents.RestartRows() {
		if x.Name == "spec" {
			row = x
		}
	}
	st := autopilot.State{Target: autopilot.Target{Name: "spec", Session: row.TmuxName, Pane: row.Pane, Cwd: row.Cwd, ProjectID: row.ProjectID},
		ProjectID: row.ProjectID, Log: filepath.Join(row.Cwd, ".arbor-autopilot", "x.md")}
	store := autopilot.Store{Home: m.ws.Home()}
	if _, err := store.Start(st, time.Now()); err != nil {
		t.Fatal(err)
	}
	selectAgent(t, m, "spec")
	colon(m, "close")
	if m.closing.phase != closeNone || !strings.Contains(m.notice, "Not closed: an autopilot run owns spec") {
		t.Errorf("autopilot: %v %q", m.closing.phase, m.notice)
	}
	if _, err := store.Off(time.Now()); err != nil {
		t.Fatal(err)
	}
	_, _ = store.Change(func(s *autopilot.State) error { s.Phase = autopilot.PhaseEnded; return nil })
	// Another machine's row: the palette word goes to that machine (remote_act.go).
	if allowed, ok := remotePaletteWords["close"]; !ok || !allowed {
		t.Error(":close on a remote row is not sent to that machine")
	}
	// n on the question: nothing typed.
	selectAgent(t, m, "spec")
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", m.notice)
	}
	press(m, "n")
	if m.closing.phase != closeNone || m.notice != "Not closed" || len(r.send.all()) != 0 {
		t.Errorf("n: %v %q %v", m.closing.phase, m.notice, r.send.all())
	}
	if r.stops != 0 || len(r.starts) != 0 {
		t.Errorf("stops %d starts %v", r.stops, r.starts)
	}
}

// An agent Claude Code saved no transcript for can't be closed; the refusal
// says so in full on a narrow screen (the bottom line takes two rows).
func TestCloseNoTranscriptRefusalFitsANarrowScreen(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	if err := os.Remove(filepath.Join(filepath.Dir(r.transcript), "sess-solo.jsonl")); err != nil {
		t.Fatal(err)
	}
	selectAgent(t, m, "solo")
	colon(m, "close")
	want := "Not closed: solo: no saved transcript yet, so it can't be resumed"
	if m.closing.phase != closeNone || m.notice != want {
		t.Fatalf("phase %v notice %q", m.closing.phase, m.notice)
	}
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 30})
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	shown := strings.Join(strings.Fields(strings.Join(lines[len(lines)-2:], " ")), " ")
	if !strings.Contains(shown, want) {
		t.Errorf("at 40 columns the bottom shows %q", shown)
	}
}

// A box that is not idle and empty: "/close" is not typed, and the close stops
// there.
func TestCloseStopsWhenTheBoxIsNotEmpty(t *testing.T) {
	r := newCloseEnv(t)
	r.send.fail = errInputNotEmpty
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "Arbor typed nothing into spec") {
		t.Errorf("phase %v notice %q", r.m.closing.phase, r.m.notice)
	}
}

// A stop that fails (the fake tmux finds no such agent) restarts nothing.
func TestCloseFailedStopRestartsNothing(t *testing.T) {
	r := newCloseEnv(t)
	r.realStop = true
	r.ask(t, "spec")
	r.set(t, "spec", "working")
	r.finish(t, "spec")
	if r.stops != 1 || len(r.starts) != 0 || r.m.closing.phase != closeNone || !strings.HasPrefix(r.m.notice, "Not closed") {
		t.Errorf("stops %d starts %v phase %v notice %q", r.stops, r.starts, r.m.closing.phase, r.m.notice)
	}
	if n := r.m.tree.Get(r.nodes["spec"]); n.StoppedByRestart || n.Paused || len(n.PrevResumeIDs) != 0 {
		t.Errorf("node %+v", n)
	}
}

// A start that fails leaves the agent as a restart left it: w brings its old
// conversation back.
func TestCloseFailedStartLeavesTheOldConversation(t *testing.T) {
	r := newCloseEnv(t)
	closeStart = func(*Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
		return func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
			return tmuxdesk.Started{}, errors.New("no tmux")
		}
	}
	r.ask(t, "solo")
	r.set(t, "solo", "working")
	r.finish(t, "solo")
	n := r.m.tree.Get(r.nodes["solo"])
	if !n.StoppedByRestart || n.Paused || len(n.PrevResumeIDs) != 0 || !strings.Contains(r.m.notice, "w brings its old conversation back") {
		t.Errorf("node %+v notice %q", n, r.m.notice)
	}
}

// "/close" goes through the real checked paste (a fake tmux desk): a busy
// screen or text in the box types nothing and the close stops there, its
// claim given back; an idle, empty box gets it.
func TestCloseTypesThroughTheCheckedPaste(t *testing.T) {
	for name, screens := range map[string][]string{
		"text in the box": {claudeTyped("let me think about")},
		"working":         {claudeEmpty + "✻ Working (3s · esc to interrupt)\n"},
		"empty":           {claudeEmpty, claudeEmpty, claudeTyped(CloseText)},
		"empty, menu":     {claudeEmpty, claudeEmpty, "  ❯ /close     End-of-session ritual (user)\n" + claudeTyped(CloseText), claudeTyped(CloseText + "  [mode]"), claudeEmpty},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			selectAgent(t, r.m, "spec")
			colon(r.m, "close")
			d, log := autopilotDesk(t, screens...)
			r.m.leadSendFn = newAutopilotSender(d).SendCommand
			r.m.closing.target = autopilotTestTarget
			closeStep(r.m, pressCmd(r.m, "y"))
			typed := autopilotTyped(t, log)
			if strings.HasPrefix(name, "empty") {
				enters := 1
				if name == "empty, menu" {
					enters = 2 // the first completes the command, the second runs it
				}
				if r.m.closing.phase != closeWaiting || len(typed) != 1+enters || typed[0] != "send-keys -t %7 -l -- /close" || typed[enters] != "send-keys -t %7 Enter" {
					t.Fatalf("phase %v typed %q notice %q", r.m.closing.phase, typed, r.m.notice)
				}
				if !r.m.ws.ClosingAgent("lead", "%7", time.Now()) {
					t.Error("the agent is not claimed")
				}
				return
			}
			if len(typed) != 0 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "Arbor typed nothing into spec") {
				t.Errorf("typed %q phase %v notice %q", typed, r.m.closing.phase, r.m.notice)
			}
			if r.m.ws.ClosingAgent("lead", "%7", time.Now()) {
				t.Error("the claim was kept")
			}
		})
	}
}

// tmux fails on the Enter after "/close" went in, or the Enter times out,
// although tmux may have delivered it: /close may be running in the agent.
// :close says so, tells the person to look at the pane before trying again,
// and never types a second /close.
func TestCloseFailureAfterTheCommandWentInSaysItMayHaveBeenTyped(t *testing.T) {
	for _, env := range []string{"FAKE_TMUX_FAIL_ENTER", "FAKE_TMUX_SLOW_ENTER"} {
		t.Run(env, func(t *testing.T) {
			r := newCloseEnv(t)
			selectAgent(t, r.m, "spec")
			colon(r.m, "close")
			d, log := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(CloseText), claudeEmpty)
			if env == "FAKE_TMUX_SLOW_ENTER" {
				d.Timeout = time.Second
				t.Setenv(env, "30")
			} else {
				t.Setenv(env, "1")
			}
			r.m.leadSendFn = newAutopilotSender(d).SendCommand
			r.m.closing.target = autopilotTestTarget
			closeStep(r.m, pressCmd(r.m, "y"))
			if r.m.closing.phase != closeNone || strings.Contains(r.m.notice, "typed nothing") ||
				!strings.Contains(r.m.notice, "/close may have been typed into spec") || !strings.Contains(r.m.notice, "Look at spec's pane before you close it again") {
				t.Errorf("phase %v notice %q", r.m.closing.phase, r.m.notice)
			}
			commands := 0
			for _, c := range autopilotTyped(t, log) {
				if strings.HasSuffix(c, "/close") {
					commands++
				}
			}
			if commands != 1 {
				t.Errorf("/close typed %d times: %q", commands, autopilotTyped(t, log))
			}
		})
	}
}

func (r *closeEnv) startAutopilotOn(t *testing.T, name, session, pane string) {
	t.Helper()
	st := autopilot.State{Target: autopilot.Target{Name: name, Session: session, Pane: pane, Cwd: r.a.Path, ProjectID: r.a.ID},
		ProjectID: r.a.ID, Log: filepath.Join(r.a.Path, ".arbor-autopilot", "x.md")}
	if _, err := (autopilot.Store{Home: r.m.ws.Home()}).Start(st, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// While a close runs, :autopilot refuses the agent (any agent, not only a
// lead); an autopilot run another window started anyway stops the close with
// nothing restarted; one that owns a lead's new conversation gets no first
// message.
func TestCloseAndTheAutopilot(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	selectAgent(t, r.m, "spec")
	colon(r.m, "autopilot 8am")
	if r.m.autopilot.pending != nil || !strings.Contains(r.m.notice, "spec is being closed (:close off cancels it while it waits for /close)") {
		t.Errorf(":autopilot during a close: pending %v notice %q", r.m.autopilot.pending, r.m.notice)
	}
	r.startAutopilotOn(t, "spec", r.m.closing.target.Session, r.m.closing.target.Pane) // another window starts one anyway
	r.set(t, "spec", "working")
	r.finish(t, "spec")
	if r.stops != 0 || len(r.starts) != 0 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "an autopilot run owns it now") {
		t.Errorf("stops %d starts %v phase %v notice %q", r.stops, r.starts, r.m.closing.phase, r.m.notice)
	}

	// After a lead's new start, before the first message: nothing typed.
	r2 := newCloseEnv(t)
	r2.ask(t, "boss")
	r2.set(t, "boss", "working")
	r2.finish(t, "boss")
	if r2.m.closing.phase != closeGreeting {
		t.Fatalf("phase %v %q", r2.m.closing.phase, r2.m.notice)
	}
	r2.startAutopilotOn(t, "boss", "boss", closeNewPane)
	r2.list(nil, "boss")
	r2.poll(t)
	r2.afterPoll()
	if got := r2.send.all(); len(got) != 1 || r2.m.closing.phase != closeNone || !strings.Contains(r2.m.notice, "autopilot run owns it now") {
		t.Errorf("typed %v phase %v notice %q", got, r2.m.closing.phase, r2.m.notice)
	}
}

// Another window's claim (the autopilot's start reads it too): :autopilot's
// start refuses an agent another window is closing.
func TestTheAutopilotLeavesAClaimedAgentAlone(t *testing.T) {
	r := newCloseEnv(t)
	var row agentsview.RestartRow
	for _, x := range r.m.agents.RestartRows() {
		if x.Name == "solo" {
			row = x
		}
	}
	key := workspace.CloseKey(r.a.ID, "solo")
	if err := r.m.ws.ClaimClose(key, workspace.CloseClaim{Token: "other-window", Session: "solo", Pane: row.Pane, Until: time.Now().Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	selectAgent(t, r.m, "solo")
	colon(r.m, "autopilot 8am")
	if r.m.autopilot.pending != nil || !strings.Contains(r.m.notice, "solo is being closed") {
		t.Errorf("pending %v notice %q", r.m.autopilot.pending, r.m.notice)
	}
}

// Two windows: an agent another window's close holds is refused, at :close
// and at y.
func TestCloseTwoWindows(t *testing.T) {
	r := newCloseEnv(t)
	key := workspace.CloseKey(r.a.ID, "spec")
	other := workspace.CloseClaim{Token: "other-window", Session: "spec", Until: time.Now().Add(time.Hour)}
	if err := r.m.ws.ClaimClose(key, other, time.Now()); err != nil {
		t.Fatal(err)
	}
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	if r.m.closing.phase != closeNone || !strings.HasPrefix(r.m.notice, "Not closed: spec is being closed in another window (it clears by ") {
		t.Errorf(":close: phase %v notice %q", r.m.closing.phase, r.m.notice)
	}
	_ = r.m.ws.ReleaseClose(key, "other-window", time.Now())
	colon(r.m, "close")
	if r.m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", r.m.notice)
	}
	if err := r.m.ws.ClaimClose(key, other, time.Now()); err != nil { // the other window got there first
		t.Fatal(err)
	}
	closeStep(r.m, pressCmd(r.m, "y"))
	if r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "being closed in another window") || len(r.send.all()) != 0 {
		t.Errorf("y: phase %v notice %q sent %v", r.m.closing.phase, r.m.notice, r.send.all())
	}
	if c, _ := r.m.ws.CloseClaims(time.Now()); c[key].Token != "other-window" {
		t.Errorf("the other window's claim was touched: %+v", c)
	}
}

// The first message is typed only into a conversation nobody has written to.
func TestCloseFirstMessageOnlyIntoAnUntouchedConversation(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "boss")
	r.set(t, "boss", "working")
	r.finish(t, "boss")
	if r.m.closing.phase != closeGreeting {
		t.Fatalf("phase %v %q", r.m.closing.phase, r.m.notice)
	}
	dir := r.a.Path
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	tr := filepath.Join(r.userHome, ".claude", "projects", crew.Slug(dir), r.ids[len(r.ids)-1]+".jsonl") // the id :close gave it
	if err := os.WriteFile(tr, []byte(`{"type":"user","message":{"role":"user","content":"hi"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.list(nil, "boss")
	r.poll(t)
	r.afterPoll()
	if got := r.send.all(); len(got) != 1 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "tell it to read its brief") {
		t.Errorf("typed %v phase %v notice %q", got, r.m.closing.phase, r.m.notice)
	}
}

// The sender's command path types only "/close"; any other text that starts
// with "/" is refused before a key, and the ordinary Send still refuses
// "/close".
func TestTheSenderTypesOnlyTheCloseCommand(t *testing.T) {
	for _, command := range []string{"/clear", "/close now", "hello"} {
		d, log := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(command))
		if err := newAutopilotSender(d).SendCommand(context.Background(), autopilotTestTarget, command); err == nil {
			t.Errorf("%q was typed", command)
		}
		if got := autopilotTyped(t, log); len(got) != 0 {
			t.Errorf("%q: typed %q", command, got)
		}
	}
	d, log := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(CloseText))
	if err := newAutopilotSender(d).Send(context.Background(), autopilotTestTarget, CloseText); err == nil {
		t.Error("Send typed /close")
	}
	if got := autopilotTyped(t, log); len(got) != 0 {
		t.Errorf("Send: typed %q", got)
	}
	// The screen changed after the keys: the command is left in the box, and
	// that pane is blocked (said once) until the box is seen empty again.
	d, log = autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(CloseText)+"✻ Working (3s · esc to interrupt)\n")
	s := newAutopilotSender(d)
	if err := s.SendCommand(context.Background(), autopilotTestTarget, CloseText); !errors.Is(err, errCommandLeft) {
		t.Errorf("left: err = %v", err)
	}
	for _, c := range autopilotTyped(t, log) {
		if strings.HasSuffix(c, "Enter") {
			t.Errorf("Enter was pressed: %q", c)
		}
	}
}

// A question asked in plain words ends the turn idle: no summary, so nothing
// is restarted however long it waits; a summary written before "/close" (an
// earlier /close in the same conversation) does not count either.
func TestCloseAQuestionInProseRestartsNothing(t *testing.T) {
	r := newCloseEnv(t)
	r.says(t, "spec", closeSummaryText) // an earlier /close's
	r.ask(t, "spec")
	r.set(t, "spec", "working")
	r.says(t, "spec", "You are on main. Should I commit there, or create a branch first?")
	r.set(t, "spec", "idle")
	r.clock.jump(2 * closeWait)
	r.set(t, "spec", "idle")
	for _, tm := range r.timers {
		r.m.Update(tm)
	}
	r.m.notice = ""
	if b := bottomLine(r.m); r.stops != 0 || len(r.starts) != 0 || r.m.closing.phase != closeWaiting || !strings.Contains(b, "/close waits for you in spec") {
		t.Fatalf("stops %d starts %v phase %v bottom %q", r.stops, r.starts, r.m.closing.phase, b)
	}
	// Answered: it works, then writes the summary: now it restarts.
	r.set(t, "spec", "working")
	r.finish(t, "spec")
	if r.stops != 1 || len(r.starts) != 1 || r.m.notice != "Closed spec: it starts again as a new conversation" {
		t.Errorf("stops %d starts %v notice %q", r.stops, r.starts, r.m.notice)
	}
}

// A /close so quick that no poll saw it work still counts once its summary
// is there.
func TestCloseSummaryWithoutAPollSeeingWork(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "solo")
	r.finish(t, "solo")
	if r.stops != 1 || len(r.starts) != 1 {
		t.Errorf("stops %d starts %v notice %q", r.stops, r.starts, r.m.notice)
	}
}

func TestCloseSummaryLabels(t *testing.T) {
	for text, want := range map[string]bool{
		closeSummaryText: true,
		"**Memory:** nothing new\n**Git:** abc1234 x":                           true,
		"- Git: skipped, not a git repo\n- Open loops: none":                    true,
		"Git: on main. Should I commit there?":                                  false,
		"Should I commit on main (Git: main) or branch first? Open loops: none": false,
		"": false,
	} {
		if got := closeSummary(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

// "/close" left in the box: the notice says so, not "typed nothing".
func TestCloseLeftInTheBoxSaysSo(t *testing.T) {
	for err, want := range map[error]string{
		errCommandLeft:     "Not closed: /close was left in spec's input box without Enter",
		errCommandMenuLeft: "Not closed: Claude's command menu in spec does not put /close first, so Arbor did not press Enter; /close is left in its input box",
	} {
		r := newCloseEnv(t)
		r.send.fail = err
		selectAgent(t, r.m, "spec")
		colon(r.m, "close")
		closeStep(r.m, pressCmd(r.m, "y"))
		if r.m.closing.phase != closeNone || !strings.HasPrefix(r.m.notice, want) || strings.Contains(r.m.notice, "typed nothing") {
			t.Errorf("phase %v notice %q", r.m.closing.phase, r.m.notice)
		}
		if r.m.ws.ClosingAgent("spec", "", time.Now()) {
			t.Error("the claim was kept")
		}
	}
}

// Esc while "/close" is being typed stops the typing (its context ends, so no
// Enter follows) and the claim goes back, also when Esc comes before the
// claim was written; the late result does nothing.
func TestCloseEscWhileTyping(t *testing.T) {
	for _, when := range []string{"before the claim", "while typing"} {
		t.Run(when, func(t *testing.T) {
			r := newCloseEnv(t)
			m := r.m
			started, stopped := make(chan struct{}), make(chan error, 1)
			m.leadSendFn = func(ctx context.Context, _ autopilot.Target, _ string) error {
				close(started)
				<-ctx.Done()
				stopped <- ctx.Err()
				return ctx.Err()
			}
			var lock *workspace.Lock
			if when == "before the claim" {
				var err error
				if lock, err = m.ws.TypingLock(time.Second); err != nil {
					t.Fatal(err)
				}
			}
			selectAgent(t, m, "spec")
			colon(m, "close")
			cmd := pressCmd(m, "y")
			done := make(chan tea.Msg, 1)
			go func() { done <- cmd() }()
			if when == "while typing" {
				<-started
				if !m.ws.ClosingAgent("spec", "", time.Now()) {
					t.Error("not claimed while typing")
				}
			}
			press(m, "esc")
			if m.closing.phase != closeNone || !strings.Contains(m.notice, "cancelled") {
				t.Fatalf("Esc: phase %v notice %q", m.closing.phase, m.notice)
			}
			if lock != nil {
				lock.Release()
			}
			msg := <-done
			if when == "while typing" {
				if err := <-stopped; err == nil {
					t.Error("the typing was not stopped")
				}
			}
			m.Update(msg) // late: does nothing
			if m.closing.phase != closeNone || m.ws.ClosingAgent("spec", "", time.Now()) {
				t.Errorf("after the late result: phase %v, claimed %v", m.closing.phase, m.ws.ClosingAgent("spec", "", time.Now()))
			}
		})
	}
}

// A late result of a cancelled close does not move, end or release a newer
// one.
func TestCloseLateResultLeavesANewerCloseAlone(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	selectAgent(t, m, "spec")
	colon(m, "close")
	old := pressCmd(m, "y")
	press(m, "esc")
	selectAgent(t, m, "solo")
	colon(m, "close")
	newer := pressCmd(m, "y")
	if m.closing.phase != closeTyping {
		t.Fatalf("phase %v %q", m.closing.phase, m.notice)
	}
	r.send.fail = errors.New("boom") // the old one's typing fails late
	m.Update(old())
	if m.closing.phase != closeTyping || m.closing.name != "solo" {
		t.Fatalf("the late result moved the newer close: %v %q", m.closing.phase, m.notice)
	}
	r.send.fail = nil
	m.Update(newer())
	if m.closing.phase != closeWaiting || !m.ws.ClosingAgent("solo", "", time.Now()) {
		t.Errorf("the newer close: %v %q", m.closing.phase, m.notice)
	}
	m.Update(closeTypedMsg{token: "someone-else", err: errors.New("late")})
	m.Update(closeSummaryMsg{token: "someone-else", done: true})
	if m.closing.phase != closeWaiting || r.stops != 0 {
		t.Errorf("a stranger's message moved it: %v stops %d", m.closing.phase, r.stops)
	}
}

// A nudge that started before a :close waits for the typing lock the close
// holds while it claims and types, and then leaves the claimed lead alone.
func TestTheNudgeWaitsForACloseThatTypes(t *testing.T) {
	was := typingLockWait
	typingLockWait = 5 * time.Second
	t.Cleanup(func() { typingLockWait = was })
	now := time.Now()
	ws := workspace.Open(t.TempDir())
	brief := ws.BriefPath("p1")
	if err := os.MkdirAll(filepath.Dir(brief), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brief, []byte("# Brief\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-3 * 24 * time.Hour)
	if err := os.Chtimes(brief, old, old); err != nil {
		t.Fatal(err)
	}
	mem := map[string]time.Time{workspace.ActivityKey("p1", "lead"): now.Add(-time.Hour)}
	seen := []inboxview.LeadSeen{{Key: "k", Name: "lead", TmuxName: "lead", ProjectID: "p1", Project: "proj"}}
	targets := map[string]leadTarget{"k": {target: autopilotTestTarget, usable: true, idle: true}}
	lock, err := ws.TypingLock(time.Second) // the close holds it
	if err != nil {
		t.Fatal(err)
	}
	send := &fakeSend{}
	done := make(chan leadKeepMsg, 1)
	go func() { done <- leadKeepRun(ws, seen, targets, mem, "", now, 2, send.send) }()
	time.Sleep(100 * time.Millisecond)
	if err := ws.ClaimClose(workspace.CloseKey("p1", "lead"), workspace.CloseClaim{Token: "c", Session: "lead", Pane: "%7", Until: now.Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	lock.Release()
	out := <-done
	if len(send.all()) != 0 || len(out.events) != 0 {
		t.Errorf("the nudge typed into a lead being closed: %v %v", send.all(), out.events)
	}
}

// The skill may write its report in the same message as its question (seen
// live): that waits; the answer's last message, with no question, ends it.
func TestCloseReportWithAQuestionWaits(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	r.set(t, "spec", "working")
	r.says(t, "spec", "I haven't committed yet, because you're on `main`. Do you want it committed there, or on a new branch first?\n\n"+closeSummaryText)
	r.set(t, "spec", "idle")
	r.clock.jump(2 * closeWait)
	r.set(t, "spec", "idle")
	if r.stops != 0 || r.m.closing.phase != closeWaiting || r.m.closing.ownerSince.IsZero() {
		t.Fatalf("a report with a question: stops %d phase %v notice %q", r.stops, r.m.closing.phase, r.m.notice)
	}
	r.set(t, "spec", "working")
	r.says(t, "spec", "Committed abc1234 on main. Run `/rename tidy-up?` if you like.")
	r.set(t, "spec", "idle")
	if r.stops != 1 || len(r.starts) != 1 {
		t.Errorf("after the answer: stops %d starts %v notice %q", r.stops, r.starts, r.m.notice)
	}
}

func TestAsksQuestion(t *testing.T) {
	for text, want := range map[string]bool{
		"Commit on main, or branch first?":        true,
		"Done.\n```\nwhat?\n```\nAll set.":        false,
		"Run `ls -la ?` now.":                     false,
		closeSummaryText:                          false,
		"Memory: x\nGit: waiting on your answer?": true,
	} {
		if got := asksQuestion(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

// The close's own notice gives way once the agent waits for the owner, so
// the bottom line says so without a key press (seen live: the notice stayed).
func TestTheBottomLineSaysItWaitsForYou(t *testing.T) {
	for _, how := range []string{"needs-you", "prose"} {
		r := newCloseEnv(t)
		r.ask(t, "spec")
		if !strings.HasPrefix(r.m.notice, "Typed /close into spec") {
			t.Fatalf("notice %q", r.m.notice)
		}
		r.set(t, "spec", "working")
		if how == "needs-you" {
			r.set(t, "spec", "needs-you")
		} else {
			r.says(t, "spec", "Commit on main, or branch first?")
			r.set(t, "spec", "idle")
		}
		if b := bottomLine(r.m); !strings.Contains(b, "Closing spec: /close waits for you in spec") {
			t.Errorf("%s: bottom line %q", how, b)
		}
	}
}

// Regression: an agent that runs as z4-2 but whose conversation is
// named z4 is "z4" on the list, and :close asked "Close z4-2?" and said
// "Typed /close into z4-2" while its failures said z4. Every line the owner
// reads uses the list's name; the start and the record keep the tmux name.
func TestCloseUsesTheListsNameEverywhere(t *testing.T) {
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	row, _ := r.m.agents.CursorRow()
	row.Name = "spec-shown" // the list shows the conversation's own name
	project := r.m.rowProject(row)
	if why := r.m.keysIn(project, func() { r.m.closeAsk(row, project, row.Name, false) }); why != "" {
		t.Fatal(why)
	}
	if b := bottomLine(r.m); !strings.Contains(b, "Close spec-shown? It runs /close") {
		t.Fatalf("bottom line %q", b)
	}
	closeStep(r.m, pressCmd(r.m, "y"))
	if !strings.HasPrefix(r.m.notice, "Typed /close into spec-shown;") {
		t.Fatalf("notice %q", r.m.notice)
	}
	if r.m.closing.name != "spec" {
		t.Fatalf("the tmux name became %q", r.m.closing.name)
	}
	r.set(t, "spec", "working")
	r.finish(t, "spec")
	if len(r.starts) != 1 || !strings.HasSuffix(r.starts[0], " spec") {
		t.Fatalf("started %v, want under its tmux name", r.starts)
	}
	if !strings.Contains(r.m.notice, "spec-shown") || strings.Contains(r.m.notice, "Closed spec:") {
		t.Errorf("notice %q", r.m.notice)
	}
}

// closeUUID is the shape of the conversation id :close gives a new conversation.
var closeUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
