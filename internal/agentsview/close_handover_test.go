package agentsview

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const leftOffNote = "Your previous one ended with this note: \"Open loops: the third figure\". Wait for the next message."

type closeRig struct {
	*branchRig
	k     programs.Kind
	calls *[]tmuxdesk.StartOptions
	typed []string
}

func newCloseRig(t *testing.T, k programs.Kind, role string) *closeRig {
	t.Helper()
	standIns(t, "codex", "grok", "agy", "muse", "opencode")
	r, calls := resumeRig(t)
	c := &closeRig{branchRig: r, k: k, calls: calls}
	r.s.desk.CodexBin = "/usr/bin/true"
	r.s.SetCodexPromptTyper(func(_ context.Context, _, text string) error {
		c.typed = append(c.typed, text)
		return nil
	})
	litIdentity(t, r.h.ws, k, "agent", "")
	withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{k.ID: {Program: k.Program, PromptFile: promptFileWith(t, "Hi.\n")}})
	n, err := r.h.tree.AddAgentNode(tree.RootID, "lit", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime, n.AgentRole, n.Process.TmuxSession = "lit", true, k.Runtime, role, "lit"
	r.s.syncRoles()
	return c
}

func (c *closeRig) start(t *testing.T, ctx context.Context) error {
	t.Helper()
	dir := c.alpha.Path
	var err error
	switch {
	case c.k.IsClaudeCode():
		_, err = c.s.StartFreshAs(ctx, dir, "lit", false, "")
	case c.k.IsCodex():
		_, err = c.s.StartCodexFresh(ctx, dir, "lit", false, "", "")
	case c.k.IsOpenCode():
		id, idErr := tmuxdesk.NewOpenCodeSessionID()
		if idErr != nil {
			t.Fatal(idErr)
		}
		_, err = c.s.StartOpenCodeFresh(ctx, dir, "lit", id)
	case c.k.IsGrok():
		_, err = c.s.StartGrokFresh(ctx, dir, "lit", "5b6c7d8e-4444-4abc-9def-0123456789ab")
	default:
		_, err = c.s.StartScreenFresh(ctx, c.k, dir, "lit", false, "")
	}
	return err
}

func (c *closeRig) given(t *testing.T) string {
	t.Helper()
	if len(*c.calls) == 0 {
		t.Fatal("nothing was started")
	}
	o := (*c.calls)[len(*c.calls)-1]
	said := strings.Join(append(append([]string{}, o.Args...), c.typed...), "\n")
	if o.PromptFile != "" {
		data, err := os.ReadFile(o.PromptFile)
		if err != nil {
			t.Fatal(err)
		}
		said += string(data)
	}
	return said
}

func TestANewConversationIsToldWhereItsLastOneLeftOff(t *testing.T) {
	eachIdentityProgram(t, func(t *testing.T, k programs.Kind) {
		for _, role := range []string{"Lit", ""} {
			t.Run("identity "+role, func(t *testing.T) {
				c := newCloseRig(t, k, role)
				if err := c.start(t, WithHandover(t.Context(), leftOffNote)); err != nil {
					t.Fatal(err)
				}
				said := c.given(t)
				if strings.Count(said, leftOffNote) != 1 || strings.Contains(said, thenWait) || (role != "") != strings.Contains(said, "Hi.") {
					t.Errorf("it was given %q", said)
				}
				if !k.IsCodex() && len(c.typed) != 0 {
					t.Errorf("typed %q", c.typed)
				}
				c.typed = nil
				if err := c.start(t, t.Context()); err != nil {
					t.Fatal(err)
				}
				if said := c.given(t); strings.Contains(said, "third figure") {
					t.Errorf("a later start with nothing to hand over says %q", said)
				}
			})
		}
	})
}

func TestALongIdentityIsNotCutForWhereItLeftOff(t *testing.T) {
	c := newCloseRig(t, programs.ByID(programs.IDAntigravity), "Lit")
	long := strings.TrimSpace(strings.Repeat("be kind ", (tmuxdesk.MaxSendBytes-40)/8))
	withOnHost(c.s, c.h, map[string]tmuxdesk.StartOptions{c.k.ID: {Program: c.k.Program, PromptFile: promptFileWith(t, long)}})
	out, err := c.s.StartScreenFresh(WithHandover(t.Context(), leftOffNote), c.k, c.alpha.Path, "lit", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(c.given(t), long) || out.PromptCut {
		t.Errorf("its identity was cut: %+v", out)
	}
	if got := FirstMessageCut(out.PromptCut, out.LinesCut); got != "the end of its note of where it left off did not fit" {
		t.Errorf("said %q", got)
	}
}

func TestACloseThatSaidTheIdentityIsLostStartsTheAgentWithoutIt(t *testing.T) {
	eachIdentityProgram(t, func(t *testing.T, k programs.Kind) {
		c := newCloseRig(t, k, "Gone")
		withOnHost(c.s, c.h, map[string]tmuxdesk.StartOptions{})
		c.h.resolveBad = "the identity Gone was not found"
		if err := c.start(t, WithHandover(WithIdentityLost(t.Context()), leftOffNote)); err != nil {
			t.Fatal(err)
		}
		if said := c.given(t); !strings.Contains(said, leftOffNote) {
			t.Errorf("it was given %q", said)
		}
	})
}
