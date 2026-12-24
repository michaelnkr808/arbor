package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type manyAgent struct {
	kind      programs.Kind
	name, dir string
	pane      string
	pid       int
	conv      string
}

type manyAgents struct {
	*notifyDesk
	agents []manyAgent
}

func workingScreenOf(t *testing.T, k programs.Kind) string {
	t.Helper()
	file := map[string]string{
		programs.IDOpenCode:    "../agentsview/testdata/opencode/working-answering-120.txt",
		programs.IDGrok:        "../tmuxdesk/testdata/grok/working-shell-command.txt",
		programs.IDAntigravity: "",
		programs.IDMuse:        "../agentsview/testdata/muse/working-120.txt",
	}[k.ID]
	switch {
	case k.IsClaudeCode():
		return ""
	case k.IsCodex():
		return workingScreen
	case file == "":
		return "> explain the prompt\n⣾  Generating...\n────────────────\n>\n────────────────\nesc to cancel                                  Gemini 3 Pro\n"
	}
	b, err := os.ReadFile(filepath.FromSlash(file))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newManyAgents(t *testing.T, n int) *manyAgents {
	t.Helper()
	return newAgentsOf(t, n, programs.All())
}

func newAgentsOf(t *testing.T, n int, kinds []programs.Kind) *manyAgents {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	e := &manyAgents{notifyDesk: newNotifyDesk(t)}
	screens, bin := t.TempDir(), t.TempDir()
	t.Setenv("FAKE_TMUX_CAPDIR", screens)
	for _, k := range programs.All() {
		if err := os.WriteFile(filepath.Join(bin, k.Program), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	canStart(e.m)
	for i := range n {
		k := kinds[i%len(kinds)]
		a := manyAgent{kind: k, name: fmt.Sprintf("m%03d-%s", n-i, k.Runtime), pid: 60001 + i, pane: fmt.Sprintf("%%%d", 1001+i)}
		a.conv = fmt.Sprintf("0199aaaa-0000-4000-8000-%012d", i)
		if k.IsOpenCode() {
			a.conv = fmt.Sprintf("ses_%012dabcdefghijklmn", i)
		}
		a.dir = filepath.Join(e.ws.Home(), "worktrees", e.a.ID, a.name)
		if err := os.MkdirAll(a.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(screens, "_"+a.pane[1:]), []byte(workingScreenOf(t, k)), 0o644); err != nil {
			t.Fatal(err)
		}
		e.agents = append(e.agents, a)
	}
	return e
}

func (e *manyAgents) start(agents []manyAgent) {
	for _, a := range agents {
		e.m.Update(agentsview.AgentStartedMsg{Name: a.name, Requested: a.name, Runtime: a.kind.Runtime, Program: a.kind.Program, ProjectID: e.a.ID, Conv: a.conv,
			Wt: &agentsview.WorktreeMade{Path: a.dir, Branch: "arbor/" + a.name, Base: "main", Title: a.name, Pane: a.pane, PID: a.pid, Start: listedStart, Server: "srv"}})
	}
	e.m.agents.Inner().Polling = false
}

func (e *manyAgents) running(agents []manyAgent) {
	var names, panes []string
	var claude []fakeSession
	e.procs = map[int]int{}
	for i := len(agents) - 1; i >= 0; i-- {
		a := agents[i]
		names = append(names, a.name)
		if a.kind.IsClaudeCode() {
			panes = append(panes, fmt.Sprintf("%d\t%s\t%s", a.pid, a.name, a.pane))
			e.procs[a.pid] = 1
			claude = append(claude, fakeSession{ID: "c" + a.conv[len(a.conv)-7:], Name: a.name, Cwd: a.dir, State: "working", Status: "busy", PID: a.pid, SessionID: a.conv})
			continue
		}
		panes = append(panes, a.name+"\t"+a.pane+"\t"+a.kind.Process()+"\t"+a.dir+"\t1700000000\t/usr/bin/env /opt/homebrew/bin/"+a.kind.Program)
	}
	e.setSessions(names...)
	e.setPanes(panes...)
	e.listing(claude...)
}

func (e *manyAgents) polls(t *testing.T, n int) {
	t.Helper()
	for range n {
		e.pollAndSend(t)
	}
}

func (e *manyAgents) wantAllRunning(t *testing.T, when string) {
	t.Helper()
	rows := map[string][]string{}
	for _, r := range e.m.agents.AgentRows() {
		if !r.Header && !r.Head {
			rows[r.Name] = append(rows[r.Name], r.State)
		}
	}
	records := map[string][]*tree.Node{}
	for _, n := range onDisk(t, e.ws, e.a).State().Nodes {
		if n.Type == tree.NodeAgent {
			records[n.Process.TmuxSession] = append(records[n.Process.TmuxSession], n)
		}
	}
	bad := 0
	for _, a := range e.agents {
		row, rec := rows[a.name], records[a.name]
		switch {
		case len(row) != 1:
			t.Errorf("%s: %s has rows %q, want one", when, a.name, row)
		case !slices.Contains([]string{"working", "starting", "running", "unknown"}, strings.Fields(row[0] + " -")[0]):
			t.Errorf("%s: %s is %q while it works", when, a.name, row[0])
		case len(rec) != 1 || rec[0].Status == tree.StatusKilled || rec[0].StoppedByRestart || rec[0].Paused:
			t.Errorf("%s: %s has %d records, want one running", when, a.name, len(rec))
		default:
			continue
		}
		if bad++; bad == 5 {
			t.Fatalf("%s: and maybe more", when)
		}
	}
	if recs := todaysRecords(t, e.deskEnv); len(recs) != 0 {
		t.Errorf("%s: %d agents went to Recent, the first %+v", when, len(recs), recs[0])
	}
	if got := e.alerts(t); len(got) != 0 {
		t.Errorf("%s: notices about running agents: %q", when, got)
	}
}

func TestAHundredAgentsOfEveryProgramKeepTheirRowsAndRecordsAndRBringsAllOfThemBack(t *testing.T) {
	const n = 100
	e := newManyAgents(t, n)
	e.desk.ScreenTime = 20 * time.Millisecond
	first := e.agents[:n/2]
	e.start(first)
	e.running(first)
	e.polls(t, 1)
	e.start(e.agents[n/2:])
	e.running(e.agents)
	e.polls(t, agentsview.MissesToRemove+1)
	e.wantAllRunning(t, "while they run")

	reopen(t, e.deskEnv)
	e.polls(t, agentsview.MissesToRemove-1)
	e.wantAllRunning(t, "after Arbor was opened again")

	e.running(nil)
	reopen(t, e.deskEnv)
	e.polls(t, agentsview.MissesToRemove-1)
	press(e.m, "R")
	if want := fmt.Sprintf("Restore %d agents? y/n", n); !e.m.tv.RestorePending() || !strings.Contains(e.m.tv.RestorePrompt(), want) {
		t.Errorf("after the tmux server died R says %q (notice %q), want %q", e.m.tv.RestorePrompt(), e.m.notice, want)
	}
}

func (e *manyAgents) keepConversations(t *testing.T) {
	t.Helper()
	home := e.userHome
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("XDG_DATA_HOME", "")
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	last := map[string]string{}
	for _, a := range e.agents {
		dir, err := filepath.EvalSymlinks(a.dir)
		if err != nil {
			t.Fatal(err)
		}
		put(filepath.Join(a.dir, ".git", "HEAD"), "ref: refs/heads/arbor/"+a.name+"\n")
		for _, d := range []string{"objects", "refs"} {
			if err := os.MkdirAll(filepath.Join(a.dir, ".git", d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		switch k := a.kind; {
		case k.IsClaudeCode():
			put(filepath.Join(e.userHome, ".claude", "projects", crew.Slug(dir), a.conv+".jsonl"), "{}\n")
		case k.IsCodex():
			put(filepath.Join(home, ".codex", "sessions", "2026", "12", "01", "rollout-2026-12-01T10-00-00-"+a.conv+".jsonl"),
				`{"type":"session_meta","payload":{"id":"`+a.conv+`","cwd":"`+a.dir+`","originator":"codex-tui","source":"cli","timestamp":"2026-12-01T10:00:00.000Z"}}`+"\n")
		case k.IsAntigravity():
			last[a.dir] = a.conv
			put(filepath.Join(home, ".gemini", "antigravity-cli", "conversations", a.conv+".db"), "x")
		case k.IsMuse():
			at := filepath.Join(home, ".local", "share", "muse", "sessions", "2026", "12", "17", a.conv)
			put(filepath.Join(at, "session.jsonl"), `{"payload":{"kind":"metadata","record":{"workspace_root":"`+a.dir+`"}}}`+"\n")
			put(filepath.Join(at, ".session.lock"), "")
		}
	}
	if len(last) > 0 {
		text, err := json.Marshal(last)
		if err != nil {
			t.Fatal(err)
		}
		put(filepath.Join(home, ".gemini", "antigravity-cli", "cache", "last_conversations.json"), string(text))
	}
}

func TestRAndYBringBackThirteenAgentsOfEachProgram(t *testing.T) {
	const n = 13
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			e := newAgentsOf(t, n, []programs.Kind{k})
			e.keepConversations(t)
			e.start(e.agents)
			e.running(e.agents)
			e.poll(t)
			e.poll(t)
			e.running(nil)
			reopen(t, e.deskEnv)
			for range agentsview.MissesToRemove - 1 {
				e.poll(t)
			}
			byName := map[string]manyAgent{}
			for _, a := range e.agents {
				byName[a.name] = a
				if r := agentNamed(e.m.tree, a.name); r == nil || !r.StoppedByRestart {
					t.Fatalf("%s is not stopped by the restart: %+v", a.name, r)
				} else if r.ResumeID == "" {
					r.ResumeID = a.conv
				}
			}
			started := map[string]int{}
			e.m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
				started[o.Name]++
				if a := byName[o.Name]; o.Resume != a.conv || o.Dir != a.dir {
					t.Errorf("%s came back in %q of %s, want %q of %s", o.Name, o.Resume, o.Dir, a.conv, a.dir)
				}
				return tmuxdesk.Started{Name: o.Name, Pane: fmt.Sprintf("%%%d", 2000+len(started)), PID: os.Getpid()}, false, nil
			})
			press(e.m, "R")
			if want := fmt.Sprintf("Restore %d agents? y/n", n); !strings.Contains(bottomLine(e.m), want) {
				t.Fatalf("R says %q (notice %q), want %q", bottomLine(e.m), e.m.notice, want)
			}
			server := filepath.Join(t.TempDir(), "server")
			if err := os.WriteFile(server, []byte("1700000900:4242\t\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("FAKE_TMUX_LIST", server)
			round := reflect.ValueOf(pressCmd(e.m, "y")())
			for i := range round.Len() {
				e.m.Update(round.Index(i).Interface().(tea.Cmd)())
			}
			for _, a := range e.agents {
				r := agentNamed(e.m.tree, a.name)
				if started[a.name] != 1 || r == nil || r.StoppedByRestart || !strings.HasPrefix(r.Process.TmuxPane, "%20") {
					t.Fatalf("%s was started %d times, its record stopped or gone %v (notice %q)", a.name, started[a.name], r == nil || r.StoppedByRestart, e.m.notice)
				}
			}
		})
	}
}
