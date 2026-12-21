package workspace

import (
	"os"
	"strings"
	"testing"
)

const openCodeCraft = "---\nname: Ox\nkind: agent\nbackend: opencode\n---\nYou are Ox.\n"

func TestALeadsRequestForAnOpenCodeIdentityIsRefusedBeforeItReachesTheInbox(t *testing.T) {
	w, p, now := requestHome(t)
	if err := os.WriteFile(w.RolePath("ox.md"), []byte(openCodeCraft), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := w.AskSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Ox", Name: "ox", Why: "x"}, now)
	if err == nil || !strings.Contains(err.Error(), "Ox is an OpenCode identity, and OpenCode does not ask before it edits files or runs commands") || !strings.Contains(err.Error(), "only the owner starts one") {
		t.Errorf("plain request: %v", err)
	}
	_, err = w.AskNewSpecialist(SpecialistAsk{ProjectID: p.ID, Lead: "boss", Craft: "Oy", Name: "oy", Why: "x"}, []byte(strings.ReplaceAll(openCodeCraft, "Ox", "Oy")), now)
	if err == nil || !strings.Contains(err.Error(), "Oy is an OpenCode identity") {
		t.Errorf("new identity request: %v", err)
	}
	if reqs, _, _ := w.ListRequests(); len(reqs) != 0 {
		t.Errorf("requests waiting: %+v", reqs)
	}
	if entries, _ := os.ReadDir(w.draftsDir()); len(entries) != 0 {
		t.Errorf("drafts left: %v", entries)
	}
	if taken, _ := w.AgentNameTaken("ox", now); taken {
		t.Error("a refused request holds its name")
	}
}
