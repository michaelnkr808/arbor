package agentsview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const replacedStart = "Thu Dec 10 17:00:00 2026"

func belowTheShell(r *answerRig, args map[int]string, jobs map[int]tmuxdesk.Job) {
	dir := filepath.Join(r.dir, "cards")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		panic(err)
	}
	starts := map[int]string{}
	for pid, a := range args {
		if !strings.HasPrefix(a, "claude") {
			continue
		}
		conv := "s1"
		if pid == 4242 {
			conv = "s0"
		}
		body := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"procStart":%q,"kind":"interactive"}`, pid, conv, replacedStart)
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(pid)+".json"), []byte(body), 0o600); err != nil {
			panic(err)
		}
		starts[pid] = replacedStart
	}
	ps := claudecode.FromTable(starts)
	r.s.SetOutsideOps(dir, ps, nil)
	r.s.desk.ReadStart = ps
	r.s.desk.ReadArgs = func(_ context.Context, pids []int) (map[int]string, error) {
		out := map[int]string{}
		for _, p := range pids {
			if a, ok := args[p]; ok {
				out[p] = a
			}
		}
		return out, nil
	}
	r.s.desk.ReadJob = func(_ context.Context, pid int) (tmuxdesk.Job, error) {
		if j, ok := jobs[pid]; ok {
			return j, nil
		}
		return tmuxdesk.Job{}, errors.New("ps: no such process")
	}
}

func TestAReplyRightAfterAWrappedAgentStartedAgainSaysItIsStarting(t *testing.T) {
	for _, replaced := range []bool{true, false} {
		r := newAnswerRig(t, idleClaudeScreen)
		t.Setenv("FAKE_TMUX_PANEINFO", "ag\tsh\t100\tsh")
		t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
		belowTheShell(r, map[int]string{100: "sh", 4343: "sh launch.sh"}, map[int]tmuxdesk.Job{4343: {PGID: 100, TPGID: 100, TTY: "ttys009"}})
		n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ClaudeID: "s1"}
		if replaced {
			n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ReplacedPID = "ag", "%7", 100, 4242
			r.h.nodes = map[string]*tree.Node{"s1": n}
		}
		cmd, _ := r.key("r")
		r.run(t, cmd)
		if !r.s.ReplyOpen() {
			t.Fatalf("replaced %v: the box did not open; notice %q", replaced, r.h.notice)
		}
		r.typeText("hello")
		cmd, _ = r.key("enter")
		r.run(t, cmd)
		if !replaced {
			if r.h.notice != "That pane isn't running the agent any more; nothing was typed. Your message is back in the box" || len(r.typed()) != 0 || !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Input.Value() != "hello" {
				t.Errorf("plain refusal: notice %q typed %q open %v box %q", r.h.notice, r.typed(), r.s.ReplyOpen(), r.s.agents.Answer.Reply.Input.Value())
			}
			continue
		}
		if r.h.notice != "ag is starting again; nothing was typed. Your message is kept: press r on ag in a moment, then Enter" || len(r.typed()) != 0 || r.s.ReplyOpen() || r.s.agents.Answer.Kept == nil {
			t.Errorf("starting again: notice %q typed %q open %v kept %v", r.h.notice, r.typed(), r.s.ReplyOpen(), r.s.agents.Answer.Kept)
		}
		n.Process.ReplacedPID = 0
		t.Setenv("FAKE_TMUX_PANEINFO", "ag\tclaude\t100\tclaude")
		cmd, _ = r.key("r")
		r.run(t, cmd)
		if r.s.agents.Answer.Reply.Input.Value() != "hello" {
			t.Fatalf("r did not bring the message back: box %q notice %q", r.s.agents.Answer.Reply.Input.Value(), r.h.notice)
		}
		r.setScreens(t, "_7", idleClaudeScreen, typedClaude("hello"))
		cmd, _ = r.key("enter")
		r.run(t, cmd)
		if got := r.typed(); len(got) != 2 || got[1] != "send-keys -t %7 Enter" || r.h.notice != "Replied to ag" {
			t.Errorf("r then Enter once the agent is up: typed %q notice %q", got, r.h.notice)
		}
	}
}

func TestAReplyRightAfterAWrappedAgentStartedAgainReachesItsOneClaude(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tsh\t100\tsh")
	t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
	belowTheShell(r, map[int]string{100: "sh", 4343: "claude --resume s1"}, map[int]tmuxdesk.Job{4343: {PGID: 100, TPGID: 100, TTY: "ttys009"}})
	n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ClaudeID: "s1", ResumeID: "s1"}
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ReplacedPID = "ag", "%7", 100, 4242
	r.h.nodes = map[string]*tree.Node{"s1": n}
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("hello"))
	cmd, _ := r.key("r")
	r.run(t, cmd)
	if !r.s.ReplyOpen() {
		t.Fatalf("the box did not open; notice %q", r.h.notice)
	}
	r.typeText("hello")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if got := r.typed(); len(got) != 2 || got[1] != "send-keys -t %7 Enter" || r.h.notice != "Replied to ag" || r.s.agents.Answer.Kept != nil {
		t.Fatalf("typed %q notice %q kept %v", got, r.h.notice, r.s.agents.Answer.Kept)
	}
}

func TestAReplyRightAfterAWrappedAgentStartedAgainStillRefusesWhenItCannotTell(t *testing.T) {
	fg := tmuxdesk.Job{PGID: 100, TPGID: 100, TTY: "ttys009"}
	for name, c := range map[string]struct {
		args map[int]string
		jobs map[int]tmuxdesk.Job
	}{
		"two claudes":                {map[int]string{4242: "claude", 4343: "claude --resume s1"}, map[int]tmuxdesk.Job{4242: fg, 4343: fg}},
		"claude in the background":   {map[int]string{4343: "claude --resume s1"}, map[int]tmuxdesk.Job{4343: {PGID: 4343, TPGID: 100, TTY: "ttys009"}}},
		"the shell prompt in front":  {map[int]string{4343: "sleep 1"}, map[int]tmuxdesk.Job{4343: {PGID: 4343, TPGID: 100, TTY: "ttys009"}}},
		"a non-claude program first": {map[int]string{4242: "vim notes", 4343: "claude --resume s1"}, map[int]tmuxdesk.Job{4242: {PGID: 4242, TPGID: 4242, TTY: "ttys009"}, 4343: {PGID: 4343, TPGID: 4242, TTY: "ttys009"}}},
		"ps fails on the job":        {map[int]string{4343: "claude --resume s1"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAnswerRig(t, idleClaudeScreen)
			t.Setenv("FAKE_TMUX_PANEINFO", "ag\tsh\t100\tsh")
			t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
			belowTheShell(r, c.args, c.jobs)
			n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ClaudeID: "s1"}
			n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ReplacedPID = "ag", "%7", 100, 4242
			r.h.nodes = map[string]*tree.Node{"s1": n}
			cmd, _ := r.key("r")
			r.run(t, cmd)
			r.typeText("hello")
			cmd, _ = r.key("enter")
			r.run(t, cmd)
			if r.h.notice != "ag is starting again; nothing was typed. Your message is kept: press r on ag in a moment, then Enter" || len(r.typed()) != 0 || r.s.agents.Answer.Kept == nil {
				t.Errorf("notice %q typed %q kept %v", r.h.notice, r.typed(), r.s.agents.Answer.Kept)
			}
		})
	}
}

func TestAReplyRightAfterAWrappedAgentStartedAgainBeforeItsBoxIsDrawnSaysItIsStarting(t *testing.T) {
	for name, c := range map[string]struct {
		args    map[int]string
		resume  string
		screens []string
	}{
		"the box not drawn yet":  {map[int]string{4343: "claude --resume s1"}, "s1", []string{idleClaudeScreen, "\n\n"}},
		"another conversation":   {map[int]string{4343: "claude --resume s1"}, "s9", []string{idleClaudeScreen}},
		"the card not written":   {map[int]string{4343: "node /opt/claude/cli.js"}, "s1", []string{idleClaudeScreen}},
		"a card that can't read": {map[int]string{4343: "claude --resume s1"}, "s1", []string{idleClaudeScreen}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAnswerRig(t, idleClaudeScreen)
			t.Setenv("FAKE_TMUX_PANEINFO", "ag\tsh\t100\tsh")
			t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
			belowTheShell(r, c.args, map[int]tmuxdesk.Job{4343: {PGID: 100, TPGID: 100, TTY: "ttys009"}})
			if name == "a card that can't read" {
				if err := os.WriteFile(filepath.Join(r.dir, "cards", "4343.json"), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ClaudeID: "s1", ResumeID: c.resume}
			n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ReplacedPID = "ag", "%7", 100, 4242
			r.h.nodes = map[string]*tree.Node{"s1": n}
			r.setScreens(t, "_7", c.screens...)
			cmd, _ := r.key("r")
			r.run(t, cmd)
			if !r.s.ReplyOpen() {
				t.Fatalf("the box did not open; notice %q", r.h.notice)
			}
			r.typeText("hello")
			cmd, _ = r.key("enter")
			r.run(t, cmd)
			if r.h.notice != "ag is starting again; nothing was typed. Your message is kept: press r on ag in a moment, then Enter" || len(r.typed()) != 0 || r.s.ReplyOpen() || r.s.agents.Answer.Kept == nil {
				t.Errorf("notice %q typed %q open %v kept %v", r.h.notice, r.typed(), r.s.ReplyOpen(), r.s.agents.Answer.Kept)
			}
		})
	}
}

func TestAReplyRightAfterAWrappedAgentStartedAgainWhenPsFailsSaysItIsStarting(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tsh\t100\tsh")
	t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
	belowTheShell(r, map[int]string{4343: "claude --resume s1"}, map[int]tmuxdesk.Job{4343: {PGID: 100, TPGID: 100, TTY: "ttys009"}})
	n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ClaudeID: "s1", ResumeID: "s1"}
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ReplacedPID = "ag", "%7", 100, 4242
	r.h.nodes = map[string]*tree.Node{"s1": n}
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("hello")
	r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) { return nil, errors.New("ps: exit 1") }
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if r.h.notice != "ag is starting again; nothing was typed. Your message is kept: press r on ag in a moment, then Enter" || len(r.typed()) != 0 || r.s.agents.Answer.Kept == nil {
		t.Errorf("notice %q typed %q kept %v", r.h.notice, r.typed(), r.s.agents.Answer.Kept)
	}
}
