package review

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/codexcli"
)

func twoListCodex(t *testing.T, h *fakeHost, live string) (calls string) {
	t.Helper()
	data, _ := filepath.Abs("testdata")
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "codex")
	script := "#!/bin/sh\necho \"$*\" >> '" + calls + "'\n" +
		"case \"$*\" in\n" +
		"\"debug models\") " + live + " ;;\n" +
		"\"debug models --bundled\") cat '" + filepath.Join(data, "codex-bundled-0.166.0-trimmed.json") + "' ;;\n" +
		"*) exit 9 ;;\n" +
		"esac\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	h.deps.Codex = func() *codexcli.Client { c := codexcli.New(); c.Bin = bin; return c }
	return calls
}

func readCalls(t *testing.T, path string) []string {
	t.Helper()
	data, _ := os.ReadFile(path)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestTheReviewRowOffersTheListCodexOffersNow(t *testing.T) {
	h := newHost()
	data, _ := filepath.Abs("testdata")
	calls := twoListCodex(t, h, "cat '"+filepath.Join(data, "codex-live-0.166.0-trimmed.json")+"'")
	rv := pickerOn(h, "", codexRole("gpt-own"))
	msg := run(t, rv.readCodexModels(h)).(ModelsMsg)
	want := []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gpt-6.1-sol", "gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-5.6-luna"}
	if msg.Err != nil || msg.Builtin || !slices.Equal(msg.Names, want) {
		t.Fatalf("msg %+v", msg)
	}
	HandleModels(h, rv, msg)
	if got := rv.Models[0].Options; !slices.Equal(got, append(append([]string{"gpt-own"}, want...), "")) {
		t.Errorf("options %q", got)
	}
	if got := readCalls(t, calls); !slices.Equal(got, []string{"debug models"}) {
		t.Errorf("calls %q", got)
	}
	if len(h.logged) != 0 {
		t.Errorf("logged %q", h.logged)
	}
}

func TestTheReviewRowFallsBackToTheBuiltInListAndLogsIt(t *testing.T) {
	h := newHost()
	calls := twoListCodex(t, h, "echo offline >&2; exit 1")
	rv := pickerOn(h, "", codexRole("gpt-own"))
	msg := run(t, rv.readCodexModels(h)).(ModelsMsg)
	if msg.Err != nil || !msg.Builtin || !slices.Contains(msg.Names, "gpt-5.5") {
		t.Fatalf("msg %+v", msg)
	}
	HandleModels(h, rv, msg)
	if !slices.Contains(rv.Models[0].Options, "gpt-5.5") {
		t.Errorf("options %q", rv.Models[0].Options)
	}
	if got := readCalls(t, calls); !slices.Equal(got, []string{"debug models", "debug models --bundled"}) {
		t.Errorf("calls %q", got)
	}
	if len(h.logged) != 1 || !strings.Contains(h.logged[0], "built into the installed Codex") {
		t.Errorf("logged %q", h.logged)
	}
}
