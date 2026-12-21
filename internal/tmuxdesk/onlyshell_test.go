package tmuxdesk

import "testing"

func TestAPaneProgramIsAnAgentsWhenTheProgramTableOrClaudesRuleSaysSo(t *testing.T) {
	for program, want := range map[string]bool{
		"claude": true, "claude-code": true, "claude.exe": true, "node": true, "nodejs": true, "bun": true,
		"2.1.3": true, "codex": true, "opencode": true,
		"vim": false, "htop": false, "python3": false, "claude.": false, "1": false, "": false,
	} {
		if got := agentProgram(program); got != want {
			t.Errorf("agentProgram(%q) = %v, want %v", program, got, want)
		}
	}
}
