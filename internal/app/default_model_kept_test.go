package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const helperConversation = "0199aa11-2222-7333-8444-555566667777"

func startedOnDefault(t *testing.T, k programs.Kind, model string) *keyScene {
	t.Helper()
	sc := pickScene(t, modelRole(k, model, "high"))
	listing(t, "agy", agyLines)
	pickProgram(t, sc.m, k)
	pickTo(t, sc.m, "default")
	settlePick(sc.m, pressCmd(sc.m, "enter"))
	args := startedArgs(t, sc)
	if strings.Contains(args, model) {
		t.Fatalf("the first start names the identity's model:\n%s", args)
	}
	sc.m.agents.Inner().Polling = false
	const pid, start = 7300, "Sat Nov 28 09:00:00 2026"
	st := sc.m.agents.Inner().Started["helper"]
	st.Pane, st.PID, st.Start = "%73", pid, start
	sc.m.agents.Inner().Started["helper"] = st
	cards := t.TempDir()
	card := `{"pid":7300,"sessionId":"` + helperConversation + `","cwd":"` + sc.a.Path + `","procStart":"` + start + `","kind":"interactive","tmux":"helper:@1.%73","status":"idle"}`
	if err := os.WriteFile(filepath.Join(cards, "7300.json"), []byte(card), 0o600); err != nil {
		t.Fatal(err)
	}
	running := true
	sc.m.agents.SetOutsideOps(cards, func(p int) (string, error) {
		if p == pid && running {
			return start, nil
		}
		return "", os.ErrNotExist
	}, nil)
	sc.procs[pid] = 1
	sc.setSessions("helper")
	sc.setPanes("7300\thelper\t%73\t" + sc.a.Path + "\t" + sc.a.ID)
	sc.listing(fakeSession{ID: "a0000077", Name: "helper", Cwd: sc.a.Path, State: "idle", Status: "idle", PID: pid, SessionID: helperConversation})
	sc.poll(t)
	running = false
	sc.setSessions()
	sc.setPanes()
	for _, n := range sc.m.tree.State().Nodes {
		if n.Process.TmuxSession == "helper" && n.AgentRole == "Anyone" {
			return sc
		}
	}
	t.Fatalf("no record of helper with its identity: %s", oneScreenText(sc.m))
	return nil
}

func resumedArgs(t *testing.T, sc *keyScene, k programs.Kind) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(sc.a.Path)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(sc.m.userHome, ".claude", "projects", crew.Slug(real))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, helperConversation+".jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(sc.tmuxCallsNamed(t, "new-session"))
	if _, err := sc.m.agents.ResumeAgent(context.Background(), k.Runtime, helperConversation, sc.a.Path, "helper", false); err != nil {
		t.Fatal(err)
	}
	calls := sc.tmuxCallsNamed(t, "new-session")
	if len(calls) != before+1 {
		t.Fatalf("%d starts after the resume, want one more than %d", len(calls), before)
	}
	return strings.Join(calls[before], " ")
}

func TestAnAgentStartedOnDefaultComesBackOnDefault(t *testing.T) {
	k := programs.ByID(programs.IDClaudeCode)
	sc := startedOnDefault(t, k, "opus")
	if args := resumedArgs(t, sc, k); strings.Contains(args, "opus") || !strings.Contains(args, "--effort high") {
		t.Errorf("it came back on the identity's model, or without its effort:\n%s", args)
	}
}
