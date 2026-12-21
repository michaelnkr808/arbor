package programs

import (
	"slices"
	"testing"
)

func TestCodexResumesAndForksWithItsOwnWords(t *testing.T) {
	l := ByID(IDCodex).Launch()
	if got := Filled(l.Resume, "t-1", "/w/a"); !slices.Equal(got, []string{"resume", "t-1", "-C", "/w/a", "--no-daemon"}) {
		t.Errorf("resume words %q", got)
	}
	if got := Filled(l.Fork, "t-2", "/w/b"); !slices.Equal(got, []string{"fork", "t-2", "-C", "/w/b", "--no-daemon"}) {
		t.Errorf("fork words %q", got)
	}
	l.Resume[0], l.Fork[0] = "x", "y"
	if again := ByID(IDCodex).Launch(); again.Resume[0] != "resume" || again.Fork[0] != "fork" {
		t.Errorf("a copy changed the row: %q %q", again.Resume, again.Fork)
	}
}

func TestOnlyCodexHasResumeAndForkWords(t *testing.T) {
	for _, k := range All() {
		l := k.Launch()
		has := len(l.Resume) > 0 || len(l.Fork) > 0
		if has != (k.IsCodex() || k.IsAntigravity() || k.IsOpenCode() || k.IsGrok() || k.IsMuse()) {
			t.Errorf("%s: resume %q, fork %q", k.Name, l.Resume, l.Fork)
		}
	}
}

func TestFilledLeavesOtherWordsAlone(t *testing.T) {
	if got := Filled([]string{"a", WordID, "b", WordDir, WordID}, "i", "d"); !slices.Equal(got, []string{"a", "i", "b", "d", "i"}) {
		t.Errorf("%q", got)
	}
}
