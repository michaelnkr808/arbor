package app

import (
	"errors"
	"testing"
)

func TestCloseAPlainCodexAgentSaysItsProjectLinesWereNotTyped(t *testing.T) {
	c := newCodexCloseEnv(t)
	c.fresh.PromptErr = errors.New("Codex showed no input line")
	c.closesThrough(t)
	if want := "Closed " + c.name + ": it starts again as a new conversation; its project lines were not typed (Codex showed no input line)"; c.m.notice != want {
		t.Errorf("notice %q, want %q", c.m.notice, want)
	}
}
