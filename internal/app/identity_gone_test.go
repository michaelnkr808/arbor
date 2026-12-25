package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func ranAsLead(_ *deskEnv, n *tree.Node) { n.AgentRole = "Lead" }

func TestAnAgentWhoseIdentityIsGoneAsksForPermissionsAndTheOwnerIsTold(t *testing.T) {
	eachStartAgain(t, "--chrome", "", func(t *testing.T, e *deskEnv, o tmuxdesk.StartOptions, before string) {
		if o.SkipPermissions || o.Permission != "default" {
			t.Errorf("started with skip %v, mode %q", o.SkipPermissions, o.Permission)
		}
		log := strings.Join(logLines(t, e.ws, "bravo", "Lead"), "\n")
		for where, said := range map[string]string{"before": before, "the notice": e.m.notice, "the log": log} {
			if !strings.Contains(said, "Lead") || !strings.Contains(said, "identity") || !strings.Contains(said, "so it asks for permissions") {
				t.Errorf("%s: %q", where, said)
			}
		}
		if n := conversationNode(onDisk(t, e.ws, e.b), "conv-bravo"); n == nil || n.SkipPermissions {
			t.Errorf("its record: %+v", n)
		}
	}, ranAsLead)
}

func TestAnAgentThatGetsItsIdentityAgainKeepsItsSkip(t *testing.T) {
	for name, set := range map[string]func(*testing.T, *deskEnv){
		"its identity is there": func(t *testing.T, e *deskEnv) {
			if err := os.MkdirAll(e.ws.RolesDir(), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(e.ws.RolePath("lead.md"), []byte("---\nname: Lead\nkind: agent\nbackend: claudecode\n---\nYou lead.\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"Arbor kept the words it ran with": func(t *testing.T, e *deskEnv) {
			if err := e.ws.KeepIdentity("conv-bravo", workspace.KeptIdentity{Source: filepath.Join(e.userHome, "gone.md"), Text: "You lead.\n"}); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			eachStartAgain(t, "--chrome", "", func(t *testing.T, e *deskEnv, o tmuxdesk.StartOptions, before string) {
				if !o.SkipPermissions || o.PromptFile == "" || strings.Contains(before+e.m.notice, "asks for permissions") {
					t.Errorf("started with skip %v, prompt %q, before %q, notice %q", o.SkipPermissions, o.PromptFile, before, e.m.notice)
				}
			}, func(e *deskEnv, n *tree.Node) {
				ranAsLead(e, n)
				set(t, e)
			})
		})
	}
}

func TestCloseOfAnAgentThatDidNotSkipNamesItsLostIdentityOnceItStarted(t *testing.T) {
	r := newCloseEnv(t)
	n := r.m.tree.Get(r.nodes["solo"])
	n.AgentRole = "Reader"
	selectAgent(t, r.m, "solo")
	colon(r.m, "close")
	closeStep(r.m, pressCmd(r.m, "y"))
	r.set(t, "solo", "working")
	r.finish(t, "solo")
	if n.SkipPermissions || n.AgentPermission != "default" || !strings.Contains(r.m.notice, "without its Reader identity, which Arbor can't bring back, so it asks for permissions") {
		t.Errorf("skip %v, mode %q, notice %q", n.SkipPermissions, n.AgentPermission, r.m.notice)
	}
}

func TestCloseOfAnAgentWhoseIdentityIsGoneSaysSoAndAsks(t *testing.T) {
	r := newCloseEnv(t)
	n := r.m.tree.Get(r.nodes["solo"])
	n.AgentRole, n.SkipPermissions = "Reader", true
	selectAgent(t, r.m, "solo")
	colon(r.m, "close")
	question := r.m.closePrompt()
	closeStep(r.m, pressCmd(r.m, "y"))
	r.set(t, "solo", "working")
	r.finish(t, "solo")
	if len(r.skips) != 1 || r.skips[0] || n.SkipPermissions || n.AgentPermission != "default" {
		t.Errorf("started with skip %v, its record says skip %v, mode %q", r.skips, n.SkipPermissions, n.AgentPermission)
	}
	for where, said := range map[string]string{"the question": question, "the notice": r.m.notice} {
		if !strings.Contains(said, "without its Reader identity, which Arbor can't bring back, so it asks for permissions") {
			t.Errorf("%s: %q", where, said)
		}
	}
}
