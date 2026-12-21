package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func keyNamesSeen(t *testing.T, run programRun) string {
	t.Helper()
	stand := filepath.Join(t.TempDir(), "prog")
	script := "#!/bin/sh\nfor n in OPENAI_API_KEY XAI_API_KEY ZZ_OWN_API_KEY; do eval \"[ -n \\\"\\${$n+x}\\\" ]\" && printf '%s ' \"$n\"; done\n"
	if err := os.WriteFile(stand, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := run(context.Background(), t.TempDir(), stand)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func TestTheRunnerOfABranchsCopyAsksTheRowWhetherItKeepsTheKeys(t *testing.T) {
	for _, k := range []string{"OPENAI_API_KEY", "XAI_API_KEY", "ZZ_OWN_API_KEY"} {
		t.Setenv(k, "not-a-key")
	}
	d := New()
	for program, want := range map[string]string{
		ProgramOpenCode: "OPENAI_API_KEY XAI_API_KEY ZZ_OWN_API_KEY",
		ProgramCodex:    "XAI_API_KEY ZZ_OWN_API_KEY",
		"grok":          "ZZ_OWN_API_KEY",
	} {
		if got := keyNamesSeen(t, d.programRunner(StartOptions{Program: program})); got != want {
			t.Errorf("%s: the program saw %q, want %q", program, got, want)
		}
	}
}

func TestAnOpenCodeBranchsCopyOfTheSessionKeepsTheKeys(t *testing.T) {
	d, _, stand, s := openCodeForkDesk(t, "")
	seen := filepath.Join(t.TempDir(), "keys")
	data, err := os.ReadFile(stand)
	if err != nil {
		t.Fatal(err)
	}
	head, rest, _ := strings.Cut(string(data), "\n")
	watch := head + "\n[ -n \"${OPENAI_API_KEY+x}\" ] && echo kept >> '" + seen + "' || echo lost >> '" + seen + "'\n" + rest
	if err := os.WriteFile(stand, []byte(watch), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "not-a-key")
	if _, err := d.StartRecorded(context.Background(), branchOptions(s.dir)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	if runs := strings.Fields(string(got)); len(runs) < 4 || strings.Join(runs, " ") != strings.TrimSpace(strings.Repeat("kept ", len(runs))) {
		t.Errorf("the copy's OpenCode runs saw the key: %v", runs)
	}
}
