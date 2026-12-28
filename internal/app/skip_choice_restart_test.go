package app

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

type skipRecord struct {
	name           string
	chosen         bool
	role, identity string
	keeps          bool
}

var skipRecords = []skipRecord{
	{"picked with Tab", true, "One", "permission: auto\n", true},
	{"old, its identity names a mode now", false, "One", "permission: auto\n", false},
	{"old, its identity names a mode and skip", false, "One", "permission: auto\nskip_permissions: true\n", false},
	{"old, its identity names skip alone", false, "One", "skip_permissions: true\n", true},
	{"old, its identity names neither", false, "One", "", true},
	{"old, with no identity", false, "", "", true},
}

func (r *cutRig) recordOf(c skipRecord) {
	r.t.Helper()
	if r.k.IsOpenCode() {
		db, err := os.ReadFile("../tokens/testdata/opencode_resumed.db")
		if err != nil {
			r.t.Fatal(err)
		}
		r.put(tokens.OpenCodeDB(r.userHome), string(db))
	}
	r.put(filepath.Join(r.ws.Home(), "roles", "one.md"), "---\nname: One\nkind: agent\nbackend: any\n"+c.identity+"---\nYou help.\n")
	n := agentNamed(r.m.tree, "keen")
	n.AgentRole, n.SkipPermissions, n.SkipChosen, n.BaseBranch = c.role, r.k.Launch().SkipFlag != "", c.chosen, "main"
	r.m.persist()
	r.desk.OpenCodeConfigDir = filepath.Join(r.ws.Home(), "opencode")
	r.reopen()
	r.polls(2)
}

func (r *cutRig) showsIdle() {
	r.t.Helper()
	for _, p := range waitingPrograms(r.t) {
		if p.id != r.k.ID || p.resting == "" {
			continue
		}
		r.tmux("resize-window", "-t", "=keen:", "-x", "160", "-y", "50")
		tty, err := os.OpenFile(r.tmux("display-message", "-p", "-t", r.pane(), "#{pane_tty}"), os.O_WRONLY|syscall.O_NOCTTY, 0)
		if err != nil {
			r.t.Fatal(err)
		}
		defer tty.Close()
		if _, err := tty.WriteString("\x1b[2J\x1b[H" + strings.ReplaceAll(strings.TrimRight(p.resting, "\n"), "\n", "\r\n")); err != nil {
			r.t.Fatal(err)
		}
		if r.k.IsOpenCode() {
			r.tmux("select-pane", "-t", r.pane(), "-T", "OpenCode")
		}
		time.Sleep(200 * time.Millisecond)
	}
	r.polls(3)
}

func (r *cutRig) settles(cmd tea.Cmd) {
	(&foundRig{claudeEnv: r.claudeEnv, t: r.t}).settle(cmd)
}

func (r *cutRig) pointed() {
	r.t.Helper()
	row, ok := rowNamed(r.m, "keen")
	if !ok {
		r.t.Fatalf("no row of keen: %v", rowNames(r.m))
	}
	r.m.agents.SetCursorKey(row.Key)
	r.m.View()
}

func (r *cutRig) startedAs(what string, c skipRecord, said string) {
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
	l := r.k.Launch()
	hasSkip := l.SkipFlag != ""
	if got := hasSkip && slices.Contains(words, l.SkipFlag); got != (hasSkip && c.keeps) {
		r.t.Errorf("%s: started with skip %v: %q", what, got, words)
	}
	at := slices.Index(words, "--permission-mode")
	if inMode := at >= 0 && words[at+1] == "auto"; inMode != (r.k.Has(programs.PermissionModes) && !c.keeps) {
		r.t.Errorf("%s: started in its identity's mode %v: %q", what, inMode, words)
	}
	tells := strings.Contains(said, "without skip: its One identity names auto mode now") || strings.Contains(said, "without skip, because the identity names a mode now: keen (One, auto)")
	if tells != (hasSkip && !c.keeps) {
		r.t.Errorf("%s: says %q", what, said)
	}
	r.polls(3)
	n := r.oneOf(what)
	if n.SkipPermissions != (hasSkip && c.keeps) || n.SkipChosen != (hasSkip && c.chosen) {
		r.t.Errorf("%s: its record says skip %v, chosen %v", what, n.SkipPermissions, n.SkipChosen)
	}
	if mode := map[bool]string{true: "auto"}[r.k.Has(programs.PermissionModes) && !c.keeps]; n.AgentPermission != mode {
		r.t.Errorf("%s: its record says mode %q, want %q", what, n.AgentPermission, mode)
	}
}

func (r *cutRig) restarts(what string) string {
	r.t.Helper()
	r.showsIdle()
	colon(r.m, "restart keen")
	if !r.m.tv.ConfirmOpen() {
		r.t.Fatalf("%s: :restart asked nothing: %q", what, r.m.notice)
	}
	r.settles(pressCmd(r.m, "y"))
	return r.m.notice
}

func (r *cutRig) pressesW() string {
	r.t.Helper()
	r.pointed()
	r.settles(pressCmd(r.m, "w"))
	return r.m.notice
}

func (r *cutRig) runsWithSkipOn(c skipRecord) {
	r.t.Helper()
	picked := c
	picked.chosen = true
	r.recordOf(picked)
	r.pressesW()
	r.polls(3)
	r.oneOf("w")
	agentNamed(r.m.tree, "keen").SkipChosen = c.chosen
	r.m.persist()
}

func TestSkipComesBackOnlyWhenThePersonChoseItOrTheIdentityNamesNoMode(t *testing.T) {
	was := agentops.ProcessGone
	agentops.ProcessGone = claudecode.PIDGone
	t.Cleanup(func() { agentops.ProcessGone = was })
	for _, c := range skipRecords {
		t.Run(c.name+"/w", func(t *testing.T) {
			eachCutProgram(t, func(t *testing.T, r *cutRig) {
				r.recordOf(c)
				r.startedAs("w", c, r.pressesW())
				if again := r.restarts("again"); strings.Contains(again, "without skip") {
					t.Errorf("said a second time: %q", again)
				}
			})
		})
		t.Run(c.name+"/R", func(t *testing.T) {
			eachCutProgram(t, func(t *testing.T, r *cutRig) {
				r.runsWithSkipOn(c)
				r.tmux("kill-session", "-t", "=keen")
				time.Sleep(300 * time.Millisecond)
				r.reopen()
				r.polls(4)
				r.asksToRestore("R")
				r.m.View()
				r.settles(pressCmd(r.m, "y"))
				r.startedAs("R", c, r.m.notice)
			})
		})
		t.Run(c.name+"/restart", func(t *testing.T) {
			eachCutProgram(t, func(t *testing.T, r *cutRig) {
				r.runsWithSkipOn(c)
				r.startedAs(":restart", c, r.restarts(":restart"))
			})
		})
	}
}
