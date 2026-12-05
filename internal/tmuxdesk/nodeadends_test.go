package tmuxdesk

import "testing"

// Codex's folder trust screen is a first-run screen the owner answers, like
// Claude's: Arbor recognises it only to say so, never to answer it.
func TestCodexTrustScreenIsARefusedFirstRunScreen(t *testing.T) {
	screen := ` > You are running Codex in /tmp/arbor-proj/worktrees/a1

   Do you trust the contents of this directory? Working with untrusted
   contents comes with higher risk of prompt injection.

 › 1. Yes, continue
   2. No, quit

   Press enter to continue
`
	p := ParsePrompt(screen)
	if p.Kind != PromptRefused || p.Refusal != RefusalTrust || p.Answerable() {
		t.Errorf("prompt = %+v", p)
	}
}
