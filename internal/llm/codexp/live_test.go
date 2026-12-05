//go:build live

package codexp

// Live checks against the real `codex` program on the owner's ChatGPT plan:
//
//	ARBOR_LIVE_DIR=<throwaway folder> go test -tags live -run Live -v -count=1 ./internal/llm/codexp
//
// They use the default (cheapest) model with low effort and tiny prompts. The
// test process's own environment goes through cleanEnv like any other call, so
// the nine key variables never reach codex. Every thread a test creates is
// deleted again with `codex delete --force <id>` when the test ends.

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
	p, err := New("codex", "", "low")
	if err != nil {
		t.Skipf("codex not installed: %v", err)
	}
	return p
}

// seen remembers the thread ids already scheduled for deletion: a resumed
// turn reports the same id again, and a thread can only be deleted once.
var seen = map[string]bool{}

// cleanupThread deletes a thread the test created, once, when the test ends.
// Cleanups run last-in first-out, so a fork is deleted before its parent.
func cleanupThread(t *testing.T, id string) {
	t.Helper()
	if id == "" || seen[id] {
		return
	}
	seen[id] = true
	t.Cleanup(func() {
		cmd := exec.Command("codex", "delete", "--force", id)
		cmd.Env = cleanEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Logf("could not delete thread %.8s: %v %s", id, err, out)
		}
	})
}

// liveTurn runs one request and returns the reply text, the final Done event
// and how long it took. Any thread it made is deleted at the end of the test.
func liveTurn(t *testing.T, p *Provider, req llm.Request) (string, llm.Event, time.Duration) {
	t.Helper()
	if req.System == "" {
		req.System = "You are terse. Answer in a few words."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	start := time.Now()
	var text strings.Builder
	var done llm.Event
	for ev := range p.Stream(ctx, req) {
		switch ev.Kind {
		case llm.EventText:
			text.WriteString(ev.Text)
		case llm.EventError:
			t.Fatalf("error: %v", ev.Err)
		case llm.EventDone:
			done = ev
		}
	}
	if done.Kind != llm.EventDone {
		t.Fatal("no Done event")
	}
	cleanupThread(t, done.Session)
	d := time.Since(start)
	t.Logf("reply %q (%v, thread %.8s, %d in / %d out tokens)", strings.TrimSpace(text.String()),
		d.Round(100*time.Millisecond), done.Session, done.Usage.InputTokens, done.Usage.OutputTokens)
	return text.String(), done, d
}

func TestLiveSessions(t *testing.T) {
	p := liveProvider(t)

	// 1. A new turn: the earlier history is flattened into the prompt.
	conv := llm.Conversation{}.AddUserText("Remember the code word PELICAN.").
		AddAssistantText("Noted.").
		AddUserText("Reply only OK.")
	_, first, _ := liveTurn(t, p, llm.Request{Conversation: conv})
	if first.Session == "" {
		t.Fatal("new turn returned no thread id")
	}

	// 2. Resume with a question that depends on the first turn.
	conv = conv.AddAssistantText("OK.").AddUserText("What was the code word? One word.")
	text, second, _ := liveTurn(t, p, llm.Request{Conversation: conv, Session: first.Session})
	if !strings.Contains(strings.ToUpper(text), "PELICAN") {
		t.Errorf("resume forgot the first turn: %q", text)
	}

	// 3. Fork from that thread; each line then learns something different.
	fork := llm.Conversation{}.AddUserText("The dog is named Rex. Reply only OK.")
	_, forked, _ := liveTurn(t, p, llm.Request{Conversation: fork, ForkFrom: second.Session})
	if forked.Session == "" || forked.Session == second.Session {
		t.Fatalf("fork should get a new thread id, got %q", forked.Session)
	}
	ask := llm.Conversation{}.AddUserText("What is the dog's name? If never told, say UNKNOWN. One word.")
	onFork, _, _ := liveTurn(t, p, llm.Request{Conversation: ask, Session: forked.Session})
	onOriginal, _, _ := liveTurn(t, p, llm.Request{Conversation: ask, Session: second.Session})
	if !strings.Contains(strings.ToUpper(onFork), "REX") {
		t.Errorf("fork line should know Rex: %q", onFork)
	}
	if strings.Contains(strings.ToUpper(onOriginal), "REX") {
		t.Errorf("original line must not know Rex: %q", onOriginal)
	}
	// The fork still remembers the shared history.
	back := llm.Conversation{}.AddUserText("What was the code word? One word.")
	onFork2, _, _ := liveTurn(t, p, llm.Request{Conversation: back, Session: forked.Session})
	if !strings.Contains(strings.ToUpper(onFork2), "PELICAN") {
		t.Errorf("fork lost the shared history: %q", onFork2)
	}

	// 4. A one-shot leaves no thread.
	_, shot, _ := liveTurn(t, p, llm.Request{Conversation: llm.Conversation{}.AddUserText("Reply with the single word hi."), OneShot: true})
	if shot.Session != "" {
		t.Errorf("one-shot should return no thread id, got %q", shot.Session)
	}
}

func TestLiveCancel(t *testing.T) {
	p := liveProvider(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := p.Stream(ctx, llm.Request{
		System:       "You are a writer.",
		Conversation: llm.Conversation{}.AddUserText("Write a 600 word story about a lighthouse."),
		OneShot:      true, // nothing is saved, so nothing to delete
	})
	// Codex gives no text until the end, so cancel after a short wait.
	time.Sleep(1500 * time.Millisecond)
	cancelledAt := time.Now()
	cancel()
	for range ch { // drain until the channel closes
	}
	t.Logf("channel closed %v after cancel", time.Since(cancelledAt).Round(10*time.Millisecond))
	if time.Since(cancelledAt) > 3*time.Second {
		t.Error("cancel was slow")
	}
	// No codex process of ours may remain: our children are gone once Stream
	// returned, which pgrep -P on our own pid confirms.
	out, _ := exec.Command("pgrep", "-P", strconv.Itoa(os.Getpid())).Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Errorf("child processes remain: %s", out)
	}
}
