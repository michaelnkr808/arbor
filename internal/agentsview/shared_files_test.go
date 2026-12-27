package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func wantOneSetAside(t *testing.T, path, damaged string) {
	t.Helper()
	kept, err := filepath.Glob(path + ".damaged-*")
	if err != nil || len(kept) != 1 {
		t.Fatalf("set aside %v, %v; want one", kept, err)
	}
	if data, _ := os.ReadFile(kept[0]); string(data) != damaged {
		t.Errorf("the one set aside holds %q", data)
	}
}

func TestADamagedSignInFileIsSaidOnceAndStartedFresh(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndOpenCode(t)
	path := filepath.Join(r.ws.Home(), "mcp-signin.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	said := 0
	for range 6 {
		r.h.notice = ""
		r.s.tellMCPOld()
		r.s.mcpOld.signIn.saves.Wait()
		if strings.Contains(r.h.notice, "mcp-signin.json was damaged") {
			said++
		}
	}
	if said != 1 {
		t.Errorf("said %d times, want once", said)
	}
	s := mcpview.LoadSignIn(r.ws.Home())
	if !s.WasTold(workspace.MCPCodex, "gh") || !s.WasTold(workspace.MCPOpenCode, "gh") {
		t.Errorf("saved %+v", s)
	}
	wantOneSetAside(t, path, "{")
}

func TestASignInNoticeThatCanNotBeSavedIsSaid(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndOpenCode(t)
	if err := os.Mkdir(filepath.Join(r.ws.Home(), "mcp-signin.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.s.tellMCPOld()
	r.s.endSignInOffer(true)
	r.s.mcpOld.signIn.saves.Wait()
	r.h.notice = ""
	r.s.tellMCPOld()
	if !strings.Contains(r.h.notice, "could not be saved") || !strings.Contains(r.h.notice, "mcp-signin.json can't be read") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func startPlain(t *testing.T, r *startRig, name string) string {
	t.Helper()
	r.s.agents.StartingAgent = false
	r.s.agents.Picker = nil
	r.s.openPickerFor(startTarget{})
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if cmd := r.s.AcceptAgentNameInFolder(name); cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	if !strings.Contains(r.h.notice, "Starting "+name) {
		t.Errorf("notice %q", r.h.notice)
	}
	return r.h.notice
}

func TestADamagedPickerMemoryIsSaidOnceAndThePickIsKept(t *testing.T) {
	r := pinPickerRig(t)
	path := filepath.Join(r.h.ws.Home(), "picker.json")
	damaged := `{"program":"claudecode","models":{"claudecode":5}}`
	if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}
	pickModel(t, r.s, "opus")
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if cmd := r.s.AcceptAgentNameInFolder("c1"); cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	if !strings.Contains(r.h.notice, "Starting c1") || !strings.Contains(r.h.notice, "picker.json was damaged") {
		t.Errorf("first start: %q", r.h.notice)
	}
	if said := startPlain(t, r, "c2"); strings.Contains(said, "picker") {
		t.Errorf("second start: %q", said)
	}
	if got := r.h.ws.PickerMemory(); got.Program != "claudecode" || got.Models["claudecode"] != "opus" {
		t.Errorf("remembered %+v", got)
	}
	wantOneSetAside(t, path, damaged)
}

func TestAPickThatCanNotBeSavedIsSaidAndTheStartGoesOn(t *testing.T) {
	r := pinPickerRig(t)
	if err := os.Mkdir(filepath.Join(r.h.ws.Home(), "picker.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if said := startPlain(t, r, "c1"); !strings.Contains(said, "picker.json can't be read") {
		t.Errorf("notice %q", said)
	}
}
