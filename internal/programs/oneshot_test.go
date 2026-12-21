package programs

import (
	"strings"
	"testing"
)

func TestOneShotReadsTheProgramsOwnCommandLine(t *testing.T) {
	for line, want := range map[string]bool{
		"codex exec fix the bug":                   true,
		"codex e fix the bug":                      true,
		"node /opt/homebrew/bin/codex exec --json": true,
		"/x/codex.js review":                       true,
		"codex -m gpt-5 -c a=b exec fix":           true,
		"codex --model=gpt-5 exec fix":             true,
		"codex login":                              true,
		"codex --help":                             true,
		"codex -V":                                 true,
		"codex":                                    false,
		"codex resume":                             false,
		"codex resume --last":                      false,
		"codex fork":                               false,
		"codex fix the bug":                        false,
		"codex -i shot.png exec":                   false,
		"codex -m gpt-5 fix the bug":               false,
		"codex -m exec fix the bug":                false,
		"codex --dangerously-bypass-approvals-and-sandbox": false,
		"codex --unheard-of exec":                          false,
		"codex -- exec":                                    false,
		"codexd exec":                                      false,
		"vim codex exec":                                   false,
	} {
		if got := ByProgram("codex").OneShot(strings.Fields(line)); got != want {
			t.Errorf("codex %q: OneShot = %v, want %v", line, got, want)
		}
	}
	for line, want := range map[string]bool{
		"opencode run fix the bug":      true,
		"opencode --standalone run fix": true,
		"opencode -s abc run fix":       true,
		"opencode models --standalone":  true,
		"opencode serve":                true,
		"opencode --version":            true,
		"opencode":                      false,
		"opencode --standalone":         false,
		"opencode mini":                 false,
		"opencode -p run":               false,
		"opencode --prompt run":         false,
		"opencode -c":                   false,
		"opencode --unheard-of run":     false,
		"opencodex run":                 false,
	} {
		if got := ByProgram("opencode").OneShot(strings.Fields(line)); got != want {
			t.Errorf("opencode %q: OneShot = %v, want %v", line, got, want)
		}
	}
	for _, k := range []Kind{ByID(IDClaudeCode), ByProgram("zzz")} {
		if k.OneShot([]string{"claude", "-p", "hi"}) || k.OneShot([]string{"zzz", "exec"}) {
			t.Errorf("%s: a program with no one-shot shape must never read as one", k.Name)
		}
	}
}
