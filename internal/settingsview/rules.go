package settingsview

import (
	"path/filepath"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (s *State) arborHome() string {
	if s.SettingsPath == "" {
		return ""
	}
	return filepath.Dir(s.SettingsPath)
}

var readRules = workspace.ReadRulesIn

func (s *State) refreshRules() {
	s.rules = readRules(s.arborHome())
}

func (s *State) rulesValue() string {
	home := s.arborHome()
	if home == "" {
		return "Arbor's home is not known"
	}
	path := workspace.RulesPathIn(home)
	r := s.rules
	switch {
	case r.Left != "":
		return r.Left + " (" + path + ")"
	case r.Text == "":
		return "none (" + path + ")"
	}
	return "\"" + r.FirstLine() + "\", " + linesWord(r.Lines()) + " (" + path + ")"
}

func (s *State) rulesShortValue() string {
	r := s.rules
	switch {
	case r.Left != "":
		return "left out"
	case r.Text == "":
		return "none"
	}
	return linesWord(r.Lines())
}

func linesWord(n int) string {
	if n == 1 {
		return "1 line"
	}
	return strconv.Itoa(n) + " lines"
}

func (s *State) openRules(h Host) tea.Cmd {
	home := s.arborHome()
	if home == "" {
		h.Notice("Arbor's home is not known, so rules.md can't be opened")
		return nil
	}
	return s.openInEditor(h, workspace.RulesPathIn(home), "")
}
