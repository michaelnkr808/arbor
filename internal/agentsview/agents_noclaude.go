package agentsview

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func (m *State) claudeMissing() bool {
	return m.claudeEnabled() && !m.claude.Available()
}

func (m *State) otherProgramsInstalled() []programs.Kind {
	var out []programs.Kind
	for _, word := range pickerPrograms {
		if k := pickerKind(word); !k.IsClaudeCode() && m.installed(word) {
			out = append(out, k)
		}
	}
	return out
}

func noProgramReason() string {
	var names []string
	for _, word := range pickerPrograms {
		names = append(names, programName(word))
	}
	switch len(names) {
	case 0:
		return "No agent program was found on PATH, so an agent can't start"
	case 1:
		return names[0] + " wasn't found on PATH, so an agent can't start"
	case 2:
		return names[0] + " wasn't found on PATH, and neither was " + names[1] + ", so an agent can't start"
	}
	rest := names[1:]
	return names[0] + " wasn't found on PATH, and neither was " + strings.Join(rest[:len(rest)-1], ", ") + " or " + rest[len(rest)-1] + ", so an agent can't start"
}

func (m *State) missingInCycle(p *agentPicker) bool {
	if p.pickedProgram == "" && p.Identity != nil {
		return false
	}
	return !m.installed(p.runWord())
}

func plainProgramName(program string) string { return programName(program) }

func (m *State) OnlyOtherPrograms() bool {
	return m.claudeEnabled() && !m.agents.Found && m.agents.OthersFound
}

func (m *State) NoPrograms() bool {
	return m.claudeEnabled() && m.agents.Looked && !m.agents.Found && !m.agents.OthersFound
}

func ProgramsLookedFor() string {
	var names []string
	for _, word := range pickerPrograms {
		names = append(names, pickerKind(word).Program)
	}
	last := len(names) - 1
	return "Install one of them: " + strings.Join(names[:last], ", ") + " or " + names[last]
}

func (m *State) ClaudeListUnknown() bool { return m.agents.ClaudeUnknown }

// ClaudeListUnread reports whether the latest poll read no Claude Code list:
// claude is missing or its list failed. A poll's sync then judges no Claude
// record, and still makes and follows the other programs' records.
func (m *State) ClaudeListUnread() bool { return m.agents.ClaudeUnknown || m.agents.ClaudeListFailed }
