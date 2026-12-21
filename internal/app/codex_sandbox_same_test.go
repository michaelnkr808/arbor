package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestAPlainCodexStartGetsTheSandboxACodexIdentityGetsForTheSamePermissionChoice(t *testing.T) {
	for _, skip := range []bool{false, true} {
		e := newDeskEnv(t)
		codex := filepath.Join(e.dir, "codex")
		if err := os.WriteFile(codex, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		e.desk.CodexBin = codex
		t.Setenv("PATH", e.dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
		e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\n---\nYou are Cx.\n")
		start := func(name string) []string {
			t.Helper()
			e.m.agents.Inner().Picker.Cursor = 0
			press(e.m, "enter")
			if e.m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
				t.Fatalf("skip %v: no name question for %s: notice %q", skip, name, e.m.notice)
			}
			e.m.agents.Inner().Prompt.Input.SetValue(name)
			feed(e.m, pressCmd(e.m, "ctrl+f"))
			calls := e.tmuxCallsNamed(t, "new-session")
			for _, call := range calls {
				if at := slices.Index(call, codex); at >= 0 && slices.Contains(call, name) {
					var flags []string
					for i, w := range call[at+1:] {
						switch w {
						case "--sandbox":
							flags = append(flags, w, call[at+2+i])
						case "--dangerously-bypass-approvals-and-sandbox":
							flags = append(flags, w)
						}
					}
					return flags
				}
			}
			t.Fatalf("skip %v: no codex start for %s in %q", skip, name, calls)
			return nil
		}
		pressC(e.m)
		openMore(e.m)
		for i := 0; i < 8; i++ {
			if label, _ := line(t, e.m, "Program"); label == "Program: Codex" {
				break
			}
			pickerLine(t, e.m, "Program")
			press(e.m, "enter")
		}
		if skip {
			press(e.m, "tab")
		}
		plain := start("plainx")
		pressC(e.m)
		if note := menuPick(t, e.m, "Identity", "Cx"); note != "" {
			t.Fatalf("skip %v: the Cx identity was refused: %s", skip, note)
		}
		if row := defaultRow(e.m); strings.HasSuffix(row, "skip perms") != skip {
			t.Fatalf("skip %v: the identity's row is %q", skip, row)
		}
		identity := start("identx")
		if !slices.Equal(plain, identity) {
			t.Errorf("skip %v: a plain start passes %q, a Codex identity %q", skip, plain, identity)
		}
		want := []string{"--sandbox", "workspace-write"}
		if skip {
			want = []string{"--dangerously-bypass-approvals-and-sandbox"}
		}
		if !slices.Equal(plain, want) {
			t.Errorf("skip %v: %q, want %q", skip, plain, want)
		}
	}
}
