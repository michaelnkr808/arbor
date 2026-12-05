//go:build live

package headless

// Live checks against the real `claude` program on the owner's subscription:
//
//	go test -tags live -run Live -v -count=1 ./internal/llm/headless
//
// They use the haiku model and tiny prompts. The test process's own
// environment is passed through cleanEnv like any other call, so the eight
// key variables never reach claude. Set ARBOR_LIVE_DIR to a throwaway folder
// to run in (the test changes into it); sessions are saved under
// ~/.claude/projects, as for any Claude Code run.

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
)

func liveProvider(t *testing.T) *Provider {
	t.Helper()
	if dir := os.Getenv("ARBOR_LIVE_DIR"); dir != "" {
		t.Chdir(dir)
	}
	p, err := New("claude", "haiku", "")
	if err != nil {
		t.Skipf("claude not installed: %v", err)
	}
	return p
}

// liveTurn runs one request and returns the reply text, the final Done event
// and how long it took.
func liveTurn(t *testing.T, p *Provider, req llm.Request) (string, llm.Event, time.Duration) {
	t.Helper()
	if req.System == "" {
		req.System = "You are terse. Answer in a few words."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	start := time.Now()
	var text strings.Builder
	var done llm.Event
	for ev := range p.Stream(ctx, req) {
		switch ev.Kind {
		case llm.EventText:
			text.WriteString(ev.Text)
		case llm.EventUsage:
			t.Logf("usage window: %s %.0f%% used", ev.Window.Label, ev.Window.Used*100)
		case llm.EventError:
			t.Fatalf("error: %v", ev.Err)
		case llm.EventDone:
			done = ev
		}
	}
	if done.Kind != llm.EventDone {
		t.Fatal("no Done event")
	}
	d := time.Since(start)
	t.Logf("reply %q (%v, session %.8s)", strings.TrimSpace(text.String()), d.Round(100*time.Millisecond), done.Session)
	return text.String(), done, d
}

func TestLiveSessions(t *testing.T) {
	p := liveProvider(t)

	// 1. A new turn: the earlier API-style history is flattened into the prompt.
	conv := llm.Conversation{}.AddUserText("Remember the code word PELICAN.").
		AddAssistantText("Noted.").
		AddUserText("Reply only OK.")
	_, first, _ := liveTurn(t, p, llm.Request{Conversation: conv})
	if first.Session == "" {
		t.Fatal("new turn returned no session id")
	}

	// 2. Fork from that session: the copy remembers the first turn and gets
	// its own session id.
	fork := llm.Conversation{}.AddUserText("What was the code word? One word.")
	text, forked, _ := liveTurn(t, p, llm.Request{Conversation: fork, ForkFrom: first.Session})
	if forked.Session == "" || forked.Session == first.Session {
		t.Fatalf("fork should get a new session id, got %q", forked.Session)
	}
	if !strings.Contains(strings.ToUpper(text), "PELICAN") {
		t.Errorf("fork lost the shared history: %q", text)
	}

	// 3. A one-shot leaves no session.
	_, shot, _ := liveTurn(t, p, llm.Request{Conversation: llm.Conversation{}.AddUserText("--Reply with the single word hi."), OneShot: true})
	if shot.Session != "" {
		t.Errorf("one-shot should return no session, got %q", shot.Session)
	}
}

func TestLiveCancel(t *testing.T) {
	p := liveProvider(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := p.Stream(ctx, llm.Request{
		System:       "You are a writer.",
		Conversation: llm.Conversation{}.AddUserText("Write a 600 word story about a lighthouse."),
		OneShot:      true,
	})
	var got int
	var cancelledAt time.Time
	for ev := range ch {
		if ev.Kind == llm.EventText {
			got++
			if got == 3 && cancelledAt.IsZero() {
				cancelledAt = time.Now()
				cancel()
			}
		}
	}
	if cancelledAt.IsZero() {
		t.Fatal("never got to the cancel point")
	}
	t.Logf("channel closed %v after cancel", time.Since(cancelledAt).Round(10*time.Millisecond))
	if time.Since(cancelledAt) > 3*time.Second {
		t.Error("cancel was slow")
	}
	// No claude process of ours may remain: our children are gone once Stream
	// returned, which pgrep -P on our own pid confirms.
	out, _ := exec.Command("pgrep", "-P", strconv.Itoa(os.Getpid())).Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Errorf("child processes remain: %s", out)
	}
}
