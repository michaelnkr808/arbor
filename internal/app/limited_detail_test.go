package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheOneScreenDetailOfAnAntigravityRowHasTheFolderTrustSentence(t *testing.T) {
	k := programs.ByRuntime("agy")
	note := limitedNote(k, "")
	if !strings.HasPrefix(note, "An Antigravity agent. ") || !strings.HasSuffix(note, strings.TrimSpace(k.StartNote)) || strings.Contains(note, "..") {
		t.Errorf("note %q", note)
	}
	if note := limitedNote(programs.ByRuntime("grok"), ""); !strings.HasPrefix(note, "A Grok Build agent. ") || !strings.HasSuffix(note, ".") || strings.HasSuffix(note, "..") {
		t.Errorf("grok note %q", note)
	}
}

func TestTheOneScreenDetailNamesTheIdentityOfALimitedRow(t *testing.T) {
	for _, runtime := range []string{"grok", "agy"} {
		if note := limitedNote(programs.ByRuntime(runtime), "Gx"); !strings.Contains(note, " agent, started as the identity Gx. ") {
			t.Errorf("%s note %q", runtime, note)
		}
	}
}
