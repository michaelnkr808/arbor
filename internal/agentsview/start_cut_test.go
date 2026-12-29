package agentsview

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const cutID = "0199aaaa-0000-4000-8000-000000000001"

type cutStart struct {
	*branchRig
	k      programs.Kind
	run    func(...string) string
	socket string
	seen   string
	id     string
}

func newCutStart(t *testing.T, k programs.Kind) *cutStart {
	t.Helper()
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	_, socket, run := wTmux(t)
	r := &cutStart{branchRig: newBranchRig(t, tree.RuntimeClaude), k: k, run: run, socket: socket, seen: t.TempDir()}
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *--version*|*--help*|*features*) exit 3;; esac\n[ -e " + r.seen + "/want ] || exec sleep 600\nprintf '%s\\n' \"$@\" > " + r.seen + "/argv\nenv > " + r.seen + "/env\ntouch " + r.seen + "/done\nexec sleep 600\n"
	for _, name := range []string{k.Program, k.Process()} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	r.open()
	return r
}

type realFolders struct {
	*fakeGit
	dir string
}

func (g realFolders) CreateWorktree(_ context.Context, _, _, slug, _ string) (string, string, error) {
	path := filepath.Join(g.dir, slug)
	return path, "arbor/" + slug, os.MkdirAll(path, 0o755)
}

func (r *cutStart) conv() string {
	if r.id != "" {
		return r.id
	}
	if r.k.IsOpenCode() {
		return "ses_000000000001abcdefghijklmn"
	}
	return cutID
}

func (r *cutStart) open() {
	s := &State{}
	s.Start(r.h)
	d := tmuxdesk.New()
	d.Socket, d.Timeout, d.StartTimeout = r.socket, 30*time.Second, 60*time.Second
	d.Getenv = func(string) string { return "" }
	d.OpenCodeConfigDir = filepath.Join(r.seen, "oc")
	s.EnableDesk(d)
	s.SetOutsideOps("", claudecode.PSStart, nil)
	s.agents.Ctx = context.Background()
	s.agents.Started = map[string]StartedAgent{}
	s.SetBranchOps(realFolders{r.g, r.seen}, nil)
	r.s = s
}

func (r *cutStart) reopen(t *testing.T) {
	t.Helper()
	notes, err := r.h.ws.StartNotes()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range notes {
		n.Writer = goneProcess(t)
		if err := r.h.ws.PutStartNote(n); err != nil {
			t.Fatal(err)
		}
	}
	r.open()
}

func goneProcess(t *testing.T) int {
	t.Helper()
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	return c.Process.Pid
}

func (r *cutStart) heal(t *testing.T) {
	t.Helper()
	look := lookAtStarts(context.Background(), r.s.desk, r.h.ws, claudecode.PSStart)
	if !look.read {
		t.Fatalf("the look was not read: %s", look.why)
	}
	r.s.takeCutStarts(look)
}

func (r *cutStart) notes(t *testing.T) int {
	t.Helper()
	notes, err := r.h.ws.StartNotes()
	if err != nil {
		t.Fatal(err)
	}
	owed := 0
	for _, n := range notes {
		if n.Taken {
			owed++
		}
	}
	return len(notes) - owed
}

func (r *cutStart) sessions() string {
	return strings.Join(strings.Fields(strings.ReplaceAll("\n"+r.run("list-sessions", "-F", "#{session_name}")+"\n", "\nkeeper\n", "\n")), " ")
}

func (r *cutStart) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited for %s; sessions %q", what, r.sessions())
		}
	}
}

func (r *cutStart) stopped(t *testing.T, name string) *tree.Node {
	t.Helper()
	n, err := r.h.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRuntime, n.Paused, n.ResumeID, n.ClaudeCwd = r.k.Runtime, true, r.conv(), r.alpha.Path
	n.Process.TmuxSession, n.Process.TmuxPane = name, "%77"
	r.s.syncRoles()
	r.s.RefreshNameClaims()
	return n
}

func (r *cutStart) again(name string) (tmuxdesk.Started, error) {
	st, _, err := r.s.startAgain()(context.Background(), tmuxdesk.StartOptions{Program: r.k.Program, Name: name, Dir: r.alpha.Path, Resume: r.conv(), ProjectID: r.alpha.ID, NoLeftover: true}, 0)
	return st, err
}

func eachCutStart(t *testing.T, run func(t *testing.T, r *cutStart)) {
	t.Helper()
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) { run(t, newCutStart(t, k)) })
	}
}

func TestANewAgentArborStoppedBeforeRecordingGetsItsRecordBack(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		opts := tmuxdesk.StartOptions{Program: r.k.Program, Name: "fresh", Dir: r.alpha.Path, Model: "make/m-1"}
		if msg := r.s.startAgentWith(opts, r.alpha.ID, "", false, "Impl")().(AgentStartedMsg); msg.Err != nil {
			t.Fatal(msg.Err)
		}
		r.reopen(t)
		if !r.s.notesWait(t, r) {
			t.Error("a poll may make a bare record of the agent before its start is taken back")
		}
		r.heal(t)
		st, ok := r.s.agents.Started["fresh"]
		if !ok || st.ProjectID != r.alpha.ID || st.Role != "Impl" || st.Model != "make/m-1" || st.Pane == "" || st.PID <= 1 || st.Start == "" || st.Program != r.k.Program {
			t.Errorf("its start is known as %+v (there %v)", st, ok)
		}
		if n := r.notes(t); n != 0 {
			t.Errorf("%d notes left", n)
		}
		if !strings.Contains(r.h.notice, "fresh") {
			t.Errorf("notice %q", r.h.notice)
		}
	})
}

func (m *State) notesWait(t *testing.T, r *cutStart) bool {
	t.Helper()
	look := lookAtStarts(context.Background(), m.desk, r.h.ws, claudecode.PSStart)
	look.read = false
	m.takeCutStarts(look)
	return m.WaitsToBeRecorded("fresh")
}

func TestANewAgentInAWorktreeArborStoppedBeforeRecordingGetsItsRecordBack(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		c := AgentChoice{Target: startTarget{Id: r.alpha.ID, Name: r.alpha.Name, Dir: r.alpha.Path}}
		if !r.k.IsClaudeCode() {
			c.startProgram = r.k.Program
			c.from = &agentPicker{}
		}
		cmd := r.s.startAgentInWorktree(&wherePlan{Choice: c, Name: "fresh", Base: "main"})
		if cmd == nil {
			t.Fatalf("no start: %q", r.h.notice)
		}
		msg := cmd().(AgentStartedMsg)
		if msg.Err != nil {
			t.Fatal(msg.Err)
		}
		r.reopen(t)
		r.heal(t)
		n := agentNodeNamed(r.h.tree, "fresh")
		if n == nil {
			t.Fatalf("no record; notice %q", r.h.notice)
		}
		if n.WorktreePath != msg.Wt.Path || n.WorktreeBranch != msg.Wt.Branch || n.AgentRuntime != r.k.Runtime || n.Process.TmuxPane != msg.Wt.Pane || n.Process.TmuxPID != msg.Wt.PID {
			t.Errorf("record %+v, started %+v", n, msg.Wt)
		}
		r.heal(t)
		if again := r.notes(t); again != 0 {
			t.Errorf("%d notes left", again)
		}
	})
}

func TestTheStartsMarkNeverReachesTheProgram(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		if err := os.WriteFile(filepath.Join(r.seen, "want"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		r.stopped(t, "keen")
		if _, err := r.again("keen"); err != nil {
			t.Fatal(err)
		}
		r.until(t, "the program's words", func() bool { _, err := os.Stat(filepath.Join(r.seen, "done")); return err == nil })
		for _, name := range []string{"argv", "env"} {
			data, err := os.ReadFile(filepath.Join(r.seen, name))
			if err != nil || len(data) == 0 || strings.Contains(string(data), "ARBOR_STARTED_") {
				t.Errorf("%s: %v\n%s", name, err, data)
			}
		}
		if out := r.run("list-panes", "-t", "=keen", "-F", "#{pane_start_command}"); tmuxdesk.TokenIn(out) == "" {
			t.Errorf("its pane has no mark: %q", out)
		}
	})
}

func TestAStartThatNeverHappenedIsGivenUpAndTheNextOneGoesOn(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		n := r.stopped(t, "keen")
		note := workspace.StartNote{Token: "abc123", Project: r.alpha.ID, Node: n.ID, Program: r.k.Program, Name: "keen", Session: "keen", Dir: r.alpha.Path, Conv: r.conv(), Writer: goneProcess(t), WriterStart: "then", At: time.Now()}
		if err := r.h.ws.PutStartNote(note); err != nil {
			t.Fatal(err)
		}
		if _, err := r.again("keen"); err != nil {
			t.Fatalf("a start that never happened blocks the next one: %v", err)
		}
		if got := r.sessions(); got != "keen" {
			t.Errorf("sessions %q", got)
		}
		note.Token, note.Session = "abc456", "gone"
		if err := r.h.ws.PutStartNote(note); err != nil {
			t.Fatal(err)
		}
		r.heal(t)
		if r.s.WaitsToBeRecorded("gone") || r.notes(t) != 1 {
			t.Errorf("the note was not given up: %d notes", r.notes(t))
		}
	})
}

func TestAStartUnderWayInAnotherWindowStartsNoSecond(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		n := r.stopped(t, "keen")
		other := exec.Command("sleep", "600")
		if err := other.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = other.Process.Kill(); _ = other.Wait() })
		start, err := claudecode.PSStart(other.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.h.ws.PutStartNote(workspace.StartNote{Token: "abc123", Project: r.alpha.ID, Node: n.ID, Program: r.k.Program, Name: "keen", Session: "keen", Conv: r.conv(), Writer: other.Process.Pid, WriterStart: start, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.again("keen"); err == nil || !strings.Contains(err.Error(), "another start of this agent is under way") {
			t.Errorf("err %v", err)
		}
		if got := r.sessions(); got != "" {
			t.Errorf("sessions %q", got)
		}
		r.heal(t)
		if r.notes(t) != 1 {
			t.Error("the other window's note was taken away")
		}
	})
}

func TestAPollDuringAStartMakesNoRecordOfItsOwn(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		waited := false
		real := r.s.desk.StartRecorded
		r.s.SetBranchOps(realFolders{r.g, r.seen}, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
			st, err := real(ctx, o)
			r.heal(t)
			waited = r.s.WaitsToBeRecorded("fresh")
			return st, err
		})
		opts := tmuxdesk.StartOptions{Program: r.k.Program, Name: "fresh", Dir: r.alpha.Path}
		msg := r.s.startAgentWith(opts, r.alpha.ID, "", false, "")().(AgentStartedMsg)
		if msg.Err != nil {
			t.Fatal(msg.Err)
		}
		if !waited {
			t.Error("a poll that sees the agent before tmux has answered its start may make a second record of it")
		}
		r.heal(t)
		if !r.s.WaitsToBeRecorded("fresh") {
			t.Error("a poll between tmux's answer and its record may make a second record of the agent")
		}
		r.s.HandleAgentStarted(msg)
		r.heal(t)
		if r.s.WaitsToBeRecorded("fresh") {
			t.Error("the agent still waits after its start was taken in")
		}
	})
}

func TestAStartThatCannotBeNotedStartsNothing(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		r.stopped(t, "keen")
		if err := os.MkdirAll(filepath.Join(r.h.ws.Home(), "start-journal.json", "x"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := r.again("keen"); err == nil || !tmuxdesk.StartedNothing(err) {
			t.Errorf("err %v", err)
		}
		if got := r.sessions(); got != "" {
			t.Errorf("sessions %q", got)
		}
	})
}

func TestAnAgentAnOlderArborStartedOnTheConversationIsNotStartedTwice(t *testing.T) {
	stand, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		for _, session := range []string{"keen", "other"} {
			t.Run(k.ID+"/"+session, func(t *testing.T) {
				r := newCutStart(t, k)
				r.stopped(t, "keen")
				pid, words := 0, []string{"/opt/bin/" + k.Process(), "resume", r.conv()}
				if !k.IsCodex() {
					words = []string{"/opt/bin/" + k.Process(), "--resume", r.conv()}
				}
				r.run("new-session", "-d", "-s", session, "-c", r.alpha.Path, stand, "600")
				pid, _ = strconv.Atoi(r.run("list-panes", "-t", "="+session, "-F", "#{pane_pid}"))
				lines, argv := processLines, processWords
				t.Cleanup(func() { processLines, processWords = lines, argv })
				processLines = func(context.Context) ([]processLine, error) {
					return []processLine{{pid, strings.Join(words, " ")}}, nil
				}
				processWords = func(int) ([]string, error) { return words, nil }
				st, err := r.again("keen")
				if got := r.sessions(); got != session {
					t.Errorf("sessions %q, want only %q", got, session)
				}
				if session == "keen" && (err != nil || st.PID != pid || st.Name != "keen") {
					t.Errorf("not taken back: %+v %v", st, err)
				}
				if session == "other" && (err == nil || !strings.Contains(err.Error(), "open already in tmux session other")) {
					t.Errorf("err %v", err)
				}
			})
		}
	}
}

func TestACutStartIsNotTakenOverARecordOfAnotherRunningProcess(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDCodex))
	n := r.stopped(t, "keen")
	if _, err := r.again("keen"); err != nil {
		t.Fatal(err)
	}
	start, err := claudecode.PSStart(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	n.Paused, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ClaudeStart = false, "%9", os.Getpid(), start
	r.reopen(t)
	r.heal(t)
	if n.Process.TmuxPID != os.Getpid() || r.notes(t) != 0 {
		t.Errorf("the record follows %+v now, %d notes", n.Process, r.notes(t))
	}
}

func TestAStartNoteKeepsEverythingItsMessageSaid(t *testing.T) {
	msg := AgentStartedMsg{Runtime: tree.RuntimeCodex, ProjectID: "p", Requested: "x", Role: "Impl", Effort: "high", Permission: "auto", Model: "m", Wt: &WorktreeMade{Path: "/w", Branch: "b", Base: "main", Title: "t", ParentName: "lead"}}
	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	var back AgentStartedMsg
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Role != msg.Role || back.Effort != msg.Effort || back.Permission != msg.Permission || *back.Wt != *msg.Wt {
		t.Errorf("back %+v", back)
	}
}
