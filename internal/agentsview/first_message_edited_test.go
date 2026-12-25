package agentsview

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *slowRig) boxed(t *testing.T, add string) {
	t.Helper()
	a := &r.s.agents
	a.OtherOpen = true
	r.polls(t, "cx", tree.RuntimeCodex)
	r.s.PointAgentsAt(programs.ByID(programs.IDCodex).RowKey("cx"))
	keys := &answerRig{s: r.s, h: r.h, log: r.log}
	if cmd, _ := keys.key("r"); cmd != nil {
		keys.run(t, cmd)
	}
	if !r.s.ReplyOpen() || a.Answer.Reply.Hold != holdEdit {
		t.Fatalf("r did not open the kept message; notice %q", r.h.notice)
	}
	keys.typeText(add)
	cmd, _ := keys.key("enter")
	if cmd == nil {
		t.Fatalf("Enter did nothing; notice %q", r.h.notice)
	}
	msg := cmd().(heldMsg)
	r.s.handleHeld(msg)
	a.Answer.Held.reading = false
	if msg.err != nil || msg.gone || msg.clash {
		t.Fatalf("not saved: %+v", msg)
	}
}

func (r *slowRig) stillTheirs(t *testing.T, way, words string) {
	t.Helper()
	held := r.heldNow(t)
	for _, e := range held {
		if e.Agent == "cx" && strings.HasSuffix(e.Text, words) {
			return
		}
	}
	t.Errorf("%s: the person's words are gone: %+v", way, held)
}

func TestAKeptFirstMessageThePersonChangedIsTheirs(t *testing.T) {
	const words = " Then fix the login page."
	for way := range (&slowRig{}).startsAgain() {
		for _, screen := range []string{codexIdleBox, codexUpdateQuestion} {
			for _, looks := range []int{0, 1} {
				r := newSlowRig(t)
				r.startsSlowly(t, "You are Px.")
				r.boxed(t, words)
				for range looks {
					r.boxed(t, "")
				}
				r.shows(t, screen)
				_ = r.startsAgain()[way](t)
				r.stillTheirs(t, way, words)
			}
		}
	}
	for _, k := range programs.All() {
		if k.FirstPrompt == programs.PromptTyped {
			continue
		}
		r := newSlowRig(t)
		r.startsSlowly(t, "You are Px.")
		r.boxed(t, words)
		_ = r.begin(t, k.Program, "")
		r.stillTheirs(t, k.Name, words)
	}
}

func TestAKeptFirstMessageOnlyLookedAtStaysArborsOwn(t *testing.T) {
	for way := range (&slowRig{}).startsAgain() {
		r := newSlowRig(t)
		r.startsSlowly(t, "You are Px.")
		r.boxed(t, "")
		r.shows(t, codexIdleBox)
		if err := r.startsAgain()[way](t); err != nil {
			t.Fatalf("%s: %v", way, err)
		}
		if held := r.heldNow(t); len(held) != 0 {
			t.Errorf("%s: still kept: %+v", way, held)
		}
	}
}

func TestAProjectMessageThePersonChangedIsTheirs(t *testing.T) {
	const words = " Then fix the login page."
	for way, stop := range map[string]func(t *testing.T, r *slowRig){
		"restart": func(t *testing.T, r *slowRig) {
			if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeCodex, againConversation, r.alpha.Path, "cx", false); err != nil {
				t.Fatal(err)
			}
		},
		"a new start": func(t *testing.T, r *slowRig) {
			r.shows(t, codexIdleBox)
			if err := r.begin(t, tmuxdesk.ProgramCodex, "You are Px."); err != nil {
				t.Fatal(err)
			}
		},
		"stopped while Arbor runs": func(t *testing.T, r *slowRig) {
			r.group++
			r.polls(t, "cx", tree.RuntimeCodex)
		},
		"a busy day": func(t *testing.T, r *slowRig) {
			later := time.Now().Add(25 * time.Hour)
			r.s.agents.Now = func() time.Time { return later }
			r.polls(t, "cx", tree.RuntimeCodex)
		},
	} {
		r := newSlowRig(t)
		codexThreadForRig(t, r.branchRig, againConversation)
		r.shows(t, codexUpdateQuestion)
		if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeCodex, againConversation, r.alpha.Path, "cx", false); err != nil {
			t.Fatal(err)
		}
		r.polls(t, "cx", tree.RuntimeCodex)
		if held := r.heldNow(t); len(held) != 1 || held[0].From != workspace.MailFromArbor {
			t.Fatalf("%s: held %+v, notice %q", way, held, r.h.notice)
		}
		r.boxed(t, words)
		stop(t, r)
		r.stillTheirs(t, way, words)
	}
}
