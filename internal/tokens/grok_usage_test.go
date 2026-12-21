package tokens

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadGrokGivesItsLastTurnAndWhatTheSessionUsed(t *testing.T) {
	fig, ok := ReadGrok("testdata/grok-usage.json")
	if !ok || fig.Tokens != 14355 || fig.Window != 0 || fig.LastActive.IsZero() {
		t.Fatalf("figure %+v %v", fig, ok)
	}
	if s := fig.Spent; s.In != 28485 || s.Out != 89 || s.Reasoning != 75 || s.CacheRead != 16640 || s.CacheWrite != 0 {
		t.Errorf("spent %+v", s)
	}
	if got := fig.Spent.Text(); !strings.Contains(got, " in · 89 out · 75 reasoning · ") || !strings.HasSuffix(got, " read from cache") {
		t.Errorf("text %q", got)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{"none.json": "", "empty.json": `{"session":{"inputTokens":0},"turns":[]}`, "bad.json": "{"} {
		p := filepath.Join(dir, name)
		if body != "" {
			if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, ok := ReadGrok(p); ok {
			t.Errorf("%s gave a figure", name)
		}
	}
	if got := GrokUsageFile("/h", "5b6c7d8e-4444-4abc-9def-0123456789ab"); got != "/h/.grok/agent-host/sessions/5b6c7d8e-4444-4abc-9def-0123456789ab/usage.json" {
		t.Errorf("path %q", got)
	}
}
