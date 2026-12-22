package arbormcp

import (
	"strings"
	"testing"
)

func TestASpecialistRequestPassesItsProgramAndModelOn(t *testing.T) {
	e := newEnv(t)
	e.cfg.Backend.RequestSpecialistOn = func(identity, why, text, program, model string) (string, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.asked = append(e.asked, strings.Join([]string{identity, why, program, model}, "|"))
		return "Asked the owner.", nil
	}
	c := e.start()
	if text, isErr := c.tool("arbor_request_specialist", map[string]any{"identity": "Literature", "why": "papers", "program": "codex", "model": "gpt-5.5"}); isErr || text != "Asked the owner." {
		t.Fatalf("request: %q", text)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.asked) != 1 || e.asked[0] != "Literature|papers|codex|gpt-5.5" {
		t.Errorf("asked %v", e.asked)
	}
}

func TestAProgramIsNotDroppedWhenOnlyThePlainRequestIsThere(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	if text, isErr := c.tool("arbor_request_specialist", map[string]any{"identity": "Literature", "why": "papers", "program": "codex"}); !isErr || !strings.Contains(text, "not available") {
		t.Errorf("request: %q", text)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.asked) != 0 {
		t.Errorf("asked %v", e.asked)
	}
}
