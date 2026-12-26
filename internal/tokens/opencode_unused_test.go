package tokens

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAnOpenCodeSessionIsUnusedOnlyWhenItsDatabaseSaysSo(t *testing.T) {
	broken := filepath.Join(t.TempDir(), "opencode.db")
	data, err := os.ReadFile("testdata/opencode.db")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, data[:len(data)/3], 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path, session string
		want          bool
	}{
		{"testdata/opencode.db", "ses_nobody_wrote_in", true},
		{"testdata/opencode.db", "ses_mine", false},
		{broken, "ses_nobody_wrote_in", false},
		{"testdata/no-such.db", "ses_nobody_wrote_in", false},
	} {
		if got := OpenCodeUnused(c.path, c.session); got != c.want {
			t.Errorf("%s, %s: unused %v", filepath.Base(c.path), c.session, got)
		}
	}
}
