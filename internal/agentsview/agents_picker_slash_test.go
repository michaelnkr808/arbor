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

func TestAListedNameWithASlashIsOfferedAndABadOneIsCounted(t *testing.T) {
	for id, body := range map[string]string{
		programs.IDGrok: "printf 'Available models:\\n  * meta/muse-large (default)\\n  - plain\\n  - bad+name\\n'",
		programs.IDMuse: "printf 'meta/muse-large\\nplain\\nbad+name\\n'",
	} {
		k := programs.ByID(id)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, k.Program), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+":/usr/bin:/bin")
		res, err := modellist.Fresh(context.Background(), k)
		var got []string
		for _, line := range ListsFor(k, res, err).Models {
			got = append(got, line.Name)
		}
		want := []string{"default", "meta/muse-large", "plain", "1 name left out", otherModelLabel}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", k.Name, got, want)
		}
		if !usableModel(k, "meta/muse-large") || usableModel(k, "bad+name") || usableModel(k, "a//b") || usableModel(k, "-x/y") {
			t.Errorf("%s: the wrong names can be used", k.Name)
		}
	}
	for _, id := range []string{programs.IDClaudeCode, programs.IDCodex} {
		if usableModel(programs.ByID(id), "meta/muse-large") {
			t.Errorf("%s takes a slash", id)
		}
	}
}

func TestASlashNameTypedUnderOtherReachesTheGrokBuildStart(t *testing.T) {
	r := grokPickerRig(t, true)
	s := r.s
	toProgram(t, s, "Grok Build")
	p := s.agents.Picker
	p.Cursor = lineIndex(t, s, "Model: ")
	press(s, "enter")
	p.Menu.cursor = len(p.Menu.items) - 1
	press(s, "enter")
	p.Menu.input.SetValue("meta/muse-large")
	press(s, "enter")
	if p.Menu != nil || p.Model != "meta/muse-large" {
		t.Fatalf("refused: model %q", p.Model)
	}
	p.Cursor = 0
	if o := r.startNamed(t, "gk"); o.Model != "meta/muse-large" {
		t.Errorf("start model %q", o.Model)
	}
}
