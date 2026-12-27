package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

type readPage struct {
	name  string
	holds keyHolder
	open  func(t *testing.T, m *Model)
}

func pageOf(ov oneOverlayKind, h keyHolder) readPage {
	return readPage{ov.name(), h, func(t *testing.T, m *Model) { feed(m, m.openOverlay(ov)) }}
}

var readPages = []readPage{
	{"the key list", holdHelp, func(t *testing.T, m *Model) { press(m, "?") }},
	{"machines", holdMachines, func(t *testing.T, m *Model) {
		fleet := machines.NewFleet(machines.Config{SSH: "/usr/bin/false"})
		t.Cleanup(fleet.Stop)
		m.EnableMachines(fleet)
		m.openOverlay(ovMachines)
	}},
	{"the finished list of the pipeline", holdPipelineDone, func(t *testing.T, m *Model) {
		feed(m, m.openOverlay(ovPipeline))
		m.View()
		press(m, "d")
	}},
	{"search results", holdSearch, func(t *testing.T, m *Model) {
		openSearch(t, m)
		typeWords(m, "lantern")
		settleSearch(t, m, pressCmd(m, "enter"))
	}},
	pageOf(ovHome, holdHome), pageOf(ovGuide, holdGuide), pageOf(ovUsage, holdUsage), pageOf(ovBrief, holdBrief), pageOf(ovTeam, holdTeam),
	pageOf(ovPipeline, holdPipeline), pageOf(ovSettings, holdSettings), pageOf(ovIdentities, holdIdentities),
}

type deskSight struct {
	overlay oneOverlayKind
	help    bool
	cursor  string
	rows    []string
	holders []keyHolder
	screen  string
}

func sightOf(m *Model) deskSight {
	row, _ := m.agents.CursorRow()
	said := m.notice
	m.notice = ""
	screen := oneScreenText(m)
	m.notice = said
	return deskSight{m.one.overlay, m.helpOpen, row.Key, rowNames(m), holdersOf(m), screen}
}

func (p readPage) opened(t *testing.T, m *Model) deskSight {
	t.Helper()
	m.openSettings(keys.DefaultSettings(), filepath.Join(t.TempDir(), "settings.json"))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.View()
	p.open(t, m)
	m.View()
	if !m.holds(p.holds) || !m.waitBusy() {
		t.Fatalf("%s is not open: %v, notice %q", p.name, holdersOf(m), m.notice)
	}
	return sightOf(m)
}

func (s deskSight) stays(t *testing.T, m *Model, when string, whole bool) {
	t.Helper()
	now := sightOf(m)
	if now.overlay != s.overlay || now.help != s.help || now.cursor != s.cursor || !slices.Equal(now.holders, s.holders) {
		t.Errorf("%s: page %q, help %v, cursor %q, open %v; before: page %q, help %v, cursor %q, open %v", when,
			now.overlay.name(), now.help, now.cursor, now.holders, s.overlay.name(), s.help, s.cursor, s.holders)
	}
	if whole && (now.screen != s.screen || !slices.Equal(now.rows, s.rows)) {
		t.Errorf("%s: the screen changed from\n%s\nto\n%s", when, s.screen, now.screen)
	}
}

func farStart(t *testing.T, m *Model, req machines.ActRequest) (tea.Cmd, func() (machines.ActResult, bool, bool)) {
	t.Helper()
	home, token := m.ws.Home(), remoteStartToken(9)
	if err := RequestRemoteStart(home, req, token, time.Now()); err != nil {
		t.Fatal(err)
	}
	cmd := m.remoteStartLook(time.Now())
	return cmd, func() (machines.ActResult, bool, bool) { return RemoteStartAnswer(home, token) }
}

func TestAStartFromAnotherComputerGoesOnBehindAPageThatIsOnlyRead(t *testing.T) {
	for _, p := range readPages {
		t.Run(p.name, func(t *testing.T) {
			e := newDeskEnv(t)
			twoProjects(t, e)
			before := p.opened(t, e.m)
			cmd, answer := farStart(t, e.m, machines.ActRequest{Act: machines.ActStart, ID: "head:" + e.b.ID})
			if res, final, ok := answer(); !ok || final || !res.Done {
				t.Fatalf("refused: %+v, final %v, answered %v", res, final, ok)
			}
			before.stays(t, e.m, "while it starts", true)
			e.m.Update(only[agentsview.AgentStartedMsg](t, cmd))
			if res, final, ok := answer(); !ok || !final || !res.Done || !strings.HasPrefix(res.Said, "started ") {
				t.Fatalf("the answer: %+v, final %v, answered %v", res, final, ok)
			}
			if calls := e.tmuxCallsNamed(t, "new-session"); len(calls) != 1 || !slices.Contains(calls[0], e.b.Path) {
				t.Fatalf("new-session calls = %v", calls)
			}
			before.stays(t, e.m, "once it started", false)
			if e.m.questionOpen() {
				t.Error("a question was left open")
			}
		})
	}
}

func TestAStartInAWorktreeFromAnotherComputerGoesOnBehindHome(t *testing.T) {
	for _, onBranch := range []bool{true, false} {
		e := newDeskEnv(t)
		twoProjects(t, e)
		gitRepoAt(t, e.b.Path)
		if !onBranch {
			diffGit(t, e.b.Path, "checkout", "-q", "--detach")
		}
		before := pageOf(ovHome, holdHome).opened(t, e.m)
		cmd, answer := farStart(t, e.m, machines.ActRequest{Act: machines.ActStart, ID: "head:" + e.b.ID})
		for round := 0; round < 3; round++ {
			cmd = tea.Batch(feed(e.m, cmd)...)
			if _, final, _ := answer(); final {
				break
			}
		}
		res, final, ok := answer()
		if !ok || !final || res.Done != onBranch {
			t.Errorf("on a branch %v: %+v, final %v, answered %v", onBranch, res, final, ok)
		}
		before.stays(t, e.m, "after the start in a worktree", false)
	}
}

func TestEveryProgramStartsFromAnotherComputerBehindHome(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			e := newDeskEnv(t)
			for _, name := range []string{"codex", "opencode", "grok", "agy", "muse"} {
				if err := os.WriteFile(filepath.Join(e.dir, name), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", e.dir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
			e.desk.CodexBin = filepath.Join(e.dir, "codex")
			twoProjects(t, e)
			before := pageOf(ovHome, holdHome).opened(t, e.m)
			fill, why := e.m.agents.RemoteStartChoices("head:" + e.b.ID)
			if why != "" {
				t.Fatal(why)
			}
			offered := fill(context.Background()).Programs
			at := slices.IndexFunc(offered, func(p machines.ActProgram) bool { return p.Name == k.Name })
			if at < 0 || offered[at].Refusal != "" {
				t.Fatalf("not offered: %+v", offered)
			}
			cmd, answer := farStart(t, e.m, machines.ActRequest{Act: machines.ActStart, ID: "head:" + e.b.ID, Program: offered[at].Word, Model: offered[at].Model, Effort: offered[at].Effort})
			for round := 0; round < 3; round++ {
				if _, final, _ := answer(); final {
					break
				}
				cmd = tea.Batch(feed(e.m, cmd)...)
			}
			if res, final, ok := answer(); !ok || !final || !res.Done {
				t.Errorf("%+v, final %v, answered %v", res, final, ok)
			}
			if calls := e.tmuxCallsNamed(t, "new-session"); len(calls) != 1 {
				t.Errorf("new-session calls = %v", calls)
			}
			before.stays(t, e.m, "after the start", false)
		})
	}
}

func TestACloseFromAnotherComputerGoesOnBehindAPageThatIsOnlyRead(t *testing.T) {
	for _, p := range readPages {
		t.Run(p.name, func(t *testing.T) {
			r := newCloseEnv(t)
			m := r.m
			key, pane := closeTarget(t, m, "spec")
			selectAgent(t, m, "solo")
			before := p.opened(t, m)
			if err := RequestRemoteClose(m.ws.Home(), pane, key, "t", time.Now()); err != nil {
				t.Fatal(err)
			}
			var typing tea.Cmd
			for _, c := range feed(m, m.remoteCloseLook(time.Now())) {
				typing = tea.Batch(typing, c)
			}
			said, done, ok := RemoteCloseAnswer(m.ws.Home(), pane, "t")
			if !ok || !done || !strings.HasPrefix(said, "closing spec") {
				t.Fatalf("the answer: %q, done %v, answered %v", said, done, ok)
			}
			before.stays(t, m, "while it types", true)
			closeStep(m, typing)
			if m.closing.phase != closeWaiting || m.closing.key != key {
				t.Fatalf("no close waits: phase %v, notice %q", m.closing.phase, m.notice)
			}
			r.set(t, "spec", "working")
			r.finish(t, "spec")
			if len(r.starts) != 1 || !strings.HasSuffix(r.starts[0], " spec") || m.closing.phase != closeNone {
				t.Fatalf("starts %q, phase %v, notice %q", r.starts, m.closing.phase, m.notice)
			}
			before.stays(t, m, "once it is closed", false)
		})
	}
}

func closeTarget(t *testing.T, m *Model, name string) (key, pane string) {
	t.Helper()
	for _, x := range m.agents.RestartRows() {
		if x.Name == name {
			return x.Key, x.Pane
		}
	}
	t.Fatalf("no row for %s", name)
	return "", ""
}

func TestACloseFromAnotherComputerLeavesAFoldedProjectFolded(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	key, pane := closeTarget(t, m, "spec")
	m.agents.PointAgentsAt("head:" + r.a.ID)
	m.agents.Fold("c")
	before := sightOf(m)
	if slices.ContainsFunc(m.agents.AgentRows(), func(x agentsview.Row) bool { return x.Key == key }) {
		t.Fatal("the project is not folded")
	}
	if err := RequestRemoteClose(m.ws.Home(), pane, key, "t", time.Now()); err != nil {
		t.Fatal(err)
	}
	feed(m, m.remoteCloseLook(time.Now()))
	if said, done, ok := RemoteCloseAnswer(m.ws.Home(), pane, "t"); !ok || !done {
		t.Fatalf("the answer: %q, done %v, answered %v", said, done, ok)
	}
	if now := sightOf(m); now.cursor != before.cursor || !slices.Equal(now.rows, before.rows) {
		t.Errorf("the list changed from %v on %q to %v on %q", before.rows, before.cursor, now.rows, now.cursor)
	}
}

func TestWhatStopsAnotherComputersStartAndCloseIsNamedAndTheRestIsNot(t *testing.T) {
	onlyRead := map[keyHolder]bool{}
	for _, p := range readPages {
		onlyRead[p.holds] = true
	}
	for _, s := range allKeyStates() {
		t.Run(s.name, func(t *testing.T) {
			m, is := s.open(t)
			m.View()
			h := stateHolders[s.name]
			free := h == holdNone || h == holdInbox || h.kind() == kindShown || h.kind() == kindWait || onlyRead[h]
			why := m.remoteHeldWhy()
			if free {
				if why != "" {
					t.Fatalf("%q stops it: %q", h, why)
				}
				return
			}
			if !strings.Contains(why, h.String()) || h.kind() == kindText != strings.Contains(why, "in the middle of typing") {
				t.Errorf("%q open, said %q", h, why)
			}
			_, answer := farStart(t, m, machines.ActRequest{Act: machines.ActStart, ID: "head:x"})
			if res, final, ok := answer(); !ok || !final || res.Done || res.Said != why {
				t.Errorf("a start: %+v, final %v, answered %v, want %q", res, final, ok, why)
			}
			if !is() {
				t.Error("the start closed it")
			}
			if m.closing.phase != closeNone || m.closeAll != nil {
				why = "a close is already under way there; try again once it is done"
			}
			m.remoteCloseRun(remoteCloseMsg{home: m.ws.Home(), req: remoteCloseRequest{At: time.Now(), Pane: "%9", ID: "x", Token: "t"}})
			if said, done, ok := RemoteCloseAnswer(m.ws.Home(), "%9", "t"); !ok || done || said != why {
				t.Errorf("a close: %q, done %v, answered %v, want %q", said, done, ok, why)
			}
			if !is() {
				t.Error("the close closed it")
			}
		})
	}
}

func TestACloseFromAnotherComputerIsRefusedByEachKindOfBox(t *testing.T) {
	for _, c := range []struct {
		name string
		open func(m *Model)
		want string
	}{
		{"a line", func(m *Model) { press(m, ":") }, "in the middle of typing something in Arbor (the : or / line)"},
		{"the search box", func(m *Model) { command(m, "search") }, "in the middle of typing something in Arbor (the search box)"},
		{"the start picker", func(m *Model) { press(m, "c") }, "Arbor there has the start picker open"},
		{"the project list", func(m *Model) { command(m, "project") }, "Arbor there has the project list open"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newCloseEnv(t)
			key, pane := closeTarget(t, r.m, "spec")
			c.open(r.m)
			before := sightOf(r.m)
			if err := RequestRemoteClose(r.m.ws.Home(), pane, key, "t", time.Now()); err != nil {
				t.Fatal(err)
			}
			feed(r.m, r.m.remoteCloseLook(time.Now()))
			said, done, ok := RemoteCloseAnswer(r.m.ws.Home(), pane, "t")
			if !ok || done || !strings.Contains(said, c.want) || r.m.closing.phase != closeNone {
				t.Errorf("the answer: %q, done %v, answered %v", said, done, ok)
			}
			before.stays(t, r.m, "after the refusal", true)
		})
	}
}
