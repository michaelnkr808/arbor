package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAnIdentitySaysWhatItsProgramReallyDoes(t *testing.T) {
	want := map[string]string{
		programs.IDClaudeCode:  "asks first",
		programs.IDCodex:       "asks outside its sandbox",
		programs.IDOpenCode:    "does not ask",
		programs.IDGrok:        "its own mode (auto-review)",
		programs.IDAntigravity: "edits without asking",
		programs.IDMuse:        "its own mode (auto-review)",
		"any":                  "the program's own mode",
	}
	if len(want) != len(programs.All())+1 {
		t.Errorf("%d backends pinned for %d programs", len(want), len(programs.All()))
	}
	for backend, words := range want {
		s, h := identities(t)
		writeTo(t, h.real.RolePath("ix.md"), "---\nname: Ix\nkind: agent\nbackend: "+backend+"\n---\nhi\n")
		s.ReloadRoles(h, "ix.md")
		selectRow(t, s, "Ix")
		if text := detail(s, h); !strings.Contains(text, "Permissions: "+words) || backend != programs.IDClaudeCode && strings.Contains(text, "asks first") {
			t.Errorf("%s: want %q in\n%s", backend, words, text)
		}
	}
}

func TestAPermissionLineOnAnyProgramIsSaidForClaudeCodeOnly(t *testing.T) {
	s, h := identities(t)
	writeTo(t, h.real.RolePath("ix.md"), "---\nname: Ix\nkind: agent\nbackend: any\npermission: plan\n---\nhi\n")
	s.ReloadRoles(h, "ix.md")
	selectRow(t, s, "Ix")
	if text := detail(s, h); !strings.Contains(text, "on Claude Code: plans first, changes nothing until you approve; on another program: its own mode") {
		t.Errorf("%s", text)
	}
}

func TestThePermissionsSettingSaysWhatEachProgramReallyDoes(t *testing.T) {
	why := RowPermissions.explanation()
	for _, want := range []string{
		"Claude Code: asks first.", "Codex: asks outside its sandbox.", "OpenCode: does not ask.",
		"Grok Build and Muse Code: its own mode (auto-review).", "Antigravity: edits without asking, and may run commands it considers safe.",
	} {
		if !strings.Contains(why, want) {
			t.Errorf("lacks %q: %s", want, why)
		}
	}
	if strings.Contains(why, "ask before editing") || strings.Contains(RowPermissions.keysHint(), "ask") {
		t.Errorf("still says new agents ask: %s / %s", why, RowPermissions.keysHint())
	}
	s, _ := identities(t)
	s.Settings = keys.DefaultSettings()
	if got := s.SettingValue(RowPermissions); got != "each program's own mode" {
		t.Errorf("value %q", got)
	}
	if got := s.settingShortValue(RowPermissions); got != "own mode" {
		t.Errorf("the list's value %q", got)
	}
	s.Settings.DefaultPermissions = keys.PermissionsSkip
	if got := s.settingShortValue(RowPermissions); got != "skip" {
		t.Errorf("the list's value on skip %q", got)
	}
}
