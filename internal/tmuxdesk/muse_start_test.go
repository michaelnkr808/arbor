package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func museDesk(t *testing.T) (*Desk, string, string) {
	t.Helper()
	d, log := fakeDesk(t, false)
	bin := t.TempDir()
	stand := filepath.Join(bin, "muse")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return d, log, stand
}

func TestAMuseCodeAgentStartsBareWithItsKeysStripped(t *testing.T) {
	d, log, stand := museDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "muse", Name: "mu", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	if args[len(args)-1] != stand {
		t.Fatalf("args %q", args)
	}
	stripped := unsets(args)
	for _, name := range append(slices.Clone(keyVariables), "META_API_KEY", "LLAMA_API_KEY") {
		if !slices.Contains(stripped, name) {
			t.Errorf("%s is not stripped: %q", name, args)
		}
	}
	for _, a := range args {
		if a == "--disable-approval" || a == "--yolo" || a == "--model" || a == "--settings" || a == "--mcp-config" {
			t.Errorf("a flag Arbor must not give: %q", args)
		}
	}
}

func TestAMuseCodeAgentSkipsApprovalOnlyWhenAskedAndTakesItsPromptAsTheArgument(t *testing.T) {
	d, log, stand := museDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "muse", Name: "mu", Dir: t.TempDir(), SkipPermissions: true, Args: []string{"You are Mx."}}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	at := slices.Index(args, stand)
	if at < 0 || !slices.Equal(args[at:], []string{stand, "--disable-approval", "--", "You are Mx."}) {
		t.Errorf("args %q", args)
	}
}
