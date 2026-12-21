package agentsview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func ocStartsMade(t *testing.T) [][]string {
	t.Helper()
	data, err := os.ReadFile(os.Getenv("FAKE_TMUX_LOG"))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(string(data), "\n") {
		if args := strings.Split(line, "\x1f"); args[0] == "new-session" {
			out = append(out, args)
		}
	}
	return out
}

func TestAnOpenCodeIdentityIsRecordedAtItsStartAndKeptOnEveryStartAgain(t *testing.T) {
	prompt := filepath.Join(t.TempDir(), "ox.md")
	if err := os.WriteFile(prompt, []byte("You are Ox.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ox := tmuxdesk.StartOptions{Program: "opencode", PromptFile: prompt}

	r, _ := ocModelRig(t)
	r.s.agents.Started = map[string]StartedAgent{"oc": {Pane: "%9", PID: 90, Program: "opencode", Model: ocPicked, Role: "Ox"}}
	r.s.agents.OpenCodePanes = []CodexPane{{Name: "oc", Path: r.alpha.Path, PaneID: "%9", PanePID: 90, ProjectID: r.alpha.ID, Found: true, Runtime: "opencode"}}
	first := TreeEntry{Runtime: "opencode", TmuxName: "oc"}
	r.s.startedByKey(&first)
	if !first.StartedHere || first.StartedRole != "Ox" {
		t.Fatalf("the first start's record: here %v role %q", first.StartedHere, first.StartedRole)
	}

	paths := map[string]func(r *branchRig) (Restored, error){
		"w and :restart": func(r *branchRig) (Restored, error) {
			st, err := r.s.ResumeAgent(context.Background(), "opencode", ocNamed, r.alpha.Path, "oc", false)
			return Restored{Name: st.Name, Pane: st.Pane, PID: st.PID}, err
		},
		"R": func(r *branchRig) (Restored, error) {
			return r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: "opencode", ID: ocNamed, Dir: r.alpha.Path, Name: "oc", Model: ocPicked, Role: ocRoleOf(r)})
		},
		":close": func(r *branchRig) (Restored, error) {
			id, err := tmuxdesk.NewOpenCodeSessionID()
			if err != nil {
				return Restored{}, err
			}
			st, err := r.s.StartOpenCodeFresh(context.Background(), r.alpha.Path, "oc", id)
			return Restored{Name: st.Name, Pane: st.Pane, PID: st.PID}, err
		},
	}
	for path, again := range paths {
		r, _ := ocIdentityAgainRig(t, ox, "")
		for round := 1; round <= 2; round++ {
			res, err := again(r)
			if err != nil {
				t.Fatalf("%s %d: %v", path, round, err)
			}
			made := ocStartsMade(t)
			if len(made) != round {
				t.Fatalf("%s %d: starts %q", path, round, made)
			}
			got := ocInstructions(t, path, made[round-1])
			if len(got) != 1 {
				t.Fatalf("%s %d: instructions %q", path, round, got)
			}
			if data, err := os.ReadFile(got[0]); err != nil || !strings.Contains(string(data), "You are Ox.") {
				t.Errorf("%s %d: %q %v", path, round, data, err)
			}
			if res.Pane == "" {
				res.Pane, res.PID = fmt.Sprintf("%%%d", round), 100+round
			}
			r.s.NoteRestarted(RestoreSpec{Runtime: "opencode", Dir: r.alpha.Path, Name: "oc", Model: ocPicked, Role: ocRoleOf(r)}, res)
			r.s.agents.OpenCodePanes = []CodexPane{{Name: res.Name, Path: r.alpha.Path, PaneID: res.Pane, PanePID: res.PID, ProjectID: r.alpha.ID, Found: true, Runtime: "opencode"}}
			e := TreeEntry{Runtime: "opencode", TmuxName: res.Name}
			r.s.startedByKey(&e)
			if !e.StartedHere || e.StartedRole != "Ox" {
				t.Errorf("%s %d: the record after it: here %v role %q (%+v)", path, round, e.StartedHere, e.StartedRole, res)
			}
		}
	}
}

func ocRoleOf(r *branchRig) string {
	for _, n := range r.h.tree.Children(tree.RootID) {
		if n.ClaudeID == "oc" {
			return n.AgentRole
		}
	}
	return ""
}
