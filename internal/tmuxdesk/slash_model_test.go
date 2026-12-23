package tmuxdesk

import (
	"context"
	"slices"
	"testing"
)

func TestAModelNameWithASlashIsOneArgumentOfTheStart(t *testing.T) {
	d, log, _ := grokDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir(), SessionID: "6f1e2d3c-1111-4abc-8def-0123456789ab", Model: "meta/muse-large"}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	if at := slices.Index(args, "meta/muse-large"); at < 1 || args[at-1] != "--model" {
		t.Errorf("args %q", args)
	}
}
