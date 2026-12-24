package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/arbormcp"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestSendSaysItMayNeverArriveWhenAGuessedClaudeListsNothing(t *testing.T) {
	for _, c := range []struct{ name, claude, why string }{
		{"lists none", "echo '[]'", cantTellRuns},
		{"fails", "echo broken >&2; exit 1", "Claude Code's running agents couldn't be read"},
		{"lists one", "echo '[{\"sessionId\":\"s1\",\"cwd\":\"/w\",\"pid\":501,\"kind\":\"interactive\",\"status\":\"idle\"}]'", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, p := provenEnv(t)
			p.parents = map[int]int{9000: 8000, 8000: 503, 503: 400, 400: 1}
			t.Setenv("PATH", t.TempDir()+":/usr/bin:/bin")
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SHELL", "/bin/false")
			usual := t.TempDir()
			setKnown(t, usual)
			writeScript(t, filepath.Join(usual, "claude"), "#!/bin/sh\n"+c.claude+"\n")
			for i := range 2 {
				got := mcpServeRunWith(t, lookingOps(p.ops(e, "%3")), p.deps(), mcpToolCall("send", "arbor_send", map[string]any{"to": "boss", "message": "please run the tests"}))
				text, isErr := mcpText(t, got["send"])
				if isErr {
					t.Fatal(text)
				}
				if c.why == "" {
					if !strings.HasPrefix(text, "Sent to boss's mailbox. Arbor types it") {
						t.Errorf("send %d: %q", i, text)
					}
					continue
				}
				if !strings.HasPrefix(text, "Left in boss's mailbox, but it may never arrive: "+c.why) || strings.Contains(text, "Sent to") {
					t.Errorf("send %d: %q", i, text)
				}
			}
			for _, k := range programs.All() {
				if why := lookForUnseen(e.home)(k.Program); (why != "") != (c.why != "" && k.IsClaudeCode()) {
					t.Errorf("%s: %q", k.Name, why)
				}
			}
		})
	}
}

func TestWaitSaysOnceThatItCantTell(t *testing.T) {
	e, p := provenEnv(t)
	deps := p.deps()
	deps.Agents = func(context.Context) ([]arbormcp.Agent, error) { return nil, nil }
	for why, want := range map[string]string{
		cantTellRuns + " (why)": "boss may or may not be running: " + cantTellRuns + " (why).",
		claudeGoneText:          "Arbor can't tell whether boss is running: " + claudeGoneText + ".",
	} {
		deps.Unseen = func(program string) string {
			if program != claudeProgramWord {
				return ""
			}
			return why
		}
		p.parents = map[int]int{9000: 8000, 8000: 503, 503: 400, 400: 1}
		got := mcpServeAnswered(t, p.ops(e, "%3"), deps, mcpToolCall("w", "arbor_wait", map[string]any{"name": "boss", "timeout_seconds": 1}))
		if text, _ := mcpText(t, got["w"]); text != want {
			t.Errorf("%q, want %q", text, want)
		}
	}
}
