package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

type openQuestion struct {
	name       string
	takesPaste bool
	overlay    oneOverlayKind
	open       func(t *testing.T) (*Model, func() bool)
	single     *tea.KeyMsg
	noSingle   bool
}

func foldQuestion(key string, merged, session, tmux bool) func(t *testing.T) (*Model, func() bool) {
	return func(t *testing.T) (*Model, func() bool) {
		setClaudeAvailable(t, false)
		s := newFoldScene(t, merged, session, tmux)
		s.m.View()
		s.key(key)
		s.m.View()
		if !s.m.tv.AgentFoldOpen() {
			t.Fatalf("%s opened no pane: notice %q", key, s.m.notice)
		}
		hint := s.m.tv.ConfirmHint()
		return s.m, func() bool { return s.m.tv.AgentFoldOpen() && s.m.tv.ConfirmHint() == hint }
	}
}

var openQuestions = []openQuestion{
	{name: "delete the agent", open: func(t *testing.T) (*Model, func() bool) {
		s := newFoldScene(t, false, false, true)
		s.m.View()
		s.key("d")
		s.m.View()
		return s.m, func() bool { return s.m.tv.StopPending() && !s.child.EndedByYou }
	}},
	{name: "fold", open: foldQuestion("u", false, true, false)},
	{name: "ship", open: foldQuestion("P", false, false, false)},
	{name: "pause one agent", open: foldQuestion("w", false, false, true)},
	{name: ":close one agent", open: func(t *testing.T) (*Model, func() bool) {
		r := newCloseEnv(t)
		selectAgent(t, r.m, "spec")
		colon(r.m, "close")
		r.m.View()
		return r.m, func() bool { return r.m.closing.phase == closeConfirm }
	}},
	{name: "message to a project's agents", open: func(t *testing.T) (*Model, func() bool) {
		e := newProjectReplyEnv(t)
		e.askProject(t, "hello")
		return e.m, func() bool { return e.m.agents.ProjectAskOn() }
	}},
	{name: ":close a project", overlay: ovCloseAll, open: func(t *testing.T) (*Model, func() bool) {
		r := newCloseEnv(t)
		r.m.agents.PointAgentsAt("head:" + r.a.ID)
		colon(r.m, "close")
		r.m.View()
		return r.m, func() bool {
			return r.m.one.overlay == ovCloseAll && r.m.closeAll != nil && r.m.closeAll.confirm && !r.m.closeAll.claiming
		}
	}},
	{name: "pause a project", overlay: ovPauseAll, open: func(t *testing.T) (*Model, func() bool) {
		p := newPauseEnv(t)
		p.onHeading()
		p.m.View()
		return p.m, func() bool { return p.m.one.overlay == ovPauseAll && len(p.paused) == 0 }
	}},
	{name: "the person's own command", open: func(t *testing.T) (*Model, func() bool) {
		e := newHomeEnv(t, true, keys.DefaultSettings())
		writeCommands(t, e.m, `{"version": 1, "commands": [{"name": "sure", "run": "touch made", "confirm": true, "needs_agent": false}]}`)
		command(e.m, "project "+e.b.Name)
		command(e.m, "sure")
		e.m.View()
		return e.m, func() bool { return e.m.line.ask != nil }
	}},
	{name: "delete an identity", overlay: ovIdentities, open: func(t *testing.T) (*Model, func() bool) {
		e := rolesEnv(t)
		send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
		selectRole(t, e.m, "Fold")
		press(e.m, "d")
		e.m.View()
		return e.m, func() bool { return strings.Contains(pageText(e.m), "Delete the identity Fold? y/n") }
	}},
	{name: "remove a project", open: func(t *testing.T) (*Model, func() bool) {
		env := newProjectEnv(t)
		openSwitcherOn(t, env.m, env.b.ID)
		press(env.m, "d")
		env.m.View()
		return env.m, func() bool { return env.m.switcher != nil && env.m.switcher.mode == ui.SwitchConfirm }
	}},
	{name: "post a review", open: func(t *testing.T) (*Model, func() bool) {
		e := newReviewEnv(t)
		t.Setenv("FAKE_GH_VIEW", `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
		e.openPicker(t)
		e.runReview(t, "Quick")
		feed(e.m, pressCmd(e.m, "p"))
		e.m.View()
		return e.m, func() bool { return e.m.review != nil && e.m.review.Asking == 7 && e.m.review.Phase == review.Shown }
	}},
	{name: "answer all", open: func(t *testing.T) (*Model, func() bool) {
		e := newAllEnv(t)
		e.answerOne(t)
		e.m.View()
		before := len(e.sent(t))
		return e.m, func() bool { return e.m.agents.AnswerAllOn() && len(e.sent(t)) == before }
	}},
	{name: "sweep", overlay: ovSweep, open: func(t *testing.T) (*Model, func() bool) {
		m := sweepScene(t).m
		colon(m, "sweep")
		m.handleSweep(sweepMsg{kind: sweepListDone, items: []tmuxdesk.SweepItem{{Name: "stranger", ID: "$9", Kind: tmuxdesk.SweepShell, Print: "x"}}})
		m.View()
		return m, func() bool {
			return m.one.overlay == ovSweep && !m.sweep.busy && !strings.Contains(m.notice, "stranger")
		}
	}},
	{name: "autopilot", overlay: ovAutopilot, open: func(t *testing.T) (*Model, func() bool) {
		m := sweepScene(t).m
		st := pendingRun(m)
		m.autopilot.pending = &st
		m.openOverlay(ovAutopilot)
		m.View()
		return m, func() bool {
			return m.one.overlay == ovAutopilot && m.autopilot.pending != nil && !strings.Contains(m.notice, "did not start")
		}
	}},
	{name: "approve a request", overlay: ovRequest, open: func(t *testing.T) (*Model, func() bool) {
		sc := requestScene(t)
		r := askFor(t, sc, "lit", sc.m.oneNow())
		openOn(sc.m, "request:"+r.ID)
		return sc.m, func() bool {
			got, _, _ := sc.m.ws.ReadRequest(r.ID)
			return got.State == r.State && !strings.Contains(sc.m.notice, "Started") && len(sc.tmuxCallsNamed(t, "new-session")) == 0
		}
	}},
	{name: ":close on another computer's agent", open: func(t *testing.T) (*Model, func() bool) {
		g := newGuardScene(t, false)
		stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
			return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "closing alpha"}, nil
		})
		g.pressOn(t, alphaRow, typed("close")...)
		g.m.View()
		return g.m, func() bool { return g.m.remote.mode == remoteClose && len(stub.sent()) == 0 }
	}},
}

var enterAlone = tea.KeyMsg{Type: tea.KeyEnter}

func init() {
	openQuestions = append(openQuestions,
		openQuestion{name: "the OpenCode start's name", takesPaste: true, single: &enterAlone, open: func(t *testing.T) (*Model, func() bool) {
			e, now := ocNameQuestion(t, 80, 24)
			e.m.agents.Inner().Prompt.Input.SetValue("oc")
			*now = now.Add(common.BurstGap)
			e.m.View()
			return e.m, func() bool {
				return e.m.agents.Inner().Prompt.Stage == agentsview.StageAgentName && len(e.tmuxCallsNamed(t, "new-session")) == 0
			}
		}},
		openQuestion{name: "the : line on the review's post question", takesPaste: true, noSingle: true, open: func(t *testing.T) (*Model, func() bool) {
			e := newReviewEnv(t)
			t.Setenv("FAKE_GH_VIEW", `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
			e.openPicker(t)
			e.runReview(t, "Quick")
			feed(e.m, pressCmd(e.m, "p"))
			pressK(e.m, ":")
			e.m.View()
			calls := len(e.ghCalls(t))
			return e.m, func() bool {
				return e.m.review != nil && e.m.review.Asking == 7 && len(e.ghCalls(t)) == calls
			}
		}},
	)
}

var noQuestionOverlays = map[oneOverlayKind]bool{
	ovSettings: true, ovUsage: true, ovBrief: true, ovTeam: true, ovHome: true, ovGuide: true, ovMachines: true, ovPipeline: true, ovSearch: true,
}

func TestEveryOverlayIsInTheQuestionWalk(t *testing.T) {
	walked := map[oneOverlayKind]bool{}
	for _, q := range openQuestions {
		walked[q.overlay] = true
	}
	for o := ovNone + 1; o.name() != ""; o++ {
		if !walked[o] && !noQuestionOverlays[o] {
			t.Errorf("the overlay %q is in neither the question walk nor the list of overlays without a question", o.name())
		}
	}
}

var walkReads = map[string][]tea.KeyMsg{
	"y Enter":   {keyMsg("y"), enterAlone},
	"Enter y":   {enterAlone, keyMsg("y")},
	"y y":       {keyMsg("y"), keyMsg("y")},
	"yy":        {burst("yy")},
	"y Enter y": {keyMsg("y"), enterAlone, keyMsg("y")},
	"y Tab":     {keyMsg("y"), keyMsg("tab")},
	"y Esc":     {keyMsg("y"), keyMsg("esc")},
	"Tab y":     {keyMsg("tab"), keyMsg("y")},
	"Esc y":     {keyMsg("esc"), keyMsg("y")},
	"yes":       {burst("yes")},
	"n Tab":     {keyMsg("n"), keyMsg("tab")},
	"Tab n":     {keyMsg("tab"), keyMsg("n")},
	"n Enter":   {keyMsg("n"), enterAlone},
	"Enter n":   {enterAlone, keyMsg("n")},
	"n Esc":     {keyMsg("n"), keyMsg("esc")},
	"Esc n":     {keyMsg("esc"), keyMsg("n")},
	"y n":       {keyMsg("y"), keyMsg("n")},
	"n y":       {keyMsg("n"), keyMsg("y")},
}

func walkClock(m *Model) func(time.Duration) {
	at := m.oneNow().Add(time.Second)
	m.one.now = func() time.Time { return at }
	m.gateTrack(false)
	m.View()
	return func(d time.Duration) { at = at.Add(d) }
}

func runReadsApart(m *Model, reads [][]tea.KeyMsg, move func(time.Duration), gap time.Duration) {
	for i, read := range reads {
		if i > 0 {
			move(gap)
		}
		for _, k := range read {
			_, c := m.Update(k)
			m.View()
			for _, next := range feedNoFlush(m, c) {
				feedNoFlush(m, next)
			}
		}
	}
	if m.burstGroup.on {
		_, c := m.Update(burstFlushMsg{seq: m.burstGroup.seq})
		for _, next := range feed(m, c) {
			feed(m, next)
		}
	}
}

func feedNoFlush(m *Model, cmd tea.Cmd) []tea.Cmd {
	var next []tea.Cmd
	for _, msg := range messages(cmd) {
		if _, ok := msg.(burstFlushMsg); ok {
			continue
		}
		_, c := m.Update(msg)
		next = append(next, c)
	}
	return next
}

var twoReadPairs = map[string]bool{"y Tab": true, "Tab y": true, "y Enter": true, "Esc y": true, "n Tab": true, "y y": true}

func walkReset(m *Model) {
	m.burstGroup = burstGroupState{seq: m.burstGroup.seq}
	m.pasteEsc = pasteEscState{}
}

func TestKeysThatArriveTogetherNeverAnswerAQuestion(t *testing.T) {
	names := make([]string, 0, len(walkReads))
	for name := range walkReads {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, q := range openQuestions {
		t.Run(q.name, func(t *testing.T) {
			m, asking := q.open(t)
			if !asking() {
				t.Fatalf("the question is not open: notice %q", m.notice)
			}
			m.letterHold = true
			move := walkClock(m)
			if !q.takesPaste {
				move(time.Second)
				send(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true})
				m.View()
				if !asking() || m.notice != pasteQuestionNote {
					t.Fatalf("a pasted y: asking %v, notice %q, want %q", asking(), m.notice, pasteQuestionNote)
				}
			}
			for _, name := range names {
				read := walkReads[name]
				walkReset(m)
				move(time.Second)
				runReads(m, [][]tea.KeyMsg{read})
				m.View()
				if !asking() {
					t.Fatalf("%s in one read answered it: notice %q", name, m.notice)
				}
				if !twoReadPairs[name] {
					continue
				}
				walkReset(m)
				move(time.Second)
				runReadsApart(m, [][]tea.KeyMsg{read[:1], read[1:]}, move, 5*time.Millisecond)
				m.View()
				if !asking() {
					t.Fatalf("%s across two reads a few ms apart answered it: notice %q", name, m.notice)
				}
			}
			if q.noSingle {
				return
			}
			walkReset(m)
			move(time.Second)
			single := keyMsg("y")
			if q.single != nil {
				single = *q.single
			}
			runReads(m, [][]tea.KeyMsg{{single}})
			if m.lineHeld.on {
				m.Update(lineHeldFlushMsg{seq: m.lineHeld.seq})
			}
			m.View()
			if asking() {
				t.Errorf("after every refused read, a single key alone did not answer it: notice %q", m.notice)
			}
		})
	}
}

type keyOpened struct {
	name   string
	pre    func(t *testing.T) (*Model, func() bool)
	opener tea.KeyMsg
	undo   *tea.KeyMsg
}

var upAlone = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")}

func foldPre(merged, session, tmux bool) func(t *testing.T) (*Model, func() bool) {
	return func(t *testing.T) (*Model, func() bool) {
		setClaudeAvailable(t, false)
		s := newFoldScene(t, merged, session, tmux)
		s.m.View()
		return s.m, func() bool { return s.m.tv.ConfirmOpen() }
	}
}

var openedByAKey = []keyOpened{
	{name: "delete the agent", opener: keyMsg("d"), pre: func(t *testing.T) (*Model, func() bool) {
		s := newFoldScene(t, false, false, true)
		s.m.View()
		return s.m, func() bool { return s.m.tv.StopPending() && !s.child.EndedByYou }
	}},
	{name: "fold", opener: keyMsg("u"), pre: foldPre(false, true, false)},
	{name: "ship", opener: keyMsg("P"), pre: foldPre(false, false, false)},
	{name: "pause one agent", opener: keyMsg("w"), pre: foldPre(false, false, true)},
	{name: "the notes' drop question", opener: keyMsg("ctrl+x"), pre: func(t *testing.T) (*Model, func() bool) {
		e := newDiffEnv(t)
		notesOnTwoPlaces(t, e)
		e.m.View()
		return e.m, func() bool { return e.m.agents.QuestionOpen() && e.m.agents.NotesTakeKeys() }
	}},
	{name: "Restore", opener: keyMsg("R"), pre: func(t *testing.T) (*Model, func() bool) {
		m, n := restoreScene(t)
		return m, func() bool { return m.tv.RestorePending() && n.StoppedByRestart }
	}},
	{name: "a request one row down in the inbox", opener: keyMsg("j"), undo: &upAlone, pre: func(t *testing.T) (*Model, func() bool) {
		sc := requestScene(t)
		r := askFor(t, sc, "lit", sc.m.oneNow())
		openOn(sc.m, "request:"+r.ID)
		items := sc.m.inboxItems()
		for i, it := range items {
			if it.ID == "request:"+r.ID && i > 0 {
				sc.m.inbox.Point(items[i-1].ID)
			}
		}
		sc.m.View()
		if sc.m.inboxAnswersOnRow() {
			t.Fatalf("no row above the request: %v", items)
		}
		return sc.m, func() bool {
			got, _, _ := sc.m.ws.ReadRequest(r.ID)
			return sc.m.inboxAnswersOnRow() && got.State == r.State && !strings.Contains(sc.m.notice, "Started") && len(sc.tmuxCallsNamed(t, "new-session")) == 0
		}
	}},
}

func TestAnAnswerRightBehindTheKeyThatOpenedTheQuestionIsRefused(t *testing.T) {
	names := []string{"y", "Tab y", "Esc y", "y Tab", "y Enter", "n Tab"}
	reads := map[string][]tea.KeyMsg{"y": {keyMsg("y")}}
	for _, name := range names[1:] {
		reads[name] = walkReads[name]
	}
	for _, q := range openedByAKey {
		t.Run(q.name, func(t *testing.T) {
			m, asking := q.pre(t)
			m.letterHold = true
			move := walkClock(m)
			undo := tea.KeyMsg{Type: tea.KeyEsc}
			if q.undo != nil {
				undo = *q.undo
			}
			for _, name := range names {
				for _, split := range []string{"one read", "two reads"} {
					walkReset(m)
					move(time.Second)
					if split == "one read" {
						runReads(m, [][]tea.KeyMsg{append([]tea.KeyMsg{q.opener}, reads[name]...)})
					} else {
						runReadsApart(m, [][]tea.KeyMsg{{q.opener}, reads[name]}, move, 5*time.Millisecond)
					}
					m.View()
					if !asking() {
						t.Fatalf("%s, then %s (%s) answered it or never asked: notice %q", q.opener, name, split, m.notice)
					}
					walkReset(m)
					move(time.Second)
					runReads(m, [][]tea.KeyMsg{{undo}})
					m.View()
					if asking() {
						t.Fatalf("%s by itself did not put the question away: notice %q", undo, m.notice)
					}
				}
			}
			walkReset(m)
			move(time.Second)
			runReads(m, [][]tea.KeyMsg{{q.opener}})
			move(time.Second)
			m.View()
			move(time.Second)
			if !asking() {
				t.Fatalf("%s asked nothing: notice %q", q.opener, m.notice)
			}
			runReads(m, [][]tea.KeyMsg{{keyMsg("y")}})
			m.View()
			if asking() {
				t.Errorf("y by itself did not answer it: notice %q", m.notice)
			}
		})
	}
}

func TestAColonRightBehindTheAnswerOpensTheLine(t *testing.T) {
	m, asking := foldQuestion("w", false, false, true)(t)
	m.letterHold = true
	walkClock(m)(time.Second)
	runReads(m, [][]tea.KeyMsg{{keyMsg("y"), keyMsg(":")}})
	m.View()
	if asking() || !m.line.open() || m.line.text != "" {
		t.Errorf("y then : in one read: asking %v, line %v %q, notice %q", asking(), m.line.open(), m.line.text, m.notice)
	}

	m, asking = foldQuestion("w", false, false, true)(t)
	m.letterHold = true
	walkClock(m)(time.Second)
	runReads(m, [][]tea.KeyMsg{{keyMsg("y"), keyMsg(":"), burst("guide"), {Type: tea.KeyEnter}}})
	m.View()
	if asking() || !m.line.open() || m.line.text != "guide" {
		t.Errorf("y : guide Enter in one read: asking %v, line %v %q, notice %q", asking(), m.line.open(), m.line.text, m.notice)
	}
	m.pasteEsc.last = time.Time{}
	upd(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.lineHeld.on {
		m.Update(lineHeldFlushMsg{seq: m.lineHeld.seq})
	}
	if m.line.open() || m.one.overlay != ovGuide {
		t.Errorf("a lone Enter afterwards did not run the line %q: notice %q", m.line.text, m.notice)
	}
}

func TestEnterThenALetterOnTheListIsRefusedWhole(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	s.m.letterHold = true
	s.m.View()
	before := where(s.m)
	runReads(s.m, [][]tea.KeyMsg{{{Type: tea.KeyEnter}, keyMsg("d")}})
	s.m.View()
	if s.m.tv.StopPending() || where(s.m) != before || !strings.Contains(s.m.notice, "none was taken") {
		t.Errorf("Enter d in one read: delete asked %v, %s (was %s), notice %q", s.m.tv.StopPending(), where(s.m), before, s.m.notice)
	}
}

func restoreQuestion(t *testing.T) (*Model, func() bool) {
	m, n := restoreScene(t)
	press(m, "R")
	m.View()
	if !m.tv.RestorePending() {
		t.Fatalf("R did not ask; notice %q", m.notice)
	}
	return m, func() bool { return m.tv.RestorePending() && n.StoppedByRestart }
}

func restoreScene(t *testing.T) (*Model, *tree.Node) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	n, err := m.tree.AddAgentNode(tree.RootID, "bright-moss", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime = "term-a", true, tree.RuntimeClaude
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "bright-moss", "%1", 100
	n.ResumeID, n.ClaudeCwd, n.StoppedByRestart = "conv-a", t.TempDir(), true
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin = "sh", "sh"
	m.agents.EnableDesk(d)
	m.userHome = t.TempDir()
	real, err := filepath.EvalSymlinks(n.ClaudeCwd)
	if err != nil {
		t.Fatal(err)
	}
	transcripts := filepath.Join(m.userHome, ".claude", "projects", crew.Slug(real))
	if err := os.MkdirAll(transcripts, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(transcripts, "conv-a.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == os.Getpid() {
			return "Sat Nov 14 09:00:00 2026", nil
		}
		return "", errors.New("not running")
	}, nil)
	m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		return tmuxdesk.Started{Name: o.Name, Pane: "%9", PID: 9}, true, nil
	})
	screenOf(m)
	return m, n
}

const walkMCPList = `{"version": 1, "servers": {
  "gh": {"all": true, "server": {"command": "gh-mcp"}},
  "dark": {"all": true, "off": true, "server": {"command": "dark-mcp"}}}}`

func mcpQuestion(prefix, key string) func(t *testing.T) (*Model, func() bool) {
	return func(t *testing.T) (*Model, func() bool) {
		now := time.Now()
		was := settingsview.MCPNow
		t.Cleanup(func() { settingsview.MCPNow = was })
		settingsview.MCPNow = func() time.Time { return now }
		e := settingsEnv(t)
		m := e.m
		if err := os.WriteFile(m.ws.MCPPath(), []byte(walkMCPList), 0o600); err != nil {
			t.Fatal(err)
		}
		goTab(t, m, settingsview.TabMCP)
		settle := func() {
			for i := 0; i < 5; i++ {
				cmd := m.codexCheckCmd()
				if cmd == nil {
					return
				}
				feed(m, cmd)
			}
		}
		settle()
		t.Cleanup(settle)
		m.View()
		before := m.ws.LoadMCP()
		found := false
		for i := 0; i < 20 && !found; i++ {
			*m.keys.TabCursor(settingsview.TabMCP) = i
			m.View()
			for _, k := range strings.Split(key, " ") {
				now = now.Add(time.Second)
				_, cmd := m.Update(keyMsg(k))
				feed(m, cmd)
				m.View()
			}
			found = m.keys.QuestionOpen() && strings.Contains(pageText(m), prefix)
			if !found && m.keys.CapturesKeys() {
				pressK(m, "esc")
				m.View()
			}
		}
		if !found || !reflect.DeepEqual(m.ws.LoadMCP(), before) {
			t.Fatalf("%s opened no question naming %q: notice %q\n%s", key, prefix, m.notice, pageText(m))
		}
		now = now.Add(time.Second)
		m.View()
		return m, func() bool {
			return m.keys.QuestionOpen() && reflect.DeepEqual(m.ws.LoadMCP(), before)
		}
	}
}

func init() {
	openQuestions = append(openQuestions,
		openQuestion{name: "Restore", open: restoreQuestion},
		openQuestion{name: "the notes' drop question", open: func(t *testing.T) (*Model, func() bool) {
			e := newDiffEnv(t)
			notesOnTwoPlaces(t, e)
			e.m.letterHold = true
			e.pressDrawn("ctrl+x")
			if !e.m.agents.QuestionOpen() || !e.m.agents.NotesTakeKeys() {
				t.Fatalf("Ctrl+X did not ask: notice %q", e.m.notice)
			}
			return e.m, func() bool { return e.m.agents.QuestionOpen() && e.m.agents.NotesTakeKeys() }
		}},
		openQuestion{name: "MCP: remove a server", open: mcpQuestion("Remove gh", "d")},
		openQuestion{name: "MCP: turn a server on", open: mcpQuestion("Turn dark on", "enter")},
		openQuestion{name: "quit with diff notes not sent", open: func(t *testing.T) (*Model, func() bool) {
			e := newDiffEnv(t)
			notesOnTwoPlaces(t, e)
			e.pressDrawn("esc")
			e.m.View()
			e.m.Update(keyMsg("q"))
			e.m.View()
			if !e.m.quitAsk {
				t.Fatalf("q asked nothing: notice %q", e.m.notice)
			}
			return e.m, func() bool { return e.m.quitAsk }
		}},
	)
}

func TestAColonWithAQuestionOpenOpensTheLineAndEscGoesBackToIt(t *testing.T) {
	for _, q := range openQuestions {
		if q.takesPaste {
			continue
		}
		t.Run(q.name, func(t *testing.T) {
			m, asking := q.open(t)
			m.letterHold = true
			move := walkClock(m)
			for _, typed := range []string{":", "q", "u", "i", "t"} {
				move(time.Second)
				runReads(m, [][]tea.KeyMsg{{keyMsg(typed)}})
				m.View()
				walkReset(m)
			}
			if m.line.kind != common.LineCommand || m.line.ask != nil || m.line.text != "quit" {
				t.Fatalf(":quit typed with the question open: line %v, text %q, notice %q", m.line.kind, m.line.text, m.notice)
			}
			move(time.Second)
			runReads(m, [][]tea.KeyMsg{{{Type: tea.KeyEsc}}})
			m.View()
			if !asking() {
				t.Fatalf("Esc on the line did not go back to the question: notice %q", m.notice)
			}
			if m.line.open() && m.line.ask == nil {
				t.Errorf("Esc left the line open: text %q", m.line.text)
			}
			for _, k := range []tea.KeyMsg{keyMsg(":"), {Type: tea.KeyEnter}} {
				move(time.Second)
				runReads(m, [][]tea.KeyMsg{{k}})
				m.View()
				walkReset(m)
			}
			if !asking() || m.line.open() && m.line.ask == nil {
				t.Errorf("an empty Enter on the line did not go back to the question: line %v, notice %q", m.line.open(), m.notice)
			}
		})
	}
}

func TestAnAnswerAndAColonInOneReadAreRefusedOutLoud(t *testing.T) {
	for _, q := range openQuestions {
		if q.takesPaste {
			continue
		}
		t.Run(q.name, func(t *testing.T) {
			m, asking := q.open(t)
			m.letterHold = true
			move := walkClock(m)
			move(time.Second)
			lineBefore := m.line.open()
			runReads(m, [][]tea.KeyMsg{{burst("y:")}})
			v := m.View()
			if !asking() || m.line.open() != lineBefore {
				t.Fatalf("y and : in one read: asking %v, line open %v, notice %q", asking(), m.line.open(), m.notice)
			}
			if !strings.Contains(v, "none was taken") {
				t.Errorf("y and : in one read were refused without a word on screen: notice %q", m.notice)
			}
		})
	}
}

func TestHoldingJOnAFoldQuestionAnswersNothing(t *testing.T) {
	for _, gap := range []time.Duration{30 * time.Millisecond, 15 * time.Millisecond} {
		t.Run(gap.String(), func(t *testing.T) {
			m, asking := foldQuestion("u", false, false, true)(t)
			m.letterHold = true
			move := walkClock(m)
			move(time.Second)
			start := m.cursorNode().ID
			for i := 0; i < 6; i++ {
				runReadsApart(m, [][]tea.KeyMsg{{keyMsg("j")}}, move, gap)
				move(gap)
				m.View()
			}
			if !asking() || m.cursorNode().ID != start {
				t.Fatalf("j held at %v: asking %v, cursor %s (was %s), notice %q", gap, asking(), m.cursorNode().ID, start, m.notice)
			}
			if gap < burstGap && m.notice != answerAloneNote {
				t.Errorf("j held at %v: notice %q, want %q", gap, m.notice, answerAloneNote)
			}
			if gap >= burstGap && m.notice != "" {
				t.Errorf("j held at %v: notice %q, want none", gap, m.notice)
			}
		})
	}
}
