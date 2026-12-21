package tmuxdesk

import (
	"slices"
	"testing"
)

func TestAClaudeStartCarriesArborsOwnCLAUDECONFIGDIR(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	for name, o := range map[string]StartOptions{
		"start":  {Dir: dir},
		"resume": {Dir: dir, Resume: "conv"},
		"claude": {Dir: dir, Program: ProgramClaude},
	} {
		if args := startArgs("c1", "/bin/claude", o); !slices.Contains(args, "CLAUDE_CONFIG_DIR="+dir) {
			t.Errorf("%s: the start lacks CLAUDE_CONFIG_DIR: %v", name, args)
		}
	}
	if args := startArgs("c1", "/bin/codex", StartOptions{Dir: dir, Program: ProgramCodex}); slices.Contains(args, "CLAUDE_CONFIG_DIR="+dir) {
		t.Errorf("a Codex start carries it: %v", args)
	}
}

func TestAClaudeStartCarriesNothingWhenArborHasNoCLAUDECONFIGDIROrARelativeOne(t *testing.T) {
	for _, v := range []string{"", "rel/claude"} {
		t.Setenv("CLAUDE_CONFIG_DIR", v)
		for _, a := range startArgs("c1", "/bin/claude", StartOptions{Dir: t.TempDir()}) {
			if len(a) > 17 && a[:17] == "CLAUDE_CONFIG_DIR" {
				t.Errorf("value %q: the start carries %q", v, a)
			}
		}
	}
}

func TestTheOwnersCLAUDECONFIGDIRWordWinsOverArbors(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	args := startArgs("c1", "/bin/claude", StartOptions{Dir: dir, ExtraFlags: []string{"CLAUDE_CONFIG_DIR=/other"}})
	own, mine := slices.Index(args, "CLAUDE_CONFIG_DIR=/other"), slices.Index(args, "CLAUDE_CONFIG_DIR="+dir)
	if own < 0 || mine < 0 || own < mine {
		t.Errorf("order: own %d, arbor's %d in %v", own, mine, args)
	}
}
