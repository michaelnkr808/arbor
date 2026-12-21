package review

import (
	"context"
	"testing"
)

func TestARecordedBaseIsUsedWhenGitKnowsItAndIgnoredWhenNot(t *testing.T) {
	repo := newReviewRepo(t)
	git(t, repo, "branch", "recorded", "main")
	got, err := ResolveTargetBase(context.Background(), repo, "recorded")
	if err != nil || got.Base != "recorded" || got.Branch != "feature" {
		t.Errorf("recorded base: %+v, %v", got, err)
	}
	got, err = ResolveTargetBase(context.Background(), repo, "no-such-branch")
	if err != nil || got.Base != "main" {
		t.Errorf("an unknown recorded base: %+v, %v", got, err)
	}
}
