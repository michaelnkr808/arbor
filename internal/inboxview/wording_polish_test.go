package inboxview

import (
	"strings"
	"testing"
	"time"
)

func TestAPullRequestShowsAStampCommentInWordsNotAsACommitId(t *testing.T) {
	sha := strings.Repeat("371f2e09", 5)
	for comment, want := range map[string]string{
		"Review #12 at " + sha + ": clean":    "reviewed #12: clean",
		"Review #12 at " + sha + ": findings": "reviewed #12: findings",
		"Test #3 at " + sha + ": clean":       "tested #3: clean",
		"Checks #3 at " + sha + ": failed":    "checks #3: failed",
		"## Arbor review: 2 findings":         "## Arbor review: 2 findings",
	} {
		items := PRResult{At: time.Unix(1_700_000_000, 0), PRs: []PR{{Repo: "o/web", Number: 1, Comment: comment}}}.Items()
		if len(items) != 1 || items[0].Line != want {
			t.Errorf("comment %q: line %+v, want %q", comment, items, want)
		}
	}
}
