package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/musecli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const againConversation = "01a286a5-e6bd-4522-90f9-08f98ffb5131"

type againAgent struct {
	id            string
	onPath        func(t *testing.T)
	keeps         func(t *testing.T, home, dir string)
	model, effort string
}

func againAgents() []againAgent {
	return []againAgent{
		{programs.IDGrok, func(t *testing.T) { grokOnPath(t, true) }, func(*testing.T, string, string) {}, "grok-large", "xhigh"},
		{programs.IDAntigravity, agyOnPath, func(t *testing.T, home, dir string) { agyKeeps(t, home, dir, againConversation) }, "gemini-4-hydrogen-low", ""},
		{programs.IDMuse, museOnPath, func(t *testing.T, home, dir string) {
			t.Setenv("XDG_DATA_HOME", "")
			sdir := filepath.Join(musecli.DataDir(home), "sessions", "2026", "12", "17", againConversation)
			writeLines(t, filepath.Join(sdir, "session.jsonl"), `{"payload":{"kind":"metadata","record":{"workspace_root":"`+dir+`"}}}`)
			writeLines(t, filepath.Join(sdir, ".session.lock"), "")
		}, "muse-large", "ultra"},
	}
}

func startCommandAfter(t *testing.T, a againAgent, again func(s *State, k programs.Kind, dir string) error) []string {
	t.Helper()
	r, _ := resumeRig(t)
	r.s.agents.restore.fn = nil
	a.onPath(t)
	a.keeps(t, r.h.home, r.alpha.Path)
	k := programs.ByID(a.id)
	n, err := r.h.tree.AddAgentNode(tree.RootID, "again", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime, n.Process.TmuxSession = "again", true, k.Runtime, "again"
	n.AgentModel, n.AgentEffort = a.model, a.effort
	r.s.syncRoles()
	tmuxBin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	calls := filepath.Join(tmp, "calls.log")
	for name, file := range map[string]string{"FAKE_TMUX_PANES": "panes", "FAKE_TMUX_LIST": "sessions"} {
		writeLines(t, filepath.Join(tmp, file), "")
		t.Setenv(name, filepath.Join(tmp, file))
	}
	t.Setenv("FAKE_TMUX_LOG", calls)
	d := tmuxdesk.New()
	d.TmuxBin, d.Timeout, d.StartTimeout = tmuxBin, 5*time.Second, 5*time.Second
	d.Getenv = func(string) string { return "" }
	r.s.EnableDesk(d)
	if err := again(r.s, k, r.alpha.Path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	var starts [][]string
	for _, line := range strings.Split(string(data), "\n") {
		if words := strings.Split(line, "\x1f"); words[0] == "new-session" {
			starts = append(starts, words)
		}
	}
	if len(starts) != 1 {
		t.Fatalf("starts %q", starts)
	}
	return starts[0]
}

func checkStartsOnItsModelAndEffort(t *testing.T, newConversation bool, again func(s *State, k programs.Kind, dir string) error) {
	t.Helper()
	for _, a := range againAgents() {
		t.Run(programs.ByID(a.id).Name, func(t *testing.T) {
			words := startCommandAfter(t, a, again)
			after := func(flag string) string {
				if i := slices.Index(words, flag); i >= 0 && i+1 < len(words) {
					return words[i+1]
				}
				return ""
			}
			if after("--model") != a.model || after("--reasoning-effort") != a.effort || slices.Contains(words, "--effort") {
				t.Errorf("want model %q effort %q in %q", a.model, a.effort, words)
			}
			if slices.Contains(words, againConversation) == newConversation {
				t.Errorf("new conversation %v: %q", newConversation, words)
			}
		})
	}
}

func TestAResumeAfterAPauseStartsOnTheRecordedModelAndEffort(t *testing.T) {
	checkStartsOnItsModelAndEffort(t, false, func(s *State, k programs.Kind, dir string) error {
		_, _, err := s.ResumePaused(context.Background(), k.Runtime, againConversation, dir, "again", false)
		return err
	})
}

func TestARestartStartsOnTheRecordedModelAndEffort(t *testing.T) {
	checkStartsOnItsModelAndEffort(t, false, func(s *State, k programs.Kind, dir string) error {
		_, err := s.ResumeAgent(context.Background(), k.Runtime, againConversation, dir, "again", false)
		return err
	})
}

func TestARestoreStartsOnTheRecordedModelAndEffort(t *testing.T) {
	checkStartsOnItsModelAndEffort(t, false, func(s *State, k programs.Kind, dir string) error {
		r, _ := s.roles.get("again")
		_, err := s.RestoreAgent(context.Background(), RestoreSpec{Runtime: k.Runtime, ID: againConversation, Dir: dir, Name: "again", Model: r.Model, Effort: r.Effort})
		return err
	})
}

func TestACloseStartsANewConversationOnTheRecordedModelAndEffort(t *testing.T) {
	checkStartsOnItsModelAndEffort(t, true, func(s *State, k programs.Kind, dir string) error {
		if k.IsGrok() {
			_, err := s.StartGrokFresh(context.Background(), dir, "again", "5b6c7d8e-4444-4abc-9def-0123456789ab")
			return err
		}
		_, err := s.StartScreenFresh(context.Background(), k, dir, "again", false, "")
		return err
	})
}
