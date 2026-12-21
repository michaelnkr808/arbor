package mcpview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestSignInStateIsSavedPrivatelyAndPerServerAndProgram(t *testing.T) {
	home := t.TempDir()
	if s := LoadSignIn(home); s.NoticeOff("gh") || s.WasTold("codex", "gh") {
		t.Fatalf("a fresh home has state: %+v", s)
	}
	if err := MarkSignInTold(home, "codex", "gh", "linear"); err != nil {
		t.Fatal(err)
	}
	if err := SetSignInOff(home, "linear", true); err != nil {
		t.Fatal(err)
	}
	s := LoadSignIn(home)
	if !s.WasTold("codex", "gh") || s.WasTold("opencode", "gh") || !s.NoticeOff("linear") || s.NoticeOff("gh") {
		t.Fatalf("state %+v", s)
	}
	if err := SetSignInOff(home, "linear", false); err != nil || LoadSignIn(home).NoticeOff("linear") {
		t.Fatalf("turned on again: %v", err)
	}
	fi, err := os.Stat(filepath.Join(home, "mcp-signin.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", fi, err)
	}
	if err := os.WriteFile(filepath.Join(home, "mcp-signin.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s := LoadSignIn(home); s.WasTold("codex", "gh") {
		t.Fatal("a damaged file was believed")
	}
}

func TestAlsoProgramsNameEveryProgramThatHasTheServerToo(t *testing.T) {
	imports := []ImportServer{
		{Name: "gh", Places: []ImportPlace{{Program: ProgramCodex, Path: "/c/config.toml"}, {Program: ProgramGrok, Path: "/g/config.toml"}}},
		{Name: "gh", Places: []ImportPlace{{Program: ProgramMuse, Path: "/m/settings.json"}}},
		{Name: "other", Places: []ImportPlace{{Program: ProgramOpenCode, Path: "/o/opencode.json"}}},
	}
	got := AlsoPrograms("gh", []string{"user settings"}, imports)
	if tag := AlsoTag(got); tag != "also in Claude Code, Codex, Muse Code" {
		t.Fatalf("tag %q from %+v", tag, got)
	}
	if tag := AlsoTag(AlsoPrograms("gh", []string{"x"}, nil)); tag != "also in Claude Code" {
		t.Fatalf("Claude only: %q", tag)
	}
	if got := AlsoPrograms("nobody", nil, imports); len(got) != 0 || AlsoTag(got) != "" {
		t.Fatalf("a name no program has: %+v", got)
	}
	if tag := AlsoTag(AlsoPrograms("gh", nil, imports[:1])); tag != "also in Codex" {
		t.Fatalf("Grok is not a program Arbor hands servers to: %q", tag)
	}
	def, err := workspace.ParseMCPDef([]byte(`{"command": "x"}`))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Join(ServerLinesAlso("gh", def, "on for all projects", got), "\n")
	for _, want := range []string{"also in Claude Code (user settings): ", "also in Codex (/c/config.toml): ", "codex mcp remove gh", "also in Muse Code (/m/settings.json): ", "refuses to start when it is given one twice"} {
		if !strings.Contains(lines, want) {
			t.Errorf("the lines lack %q:\n%s", want, lines)
		}
	}
	same := strings.Join(ServerLines("gh", def, "on", []string{"user settings"}), "\n")
	if !strings.Contains(same, "also in Claude Code (user settings): "+AlsoWords("gh")) {
		t.Errorf("ServerLines changed:\n%s", same)
	}
}
