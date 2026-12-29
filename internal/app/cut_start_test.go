package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	cutConv    = "0199aaaa-0000-4000-8000-000000000001"
	cutNewConv = "0199bbbb-0000-4000-8000-000000000002"
	cutNewSes  = "ses_000000000002abcdefghijklmn"
)

type cutRig struct {
	*claudeEnv
	t      *testing.T
	k      programs.Kind
	desk   *tmuxdesk.Desk
	socket string
	dir    string
	conv   string
}

func eachCutProgram(t *testing.T, run func(t *testing.T, r *cutRig)) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	stand := buildFoundStandIn(t)
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) { run(t, newCutRig(t, k, stand)) })
	}
}

func newCutRig(t *testing.T, k programs.Kind, stand string) *cutRig {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	r := &cutRig{claudeEnv: newClaudeEnv(t), t: t, k: k, socket: fmt.Sprintf("arbor-cut-%d", rand.Intn(1_000_000)), conv: cutConv}
	if k.IsOpenCode() {
		r.conv = fmt.Sprintf("ses_%012dabcdefghijklmn", rand.Int63n(1e12))
	}
	home := r.userHome
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	agentsview.SetStandInPS(claudecode.PSStart)
	t.Cleanup(func() { agentsview.SetStandInPS(psStandIn) })
	bin := t.TempDir()
	data, err := os.ReadFile(stand)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{k.Program, k.Process()} {
		if err := os.WriteFile(filepath.Join(bin, name), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	r.dir = filepath.Join(r.ws.Home(), "worktrees", r.a.ID, "keen")
	r.put(filepath.Join(r.dir, ".git", "HEAD"), "ref: refs/heads/arbor/keen\n")
	for _, d := range []string{"objects", "refs"} {
		if err := os.MkdirAll(filepath.Join(r.dir, ".git", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r.keepConversation()
	r.tmux("new-session", "-d", "-s", "keeper", "-x", "160", "-y", "40", "sleep", "600")
	t.Cleanup(func() {
		for _, name := range strings.Fields(r.tmux("list-sessions", "-F", "#{session_name}")) {
			_ = exec.Command("tmux", "-L", r.socket, "kill-session", "-t", "="+name).Run()
		}
	})
	r.desk = tmuxdesk.New()
	r.desk.Socket = r.socket
	r.desk.Getenv = func(string) string { return "" }
	r.m.EnableDesk(r.desk)
	canStart(r.m)
	n, err := r.m.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRuntime, n.Paused, n.ResumeID, n.ClaudeCwd, n.WorktreePath, n.WorktreeBranch = k.Runtime, true, r.conv, r.dir, r.dir, "arbor/keen"
	n.Kept, n.AskedName, n.GivenID = true, "keen", r.conv
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "keen", "%77", 0
	r.m.persist()
	return r
}

func (r *cutRig) put(path, text string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *cutRig) keepConversation() {
	r.t.Helper()
	home := r.userHome
	switch k := r.k; {
	case k.IsClaudeCode():
		real, err := filepath.EvalSymlinks(r.dir)
		if err != nil {
			r.t.Fatal(err)
		}
		r.put(filepath.Join(home, ".claude", "projects", crew.Slug(real), r.conv+".jsonl"), "{}\n")
	case k.IsCodex():
		r.put(filepath.Join(home, ".codex", "sessions", "2026", "12", "01", "rollout-2026-12-01T10-00-00-"+r.conv+".jsonl"),
			`{"type":"session_meta","payload":{"id":"`+r.conv+`","cwd":"`+r.dir+`","originator":"codex-tui","source":"cli","timestamp":"2026-12-01T10:00:00.000Z"}}`+"\n")
	case k.IsAntigravity():
		r.put(filepath.Join(home, ".gemini", "antigravity-cli", "conversations", r.conv+".db"), "x")
		r.put(filepath.Join(home, ".gemini", "antigravity-cli", "cache", "last_conversations.json"), `{"`+r.dir+`": "`+r.conv+`"}`)
	case k.IsMuse():
		at := filepath.Join(home, ".local", "share", "muse", "sessions", "2026", "12", "17", r.conv)
		r.put(filepath.Join(at, "session.jsonl"), `{"payload":{"kind":"metadata","record":{"workspace_root":"`+r.dir+`"}}}`+"\n")
		r.put(filepath.Join(at, ".session.lock"), "")
	}
}

func (r *cutRig) tmux(args ...string) string {
	r.t.Helper()
	out, err := exec.Command("tmux", append([]string{"-L", r.socket, "-f", "/dev/null"}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("tmux %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *cutRig) agents() []string {
	r.t.Helper()
	var out []string
	for _, l := range strings.Split(r.tmux("list-panes", "-a", "-F", "#{session_name} #{pane_id} #{pane_pid}"), "\n") {
		if !strings.HasPrefix(l, "keeper ") {
			out = append(out, l)
		}
	}
	return out
}

func (r *cutRig) arborGone() {
	r.t.Helper()
	path := filepath.Join(r.ws.Home(), "start-journal.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		r.t.Fatal(err)
	}
	var all map[string]map[string]map[string]any
	if err := json.Unmarshal(data, &all); err != nil {
		r.t.Fatalf("%v in %s", err, data)
	}
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		r.t.Fatal(err)
	}
	for _, part := range []string{"notes", "stops"} {
		for _, n := range all[part] {
			n["writer"] = gone.Process.Pid
		}
	}
	if data, err = json.Marshal(all); err == nil {
		err = os.WriteFile(path, data, 0o600)
	}
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *cutRig) reopen() {
	r.t.Helper()
	r.arborGone()
	r.m.releaseLogRole()
	m := openModel(r.t, r.ws, r.a, r.userHome)
	m.EnableClaude(r.client())
	m.agents.Inner().PollEvery = time.Millisecond
	m.EnableDesk(r.desk)
	canStart(m)
	r.m = m
	oneOnAt(m, 120, 40)
	m.showViewRaw(common.ViewAgents)
}

func (r *cutRig) polls(n int) {
	r.t.Helper()
	for range n {
		r.m.agents.Inner().Polling = false
		r.listClaude()
		r.poll(r.t)
	}
}

func (r *cutRig) listClaude() {
	if !r.k.IsClaudeCode() {
		return
	}
	var all []fakeSession
	for i, l := range r.agents() {
		f := strings.Fields(l)
		pid, _ := strconv.Atoi(f[2])
		words, _ := tmuxdesk.ProcessArgv(pid)
		id := ""
		for j, w := range words {
			if (w == "--resume" || w == "--session-id") && j+1 < len(words) {
				id = words[j+1]
			}
		}
		all = append(all, fakeSession{ID: fmt.Sprintf("c%07d", i+1), Name: f[0], Cwd: r.dir, Status: "idle", PID: pid, SessionID: id})
	}
	r.listing(all...)
}

func (r *cutRig) oneOf(what string) *tree.Node {
	r.t.Helper()
	panes := r.agents()
	if len(panes) != 1 {
		r.t.Fatalf("%s: %d agents run, want one: %q (notice %q)", what, len(panes), panes, r.m.notice)
	}
	var recs []*tree.Node
	for _, n := range onDisk(r.t, r.ws, r.a).State().Nodes {
		if n.Type == tree.NodeAgent && n.Status != tree.StatusKilled {
			recs = append(recs, n)
		}
	}
	if len(recs) != 1 {
		r.t.Fatalf("%s: %d records, want one", what, len(recs))
	}
	p := recs[0].Process
	if got := fmt.Sprintf("%s %s %d", p.TmuxSession, p.TmuxPane, p.TmuxPID); got != panes[0] || recs[0].Paused || recs[0].StoppedByRestart {
		r.t.Fatalf("%s: the record follows %q (paused %v, stopped %v), and %q runs (notice %q)", what, got, recs[0].Paused, recs[0].StoppedByRestart, panes[0], r.m.notice)
	}
	rows := 0
	for _, row := range r.m.agents.AgentRows() {
		if !row.Header && !row.Head {
			rows++
		}
	}
	if rows != 1 {
		r.t.Fatalf("%s: %d rows, want one", what, rows)
	}
	return recs[0]
}

func (r *cutRig) restore() error {
	n := agentNamed(r.m.tree, "keen")
	_, err := r.m.agents.RestoreAgent(context.Background(), agentsview.RestoreSpec{Runtime: r.k.Runtime, ID: r.conv, Dir: r.dir, Name: "keen", AskedName: "keen", ProjectID: r.a.ID, Node: n.ID})
	return err
}

func (r *cutRig) resume() error {
	_, _, err := r.m.agents.ResumePaused(context.Background(), r.k.Runtime, r.conv, r.dir, "keen", false)
	return err
}

func TestAStartArborStoppedBeforeRecordingIsTakenBackAsItsOwnRow(t *testing.T) {
	ways := []struct {
		name  string
		start func(r *cutRig) error
	}{
		{"R", (*cutRig).restore},
		{"w", (*cutRig).resume},
	}
	for _, way := range ways {
		t.Run(way.name, func(t *testing.T) {
			eachCutProgram(t, func(t *testing.T, r *cutRig) {
				if err := way.start(r); err != nil {
					t.Fatal(err)
				}
				r.reopen()
				if err := way.start(r); err == nil {
					t.Errorf("%s started the agent again while its first start runs", way.name)
				}
				r.polls(3)
				if n := r.oneOf(way.name); n.ResumeID != r.conv {
					t.Errorf("the record is in %q, want %q", n.ResumeID, r.conv)
				}
				if text := dayLog(t, r.claudeEnv); strings.Count(text, "Agent \"keen\" runs again: Arbor quit while it was bringing it back") != 1 {
					t.Errorf("the log does not say once that the agent runs again:\n%s", text)
				}
				press(r.m, "R")
				if r.m.tv.RestorePending() {
					t.Errorf("R offers %q while the agent runs", r.m.tv.RestorePrompt())
				}
			})
		})
	}
}

func TestACloseCutOffAfterItsNewStartLeavesOneProcessAndItsRecord(t *testing.T) {
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		ctx, a, want := context.Background(), &r.m.agents, ""
		var err error
		switch k := r.k; {
		case k.IsClaudeCode():
			_, err = a.StartFresh(ctx, r.dir, "keen", false)
		case k.IsCodex():
			_, err = a.StartCodexFresh(ctx, r.dir, "keen", false, "", "")
		case k.IsOpenCode():
			want = cutNewSes
			_, err = a.StartOpenCodeFresh(ctx, r.dir, "keen", want)
		case k.IsGrok():
			want = cutNewConv
			_, err = a.StartGrokFresh(ctx, r.dir, "keen", want)
		default:
			_, err = a.StartScreenFresh(ctx, k, r.dir, "keen", false, "")
		}
		if err != nil {
			t.Fatal(err)
		}
		r.reopen()
		if err := r.resume(); err == nil {
			t.Error("w went back to the old conversation while the new one runs")
		}
		r.polls(3)
		if n := r.oneOf("close"); n.ResumeID != want && !r.k.IsClaudeCode() {
			t.Errorf("the record is in %q, want %q", n.ResumeID, want)
		}
	})
}
