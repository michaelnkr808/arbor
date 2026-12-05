package review

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// These tests run the review nobody watches on a real temp repository, with a
// fake provider and a fake gh script. Nothing reaches Claude, Codex or GitHub.

// fakeGH writes a gh that answers "pr view" with an open pull request and
// records "pr comment" (its arguments and the body file's text) in dir.
func fakeGH(t *testing.T) (bin, dir string) {
	t.Helper()
	dir = t.TempDir()
	bin = filepath.Join(t.TempDir(), "gh")
	script := `#!/bin/sh
if [ "$1" = "pr" ] && [ "$2" = "view" ]; then
  case "$*" in
    *comments*) if [ -f "$FAKE_GH_DIR/comments" ]; then cat "$FAKE_GH_DIR/comments"; else echo '{"comments":[]}'; fi; exit 0 ;;
  esac
  echo '{"number":42,"state":"OPEN","url":"https://github.com/o/r/pull/42","headRefOid":"deadbeef"}'
  exit 0
fi
if [ "$1" = "pr" ] && [ "$2" = "comment" ]; then
  echo "$@" >> "$FAKE_GH_DIR/calls"
  # the body file is the argument after --body-file
  while [ $# -gt 0 ]; do
    if [ "$1" = "--body-file" ]; then cat "$2" >> "$FAKE_GH_DIR/body"; fi
    shift
  done
  exit 0
fi
exit 1
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_GH_DIR", dir)
	return bin, dir
}

func TestAutoCommentHasTheHeaderThenAFencedBlock(t *testing.T) {
	got := AutoComment("Arbor review (Codex)", "- f.go:3 uses @someone and Fixes #12\n```\ncode\n```")
	if !strings.HasPrefix(got, "Arbor review (Codex)\n\n````text\n") || !strings.Contains(got, "Fixes #12") {
		t.Errorf("comment %q", got)
	}
}

func TestPostCommentGoesThroughAFileAndMarkerIsFoundInThePullRequestsComments(t *testing.T) {
	h := newHost()
	bin, dir := fakeGH(t)
	h.deps.GH = bin
	body := AutoComment("Arbor review (Codex) "+Marker("abc123"), "- bug at f.txt:2")
	if err := PostComment(context.Background(), h, t.TempDir(), 42, body); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	posted, _ := os.ReadFile(filepath.Join(dir, "body"))
	if strings.Count(string(calls), "pr comment 42 --body-file") != 1 || !strings.HasPrefix(string(posted), "Arbor review (Codex) <!-- arbor-review:abc123 -->\n\n") {
		t.Errorf("calls %q body %q", calls, posted)
	}
	// What the pull request says about itself: no marker yet, then the posted comment.
	if done, err := MarkedAlready(context.Background(), bin, t.TempDir(), 42, Marker("abc123")); err != nil || done {
		t.Errorf("marked before posting: %v %v", done, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "comments"), []byte(`{"comments":[{"body":"hi"},{"body":`+strconvQuote(string(posted))+`}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if done, err := MarkedAlready(context.Background(), bin, t.TempDir(), 42, Marker("abc123")); err != nil || !done {
		t.Errorf("not found: %v %v", done, err)
	}
	if done, _ := MarkedAlready(context.Background(), bin, t.TempDir(), 42, Marker("other")); done {
		t.Error("another head's marker matched")
	}
	n, repo, head, err := FindOpenPR(bin, t.TempDir())
	if err != nil || n != 42 || repo != "o/r" || head != "deadbeef" {
		t.Errorf("%d %q %q %v", n, repo, head, err)
	}
}

func strconvQuote(s string) string { return strconv.Quote(s) }

func TestHeadAndWorktreesReadARealRepository(t *testing.T) {
	repo := newReviewRepo(t)
	sha, err := Head(context.Background(), repo)
	if err != nil || len(sha) != 40 {
		t.Fatalf("head %q %v", sha, err)
	}
	out, err := GitOutput(context.Background(), repo, "worktree", "list", "--porcelain")
	if err != nil {
		t.Fatal(err)
	}
	trees := ParseWorktrees(out)
	if len(trees) != 1 || trees[0].Branch != "feature" || trees[0].Head != sha || trees[0].Dir != repo {
		t.Errorf("worktrees %+v", trees)
	}
	if _, err := Head(context.Background(), t.TempDir()); err == nil {
		t.Error("head of a folder that is no repository")
	}
}

// Fenced always outruns the text's own backticks.
func TestFencedOutrunsBackticks(t *testing.T) {
	got := Fenced("a ```` b")
	if !strings.HasPrefix(got, "`````text\n") || !strings.HasSuffix(got, "\n`````\n") {
		t.Errorf("fenced = %q", got)
	}
}
