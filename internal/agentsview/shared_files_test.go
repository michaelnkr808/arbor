package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestASignInNoticeThatCanNotBeSavedIsSaid(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndOpenCode(t)
	path := filepath.Join(r.ws.Home(), "mcp-signin.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.s.tellMCPOld()
	if !strings.Contains(r.h.notice, "may need a sign-in") {
		t.Fatalf("notice %q", r.h.notice)
	}
	r.s.endSignInOffer(true)
	r.s.mcpOld.signIn.saves.Wait()
	r.h.notice = ""
	r.s.tellMCPOld()
	if !strings.Contains(r.h.notice, "could not be saved") || !strings.Contains(r.h.notice, "mcp-signin.json can't be read") {
		t.Errorf("notice %q", r.h.notice)
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Errorf("the file is now %q", data)
	}
	r.h.notice = ""
	r.s.tellMCPOld()
	if strings.Contains(r.h.notice, "could not be saved") {
		t.Errorf("said twice: %q", r.h.notice)
	}
}

func TestAPickThatCanNotBeSavedIsSaidAndTheStartGoesOn(t *testing.T) {
	r := pinPickerRig(t)
	path := filepath.Join(r.h.ws.Home(), "picker.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if cmd := r.s.AcceptAgentNameInFolder("c1"); cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	if !strings.Contains(r.h.notice, "Starting c1") || !strings.Contains(r.h.notice, "picker.json can't be read") {
		t.Errorf("notice %q", r.h.notice)
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Errorf("the file is now %q", data)
	}
}
