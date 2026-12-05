//go:build live

package codexcli

// A live check against the real codex program, on the owner's ChatGPT
// subscription. It is skipped unless built with -tags live, and it needs
// ARBOR_LIVE_REPO: a throwaway git repository on a branch "feat" that has one
// commit more than "main". It runs one tiny exec, one resume and one review on
// the cheapest model, and deletes every session it created (by id, never
// "--last"). The key variables are removed from the child by the package.
//
//	ARBOR_LIVE_REPO=/path/to/repo go test ./internal/codexcli -tags live -run Live -v

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	liveModel  = "gpt-6-luna"
	liveEffort = "low"
)

func TestLiveExecResumeReview(t *testing.T) {
	repo := os.Getenv("ARBOR_LIVE_REPO")
	if repo == "" {
		t.Skip("ARBOR_LIVE_REPO is not set")
	}
	c := New()
	c.Timeout = 3 * time.Minute
	ctx := context.Background()
	if !c.Available() {
		t.Fatal("codex is not installed")
	}

	var created []string // every session id this test made
	t.Cleanup(func() {
		for _, id := range created {
			if err := c.Delete(ctx, id); err != nil {
				t.Errorf("could not delete session %s: %v", id, err)
			}
		}
	})

	in, text, err := c.LoginStatus(ctx)
	if err != nil || !in {
		t.Fatalf("login status: %v %q %v", in, text, err)
	}
	t.Logf("login status: %s", text)

	first, err := c.Exec(ctx, ExecOptions{
		Dir: repo, Model: liveModel, Effort: liveEffort,
		Prompt: "Remember the word PINEAPPLE. Reply with just the word ready.",
	})
	if first.ThreadID != "" {
		created = append(created, first.ThreadID)
	}
	if err != nil || first.ThreadID == "" || first.Text == "" {
		t.Fatalf("exec: %+v %v", first, err)
	}
	t.Logf("exec: thread %s, %d events, reply %q", first.ThreadID, first.Events, first.Text)

	second, err := c.Exec(ctx, ExecOptions{
		Dir: repo, Model: liveModel, Effort: liveEffort, Resume: first.ThreadID,
		Prompt: "What was the word? Reply with just the word.",
	})
	if err != nil {
		t.Fatalf("resume: %+v %v", second, err)
	}
	if second.ThreadID != first.ThreadID {
		t.Errorf("resume changed the thread: %s -> %s", first.ThreadID, second.ThreadID)
	}
	if !strings.Contains(strings.ToUpper(second.Text), "PINEAPPLE") {
		t.Errorf("resume did not remember the word: %q", second.Text)
	}
	t.Logf("resume: reply %q", second.Text)

	review, err := c.ReviewFull(ctx, ReviewOptions{Dir: repo, Base: "main", Model: liveModel, Effort: liveEffort})
	if review.ThreadID != "" {
		created = append(created, review.ThreadID)
	}
	if err != nil || strings.TrimSpace(review.Text) == "" {
		t.Fatalf("review: %+v %v", review, err)
	}
	t.Logf("review (%d events): %s", review.Events, review.Text)
}
