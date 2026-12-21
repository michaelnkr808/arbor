package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/codexcli"
)

func TestTheReviewRowsReadSeesTheSameCodexHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CODEX_API_KEY", "not-a-real-key")
	h := newHost()
	dir := t.TempDir()
	seen := filepath.Join(dir, "seen")
	bin := filepath.Join(dir, "codex")
	script := "#!/bin/sh\necho \"home=$CODEX_HOME key=${CODEX_API_KEY-unset}\" > '" + seen + "'\n" +
		"echo '{\"models\":[{\"slug\":\"gpt-a\",\"visibility\":\"list\"}]}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	h.deps.Codex = func() *codexcli.Client { c := codexcli.New(); c.Bin = bin; return c }
	rv := pickerOn(h, "", codexRole("gpt-own"))
	if msg := run(t, rv.readCodexModels(h)).(ModelsMsg); msg.Err != nil {
		t.Fatal(msg.Err)
	}
	data, _ := os.ReadFile(seen)
	if got := strings.TrimSpace(string(data)); got != "home="+home+" key=unset" {
		t.Errorf("the review's read saw %q", got)
	}
}
