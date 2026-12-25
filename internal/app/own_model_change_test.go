package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAModelTheProgramChangesByItselfIsNotThePersonsSwitch(t *testing.T) {
	sc := startedOnDefault(t, programs.ByID(programs.IDClaudeCode), "opus")
	n := agentNamed(sc.m.tree, "helper")
	const start = "Sat Nov 28 09:00:00 2026"
	sc.m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == 7300 || pid == os.Getpid() {
			return start, nil
		}
		return "", os.ErrNotExist
	}, nil)
	real, err := filepath.EvalSymlinks(sc.a.Path)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(sc.m.userHome, ".claude", "projects", crew.Slug(real), helperConversation+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	var lines []string
	at := time.Now().Add(time.Second)
	says := func(line string) {
		t.Helper()
		at = at.Add(time.Second)
		lines = append(lines, fmt.Sprintf(line, at.UTC().Format(time.RFC3339Nano)))
		if err := os.WriteFile(transcript, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		sc.setSessions("helper")
		sc.setPanes("7300\thelper\t%73\t" + sc.a.Path + "\t" + sc.a.ID)
		sc.listing(fakeSession{ID: "a0000077", Name: "helper", Cwd: sc.a.Path, State: "idle", Status: "idle", PID: 7300, SessionID: helperConversation})
		sc.poll(t)
		sc.poll(t)
	}
	answers := func(model string) {
		t.Helper()
		says(`{"type":"assistant","timestamp":"%s","message":{"model":"` + model + `","content":[]}}`)
	}
	answers("claude-opus-4-5")
	if n.ModelSeen != "claude-opus-4-5" {
		t.Fatalf("the first answer was not seen: %+v", n)
	}
	for _, model := range []string{"claude-sonnet-4-5", "claude-opus-4-5", "claude-sonnet-4-5"} {
		if answers(model); n.AgentModel != "" || n.ModelFrom != tree.ModelDefault {
			t.Fatalf("it went to %s by itself: recorded %q from %q", model, n.AgentModel, n.ModelFrom)
		}
	}
	says(`{"type":"user","timestamp":"%s","message":{"role":"user","content":"<local-command-stdout>Set model to Sonnet 4.5 and saved as your default for new sessions</local-command-stdout>"}}`)
	answers("claude-sonnet-4-5")
	if n.AgentModel != "claude-sonnet-4-5" || n.ModelFrom != tree.ModelPicked {
		t.Errorf("the person's /model: recorded %q from %q", n.AgentModel, n.ModelFrom)
	}
}
