package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const agyConversation = "c6dc6887-6a6e-423a-8889-ad004a08a56c"

var agyWord = programs.ByID(programs.IDAntigravity).Runtime

// agyKeeps writes what Antigravity keeps in home after conversation id ran
// in folder dir.
func agyKeeps(t *testing.T, home, dir, id string) {
	t.Helper()
	agy := filepath.Join(home, ".gemini", "antigravity-cli")
	writeLines(t, filepath.Join(agy, "cache", "last_conversations.json"), `{"`+dir+`": "`+id+`"}`)
	writeLines(t, filepath.Join(agy, "conversations", id+".db"), "")
	now := time.Now()
	for _, p := range []string{filepath.Join(agy, "cache", "last_conversations.json"), filepath.Join(agy, "conversations", id+".db")} {
		if err := os.Chtimes(p, now, now); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnAntigravityResumeStartsItsOwnConversationWithItsModelAndSkip(t *testing.T) {
	for _, skip := range []bool{false, true} {
		r, calls := resumeRig(t)
		agyOnPath(t)
		agyKeeps(t, r.h.home, r.alpha.Path, agyConversation)
		n, err := r.h.tree.AddAgentNode(tree.RootID, "ag", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.AgentRuntime, n.Process.TmuxSession = "ag", true, agyWord, "ag"
		n.AgentModel = "gemini-4-hydrogen-low"
		r.s.syncRoles()
		if _, err := r.s.ResumeAgent(context.Background(), agyWord, agyConversation, r.alpha.Path, "ag", skip); err != nil {
			t.Fatalf("skip %v: %v", skip, err)
		}
		o := (*calls)[0]
		if o.Program != "agy" || o.Resume != agyConversation || o.Dir != r.alpha.Path || o.Model != "gemini-4-hydrogen-low" ||
			o.SkipPermissions != skip || o.Effort != "" || o.Sandbox != "" || o.Permission != "" || len(o.Args) != 0 {
			t.Errorf("skip %v: options %+v", skip, o)
		}
	}
}

func TestAnAntigravityRestoreStartsItsOwnConversationWithWhatItWasStartedWith(t *testing.T) {
	r, calls := resumeRig(t)
	agyOnPath(t)
	agyKeeps(t, r.h.home, r.alpha.Path, agyConversation)
	spec := RestoreSpec{Runtime: agyWord, ID: agyConversation, Dir: r.alpha.Path, Name: "ag", Model: "gemini-4-hydrogen-low", Skip: true}
	if _, err := r.s.RestoreAgent(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	o := (*calls)[0]
	if o.Program != "agy" || o.Resume != agyConversation || o.Model != "gemini-4-hydrogen-low" || !o.SkipPermissions || o.Effort != "" || o.Sandbox != "" {
		t.Errorf("options %+v", o)
	}
}

func TestAnAntigravityResumeRefusesAConversationItsFolderNoLongerNames(t *testing.T) {
	r, calls := resumeRig(t)
	agyOnPath(t)
	agyKeeps(t, r.h.home, r.alpha.Path, "75028604-f1ac-417d-aaac-d8545d3e6d62")
	writeLines(t, filepath.Join(r.h.home, ".gemini", "antigravity-cli", "conversations", agyConversation+".db"), "")
	if _, err := r.s.ResumeAgent(context.Background(), agyWord, agyConversation, r.alpha.Path, "ag", false); err == nil ||
		!strings.Contains(err.Error(), "Arbor can no longer tell which Antigravity conversation is this agent's") {
		t.Errorf("another conversation ran there: %v", err)
	}
	if _, err := r.s.ResumeAgent(context.Background(), agyWord, "", r.alpha.Path, "ag", false); err == nil || !strings.Contains(err.Error(), "will not guess") {
		t.Errorf("no conversation on the record: %v", err)
	}
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: agyWord, ID: "6f1f0d7e-0000-4000-8000-000000000000", Dir: r.alpha.Path, Name: "ag"}); err == nil ||
		!strings.Contains(err.Error(), "Arbor can't find Antigravity's conversation") {
		t.Errorf("a conversation Antigravity keeps no file of: %v", err)
	}
	if len(*calls) != 0 {
		t.Errorf("started %+v", *calls)
	}
}

func TestAnAntigravityPaneStartedHereTellsWhenItsSessionBeganAndWhatItWasStartedWith(t *testing.T) {
	s, _, alpha, _ := newState(t)
	began := time.Now().Add(-time.Minute).Truncate(time.Second)
	s.agents.BasicPanes = []CodexPane{{Name: "ag", Path: alpha.Path, PaneID: "%3", ProjectID: alpha.ID, ProjectName: "alpha", Found: true, Runtime: agyWord, Created: began}}
	s.agents.Started = map[string]StartedAgent{"ag": {At: began, Pane: "%3", PID: 77, Program: "agy", Model: "gemini-4-hydrogen-low", Dir: alpha.Path, Skip: true}}
	es := s.TreeEntriesByProject()[alpha.ID]
	if len(es) != 1 || es[0].Key != "agy:ag" || !es[0].SessionBegan.Equal(began) || !es[0].StartedHere || es[0].StartedPane != "%3" ||
		es[0].StartedModel != "gemini-4-hydrogen-low" || !es[0].StartedSkip || es[0].StartedDir != alpha.Path {
		t.Errorf("entries %+v", es)
	}
	s.agents.Started["ag"] = StartedAgent{At: began, Pane: "%3", PID: 77, Program: "grok"}
	if es := s.TreeEntriesByProject()[alpha.ID]; len(es) != 1 || es[0].StartedHere {
		t.Errorf("a start record of another program was taken: %+v", es)
	}
}
