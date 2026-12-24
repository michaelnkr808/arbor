package agentsview

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func firstMessageTakes(k programs.Kind) (most int, takes string) {
	if k.FirstPrompt == programs.PromptTyped {
		return 8000, k.Name + " takes 8,000 in a first message"
	}
	for _, c := range longReplyCases {
		if c.id == k.ID {
			return c.most, c.takes
		}
	}
	return 0, ""
}

func TestAnOwedFirstMessageTooLongForItsProgramIsKeptWhole(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		most, takes := firstMessageTakes(r.k)
		if most == 0 {
			t.Fatalf("no limit known for %s", r.k.Name)
		}
		text := strings.Repeat("f", most) + "z"
		r.cutWith(t, NewFirstMessage(text))
		r.heal(t)
		b := r.box(t, r.s)
		if b.HoldOwed == nil || b.Input.Value() != text {
			t.Fatalf("the box holds %d of %d characters", len(b.Input.Value()), len(text))
		}
		if said := oneLine(r.s.ReplyBoxLines(80)); !strings.Contains(said, groupDigits(most+1)+" ") || !strings.Contains(said, takes) || !strings.Contains(said, "Enter sends nothing") {
			t.Errorf("the box says %q", said[max(0, len(said)-200):])
		}
		cmd, used := r.s.holdKey(tea.KeyMsg{Type: tea.KeyEnter})
		if !used || cmd != nil || !r.s.ReplyOpen() || b.Input.Value() != text || !strings.Contains(r.h.notice, "Not held") || !strings.Contains(r.h.notice, takes) {
			t.Errorf("Enter: open %v, %d characters, notice %q", r.s.ReplyOpen(), len(b.Input.Value()), r.h.notice)
		}
		if owed, held := r.kept(t); owed != 1 || len(held) != 0 {
			t.Fatalf("%d owed, held %+v", owed, held)
		}
		r.s.holdKey(tea.KeyMsg{Type: tea.KeyEsc})
		if b = r.box(t, r.s); b.Input.Value() != text {
			t.Fatalf("opened again, the box holds %d of %d characters", len(b.Input.Value()), len(text))
		}
		b.Input.SetValue(text[:most])
		if said := oneLine(r.s.ReplyBoxLines(80)); strings.Contains(said, "sends nothing") {
			t.Errorf("a first message of just the limit is refused: %q", said[max(0, len(said)-200):])
		}
		r.press(t, r.s, tea.KeyEnter)
		if owed, held := r.kept(t); owed != 0 || len(held) != 1 || onlyHeld(t, held).Text != text[:most] {
			t.Errorf("shortened: %d owed, %d held, notice %q", owed, len(held), r.h.notice)
		}
	})
}

func TestAHeldFirstMessageTooLongForItsProgramIsNotTyped(t *testing.T) {
	r, now := heldRig(t)
	codexRun(t, r, 555)
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.CodexPanes = []CodexPane{{Name: "ag", State: CodexWorking, PaneID: "%7", Path: "/w"}}
	r.selectFirst(t)
	r.setScreens(t, "_7", "  gpt\n\n• Working (3s • esc to interrupt)\n› Ask Codex to do anything\n")
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("short")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	long := strings.Repeat("é", 4001)
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		for key, e := range all {
			e.Text, e.First = long, true
			all[key] = e
		}
	}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	a.CodexPanes[0].State = CodexIdle
	r.setScreens(t, "_7", "  gpt\n\n› \x1b[2mAsk Codex to do anything\x1b[0m\n\n  ? for shortcuts\n")
	r.tick(t)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.Text != long || !strings.Contains(e.Stopped, "8,002 bytes, Codex takes 8,000 in a first message") || len(r.typed()) != 0 {
		t.Errorf("stopped %q, %d bytes, typed %d, notice %q", e.Stopped, len(e.Text), len(r.typed()), r.h.notice)
	}
}
