package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// allKeyNames is written out in full on purpose, not taken from the package's
// own keyVariables, so that shrinking that list by mistake fails the tests.
var allKeyNames = []string{
	"ANTHROPIC_API_KEY",
	"OPENAI_API_KEY",
	"GEMINI_API_KEY",
	"GOOGLE_API_KEY",
	"CODEX_API_KEY",
	"ANTHROPIC_AUTH_TOKEN",
	"CLAUDE_CODE_USE_BEDROCK",
	"CLAUDE_CODE_USE_VERTEX",
	"CLAUDE_CODE_USE_FOUNDRY",
}

// fake is a Client wired to testdata/fake-claude.sh plus the folder the fake
// reads its answers from and writes its call log to. It embeds *Client (a Go
// "embedded field") so the tests can call f.Start, f.List and so on directly,
// and still reach the Client's fields such as f.Timeout.
type fake struct {
	*Client
	dir string
}

// newFake points a Client at the shared fake script (see main_test.go), with
// a temp folder of its own for answers and calls, and plants sentinel values in every key variable (and in the subscription
// token, which must be kept) so that tests can prove what the wrapper removes.
func newFake(t *testing.T) *fake {
	t.Helper()
	dir := t.TempDir() // this test's own answer files and call log
	bin := sharedFakeClaude
	t.Setenv("FAKE_CLAUDE_DIR", dir)
	for _, name := range allKeyNames {
		t.Setenv(name, "sentinel-"+name)
	}
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "sentinel-oauth")
	c := New()
	c.Bin = bin
	c.Timeout = 5 * time.Second
	f := &fake{Client: c, dir: dir}
	f.set("agents.json", "[]")
	return f
}

// set writes one of the fake's answer files.
func (f *fake) set(name, content string) {
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o644); err != nil {
		panic(err)
	}
}

// calls returns every recorded call as its list of arguments.
func (f *fake) calls(t *testing.T) [][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "args.log"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, block := range strings.Split(string(data), "--END--\n") {
		if block == "" {
			continue
		}
		calls = append(calls, strings.Split(strings.TrimSuffix(block, "\n"), "\n"))
	}
	return calls
}
