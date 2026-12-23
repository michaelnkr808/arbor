package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheModelPopupOfGrokBuildAndMuseCode(t *testing.T) {
	for _, c := range []struct {
		id, body string
		want     []string
	}{
		{programs.IDGrok, "printf 'Available models:\\n  * grok-4.7 (default)\\n'", []string{"default", "grok-4.7", otherModelLabel}},
		{programs.IDMuse, "echo muse-spark-1.3", []string{"default", "muse-spark-1.3", otherModelLabel}},
		{programs.IDGrok, "echo 'You are not authenticated.'", []string{"default", `sign in with "grok login" to see models`, otherModelLabel}},
		{programs.IDMuse, "echo 'missing meta credentials: run it' >&2; exit 1", []string{"default", `sign in with "muse login" to see models`, otherModelLabel}},
	} {
		k := programs.ByID(c.id)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, k.Program), []byte("#!/bin/sh\n"+c.body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+":/usr/bin:/bin")
		res, err := modellist.Fresh(context.Background(), k)
		var got []string
		for _, line := range ListsFor(k, res, err).Models {
			got = append(got, line.Name)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", k.Name, got, c.want)
		}
	}
}
