package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Tokensave: the cold-cache warning on a reply, and the
// model line of the start picker.

func openReply(t *testing.T, r *answerRig) {
	t.Helper()
	cmd, used := r.key("r")
	if !used {
		t.Fatal("r not used")
	}
	r.run(t, cmd)
	if !r.s.ReplyOpen() {
		t.Fatalf("the box did not open; notice %q", r.h.notice)
	}
}

func TestReplyToAColdAgentWarnsOnceThenSends(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("hello"))
	r.s.agents.Tokens = map[string]tokens.Figure{
		"claude:s1": {Tokens: 123456, LastActive: time.Now().Add(-2 * time.Hour), CacheTTL: time.Hour},
	}
	openReply(t, r)
	r.typeText("hello")
	cmd, _ := r.key("enter")
	if cmd != nil || !r.s.ReplyOpen() {
		t.Fatalf("the first Enter on a cold agent must warn and keep the box open (cmd %v, open %v)", cmd != nil, r.s.ReplyOpen())
	}
	for _, want := range []string{"cache is cold", "re-reads about 123k tokens", "fold or start fresh instead?"} {
		if !strings.Contains(r.h.notice, want) {
			t.Errorf("warning %q lacks %q", r.h.notice, want)
		}
	}
	if len(r.typed()) != 0 {
		t.Fatalf("typed before the second Enter: %q", r.typed())
	}
	cmd, _ = r.key("enter") // pressing again sends
	if r.s.ReplyOpen() {
		t.Error("the box stayed open after the second Enter")
	}
	r.run(t, cmd)
	if got := r.typed(); len(got) != 2 || !strings.Contains(got[0], " -- hello") {
		t.Errorf("typed %q", got)
	}
}

func TestReplyToAWarmOrUnknownAgentDoesNotWarn(t *testing.T) {
	for name, figs := range map[string]map[string]tokens.Figure{
		"warm":      {"claude:s1": {Tokens: 5000, LastActive: time.Now().Add(-time.Minute), CacheTTL: time.Hour}},
		"unknown":   nil,
		"compacted": {"claude:s1": {Tokens: 5000, Compacted: true, LastActive: time.Now().Add(-2 * time.Hour), CacheTTL: time.Hour}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAnswerRig(t, idleClaudeScreen)
			r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("hi"))
			r.s.agents.Tokens = figs
			openReply(t, r)
			r.typeText("hi")
			cmd, _ := r.key("enter")
			if cmd == nil || r.s.ReplyOpen() || strings.Contains(r.h.notice, "cold") {
				t.Errorf("a %s agent was warned or not sent (cmd %v, notice %q)", name, cmd != nil, r.h.notice)
			}
		})
	}
}

func TestColdWarningIsForgottenWhenTheBoxCloses(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen)
	r.s.agents.Tokens = map[string]tokens.Figure{"claude:s1": {Tokens: 9000, LastActive: time.Now().Add(-2 * time.Hour), CacheTTL: time.Hour}}
	openReply(t, r)
	r.typeText("x")
	r.key("enter") // warns
	r.key("esc")
	openReply(t, r)
	r.typeText("y")
	if cmd, _ := r.key("enter"); cmd != nil {
		t.Error("a new box must warn again; the warning belongs to one box")
	}
}

// ---- the picker's model line ----

func TestAnAgentRolesOwnModelBeatsThePickersModel(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.h.resolved = tmuxdesk.StartOptions{Model: "opus", Program: tmuxdesk.ProgramClaude}
	c := AgentChoice{Kind: choiceRole, Role: workspace.Role{Name: "x"}, Model: "sonnet"}
	if opts, _ := r.s.AgentOptions(c, "x"); opts.Model != "opus" {
		t.Errorf("model = %q, the role's own opus must win", opts.Model)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex}
	if opts, _ := r.s.AgentOptions(c, "x"); opts.Model != "" {
		t.Errorf("a Codex agent got the Claude model %q", opts.Model)
	}
}
