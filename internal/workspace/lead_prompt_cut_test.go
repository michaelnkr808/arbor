package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestALeadPromptOver64KBSaysItWasCut(t *testing.T) {
	for size, want := range map[int]bool{maxLeadPromptRead: false, maxLeadPromptRead + 1: true} {
		w, p := briefProject(t)
		if err := w.SetProjectLead(p.ID, "boss"); err != nil {
			t.Fatal(err)
		}
		lead := filepath.Join(t.TempDir(), "lead.md")
		if err := os.WriteFile(lead, []byte(strings.Repeat("l", size)), 0o600); err != nil {
			t.Fatal(err)
		}
		for name, cut := range map[string]bool{"boss": want, "other": false} {
			got := false
			if _, _, err := w.ComposeAgentPromptWith(p.ID, name, "", true, Positions{LeadPrompt: lead, LeadPromptCut: &got}); err != nil || got != cut {
				t.Errorf("%s with %d bytes: cut %v, %v", name, size, got, err)
			}
		}
	}
}
