package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestBackendsTabSaysNotInstalledWithNoCodexProgram(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	s := &State{}
	s.HandleCodexStatus(CodexStatusMsg{Why: common.CodexStatus()})
	if short, long := s.CodexLines(); short != "not installed" {
		t.Fatalf("short = %q, long = %q", short, long)
	}
}

func TestGeneralRowsDoNotReadAsWorkingWithNoCodexProgram(t *testing.T) {
	s := &State{Settings: keys.DefaultSettings()}
	s.Settings.CodexAutoReviewOff = false
	if got := s.SettingValue(RowChecker); got != "Codex" {
		t.Fatalf("before the check: checker = %q", got)
	}
	s.HandleCodexStatus(CodexStatusMsg{Why: common.CodexMissingText})
	if got := s.SettingValue(RowChecker); got != "Codex (not installed)" {
		t.Errorf("checker = %q", got)
	}
	if got := s.SettingValue(RowCodexAuto); got != "on (no Codex)" {
		t.Errorf("auto review = %q", got)
	}
	s.HandleCodexStatus(CodexStatusMsg{Why: ""})
	if s.SettingValue(RowChecker) != "Codex" || s.SettingValue(RowCodexAuto) != "on" {
		t.Errorf("a ready Codex changed the rows: %q / %q", s.SettingValue(RowChecker), s.SettingValue(RowCodexAuto))
	}
	s.Settings.OutsideChecker = keys.CheckerOff
	s.HandleCodexStatus(CodexStatusMsg{Why: common.CodexMissingText})
	if got := s.SettingValue(RowChecker); got != "off" {
		t.Errorf("checker off = %q", got)
	}
}
