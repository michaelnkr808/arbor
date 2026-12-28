package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const droppedSkip = "without skip"

func bypassLine(at time.Time) string {
	return "{\"type\":\"user\",\"permissionMode\":\"bypassPermissions\",\"timestamp\":\"" + at.UTC().Format("2006-01-02T15:04:05.000Z") + "\"}\n"
}

func realProcesses(t *testing.T) {
	was := agentops.ProcessGone
	agentops.ProcessGone = claudecode.PIDGone
	t.Cleanup(func() { agentops.ProcessGone = was })
}

func (r *cutRig) saysInBypass(at time.Time) {
	r.t.Helper()
	if !r.k.IsClaudeCode() {
		return
	}
	real, err := filepath.EvalSymlinks(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(r.userHome, ".claude", "projects", crew.Slug(real), r.conv+".jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		r.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(bypassLine(at)); err != nil {
		r.t.Fatal(err)
	}
}

func (r *cutRig) identityNames(lines string) {
	r.put(filepath.Join(r.ws.Home(), "roles", "one.md"), "---\nname: One\nkind: agent\nbackend: any\n"+lines+"---\nYou help.\n")
}

func (r *cutRig) runsAs(what string, skips bool, mode string) *tree.Node {
	r.t.Helper()
	panes := r.agents()
	if len(panes) != 1 {
		r.t.Fatalf("%s: %d agents run; notice %q", what, len(panes), r.m.notice)
	}
	pid, _ := strconv.Atoi(strings.Fields(panes[0])[2])
	words, err := tmuxdesk.ProcessArgv(pid)
	if err != nil {
		r.t.Fatal(err)
	}
	skips = skips && r.k.Launch().SkipFlag != ""
	if !r.k.Has(programs.PermissionModes) {
		mode = ""
	}
	given := ""
	if at := slices.Index(words, "--permission-mode"); at >= 0 {
		given = words[at+1]
	}
	if got := r.k.Launch().SkipFlag != "" && slices.Contains(words, r.k.Launch().SkipFlag); got != skips || given != mode {
		r.t.Errorf("%s: runs with skip %v, mode %q, want %v, %q: %q", what, got, given, skips, mode, words)
	}
	r.polls(3)
	n := r.oneOf(what)
	if n.SkipPermissions != skips || r.k.Has(programs.PermissionModes) && n.AgentPermission != mode {
		r.t.Errorf("%s: its record says skip %v, mode %q, want %v, %q", what, n.SkipPermissions, n.AgentPermission, skips, mode)
	}
	return n
}

func (r *cutRig) endsAndR(what string) string {
	r.t.Helper()
	r.tmux("kill-session", "-t", "=keen")
	time.Sleep(300 * time.Millisecond)
	r.reopen()
	r.polls(4)
	r.asksToRestore(what)
	r.m.View()
	r.settles(pressCmd(r.m, "y"))
	return r.m.notice
}

func (r *cutRig) oldSkipIn(identity string, before func(n *tree.Node)) {
	r.t.Helper()
	r.saysInBypass(time.Now().Add(-10 * time.Minute))
	if before != nil {
		before(agentNamed(r.m.tree, "keen"))
	}
	r.recordOf(skipRecord{role: "One", identity: identity})
}

func TestASkipThatWasDroppedStaysAwayAtEveryLaterStart(t *testing.T) {
	realProcesses(t)
	ways := map[string]func(r *cutRig, what string) string{
		"restart": (*cutRig).restarts,
		"R":       (*cutRig).endsAndR,
	}
	for name, again := range ways {
		t.Run("w then "+name+" twice", func(t *testing.T) {
			eachCutProgram(t, func(t *testing.T, r *cutRig) {
				r.oldSkipIn("permission: auto\n", nil)
				if said := r.pressesW(); strings.Contains(said, droppedSkip) != (r.k.Launch().SkipFlag != "") {
					t.Errorf("w says %q", said)
				}
				r.runsAs("w", false, "auto")
				for _, what := range []string{"second start", "third start"} {
					if said := again(r, what); strings.Contains(said, droppedSkip) {
						t.Errorf("%s says it again: %q", what, said)
					}
					r.runsAs(what, false, "auto")
				}
			})
		})
	}
}

func TestADroppedSkipStaysAwayOnceTheIdentityNamesNoMode(t *testing.T) {
	realProcesses(t)
	for name, c := range map[string]struct {
		change func(r *cutRig, n *tree.Node)
		mode   string
	}{
		"its mode line taken out": {func(r *cutRig, _ *tree.Node) { r.identityNames("") }, "auto"},
		"no identity":             {func(_ *cutRig, n *tree.Node) { n.AgentRole = "" }, "auto"},
		"no mode in its record":   {func(r *cutRig, n *tree.Node) { r.identityNames(""); n.AgentPermission = "" }, "default"},
	} {
		t.Run(name, func(t *testing.T) {
			eachCutProgram(t, func(t *testing.T, r *cutRig) {
				r.oldSkipIn("permission: auto\n", nil)
				r.pressesW()
				r.runsAs("w", false, "auto")
				n := agentNamed(r.m.tree, "keen")
				c.change(r, n)
				st := r.m.agents.Inner().Started["keen"]
				st.Role, st.Permission = n.AgentRole, n.AgentPermission
				r.m.agents.Inner().Started["keen"] = st
				r.m.persist()
				for what, again := range []func(r *cutRig, what string) string{(*cutRig).restarts, (*cutRig).endsAndR, (*cutRig).restarts} {
					start := "start " + strconv.Itoa(what+2)
					if said := again(r, start); strings.Contains(said, droppedSkip) {
						t.Errorf("%s says %q", start, said)
					}
					r.runsAs(start, false, c.mode)
				}
			})
		})
	}
}

func TestASkipThePersonTurnedOnInTheProgramStays(t *testing.T) {
	realProcesses(t)
	for _, identity := range []string{"permission: auto\n", ""} {
		r := newCutRig(t, programs.ByID(programs.IDClaudeCode), buildFoundStandIn(t))
		r.oldSkipIn("permission: auto\n", nil)
		r.pressesW()
		r.runsAs("w", false, "auto")
		r.identityNames(identity)
		r.saysInBypass(time.Now().Add(2 * time.Second))
		if said := r.restarts("switched"); strings.Contains(said, droppedSkip) {
			t.Errorf("says %q", said)
		}
		r.runsAs("switched", true, "")
		r.identityNames("permission: auto\n")
		time.Sleep(3 * time.Second)
		for _, what := range []string{"second start", "third start"} {
			if said := r.restarts(what); strings.Contains(said, droppedSkip) {
				t.Errorf("%s says %q", what, said)
			}
			if n := r.runsAs(what, true, ""); !n.SkipChosen {
				t.Errorf("%s: the record does not say that the person chose skip", what)
			}
		}
	}
}

func TestTheRecordSaysWhatAnOldRecordOfSkipAndAModeReallyRunsWith(t *testing.T) {
	realProcesses(t)
	r := newCutRig(t, programs.ByID(programs.IDClaudeCode), buildFoundStandIn(t))
	r.oldSkipIn("", func(n *tree.Node) { n.AgentPermission = "auto" })
	r.pressesW()
	r.runsAs("w", true, "")
	r.restarts("second start")
	r.runsAs("second start", true, "")
	r.identityNames("permission: auto\n")
	if said := r.restarts("a mode now"); !strings.Contains(said, droppedSkip) {
		t.Errorf("says %q", said)
	}
	r.runsAs("a mode now", false, "auto")
}

func (r *cutRig) unanswered(cmd tea.Cmd) {
	r.t.Helper()
	if cmd == nil {
		return
	}
	if v := reflect.ValueOf(cmd()); v.Kind() == reflect.Slice {
		for i := range v.Len() {
			if c, ok := v.Index(i).Interface().(tea.Cmd); ok {
				r.unanswered(c)
			}
		}
	}
}

func TestAStartArborDidNotSeeFinishLeavesTheRecordAsTheAgentRuns(t *testing.T) {
	realProcesses(t)
	t.Run("its conversation", func(t *testing.T) {
		eachCutProgram(t, func(t *testing.T, r *cutRig) {
			r.oldSkipIn("permission: auto\n", nil)
			r.pointed()
			r.unanswered(pressCmd(r.m, "w"))
			r.reopen()
			r.runsAs("after the quit", false, "auto")
		})
	})
	t.Run("a new one", func(t *testing.T) {
		eachCutProgram(t, func(t *testing.T, r *cutRig) {
			r.oldSkipIn("", nil)
			ctx, a := context.Background(), &r.m.agents
			var err error
			switch k := r.k; {
			case k.IsClaudeCode():
				_, err = a.StartFresh(ctx, r.dir, "keen", false)
			case k.IsCodex():
				_, err = a.StartCodexFresh(ctx, r.dir, "keen", false, "", "")
			case k.IsOpenCode():
				_, err = a.StartOpenCodeFresh(ctx, r.dir, "keen", cutNewSes)
			case k.IsGrok():
				_, err = a.StartGrokFresh(ctx, r.dir, "keen", cutNewConv)
			default:
				_, err = a.StartScreenFresh(ctx, k, r.dir, "keen", false, "")
			}
			if err != nil {
				t.Fatal(err)
			}
			r.reopen()
			r.runsAs("after the quit", false, "")
		})
	})
}

func TestACloseAfterADroppedSkipGoesByWhoTurnedItOn(t *testing.T) {
	for name, c := range map[string]struct {
		at    time.Duration
		skips bool
	}{"before Arbor's start": {-time.Hour, false}, "by hand since": {time.Hour, true}} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			stub := closeStart
			real := func(m *Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
				return m.agents.StartFreshAs
			}
			closeStart = func(m *Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
				return func(ctx context.Context, dir, name string, skip bool, id string) (tmuxdesk.Started, error) {
					_, _ = real(m)(ctx, dir, name, skip, id)
					return stub(m)(ctx, dir, name, skip, id)
				}
			}
			var asked []tmuxdesk.StartOptions
			r.m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
				asked = append(asked, o)
				return tmuxdesk.Started{Name: o.Name, Pane: closeNewPane, PID: closeNewPID, SessionID: o.SessionID}, true, nil
			})
			r.writeRole(t, "one.md", "---\nname: One\nkind: agent\nbackend: any\npermission: auto\n---\nYou help.\n")
			n := r.m.tree.Get(r.nodes["solo"])
			n.AgentRole, n.AgentPermission, n.SkipPermissions = "One", "auto", false
			start := time.Now()
			n.Process.ProcAt, n.Process.ClaudeStart = start.UnixMilli(), ""
			if err := os.WriteFile(filepath.Join(filepath.Dir(r.transcript), "sess-solo.jsonl"), []byte(bypassLine(start.Add(c.at))), 0o600); err != nil {
				t.Fatal(err)
			}
			selectAgent(t, r.m, "solo")
			colon(r.m, "close")
			question := r.m.closePrompt()
			closeStep(r.m, pressCmd(r.m, "y"))
			r.set(t, "solo", "working")
			r.finish(t, "solo")
			mode := map[bool]string{false: "auto"}[c.skips]
			if len(asked) != 1 || asked[0].SkipPermissions != c.skips || asked[0].Permission != mode {
				t.Errorf("tmux was asked for %+v", asked)
			}
			if n.SkipPermissions != c.skips || n.AgentPermission != mode || n.SkipChosen != c.skips {
				t.Errorf("its record says skip %v, chosen %v, mode %q", n.SkipPermissions, n.SkipChosen, n.AgentPermission)
			}
			if strings.Contains(question+r.m.notice, droppedSkip) {
				t.Errorf("the question %q, the notice %q", question, r.m.notice)
			}
		})
	}
}
