package app

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func diaScene(t *testing.T, word string) *keyScene {
	t.Helper()
	sc := oneSceneKeys(t, 120, 34)
	m := sc.m
	lead := m.agents.Inner().Crews["ag000001"]
	lead.Workers = append([]crew.Worker(nil), lead.Workers...)
	lead.Workers[0].WorktreePath = t.TempDir()
	lead.Workers[0].WorktreeBranch = "arbor/first"
	lead.Workers[2].Report.At = m.oneNow().Add(-time.Minute)
	m.agents.Inner().Crews["ag000001"] = lead
	feed(m, command(m, word))
	pipeFakePRs(m, sc.a.ID)
	m.View()
	if m.one.overlay != ovPipeline {
		t.Fatalf(":%s did not open the page (notice %q)", word, m.notice)
	}
	return sc
}

func diaFind(t *testing.T, m *Model, match func(pipeline.Item, pipeline.Member) bool) (pipeline.Board, pipeline.Item, pipeline.Member) {
	t.Helper()
	boards, facts := m.pipelineBoards()
	for _, b := range boards {
		crew := pipeline.CrewOf(b, facts)
		for _, it := range b.Items() {
			if len(crew[it.ID]) == 0 && match(it, pipeline.Member{}) {
				return b, it, pipeline.Member{}
			}
			for _, c := range crew[it.ID] {
				if match(it, c) {
					return b, it, c
				}
			}
		}
	}
	t.Fatalf("nothing on the diagram matches")
	return pipeline.Board{}, pipeline.Item{}, pipeline.Member{}
}

func diaChoose(t *testing.T, m *Model, name string) pipeline.Member {
	t.Helper()
	boards, _ := m.pipelineBoards()
	for _, b := range boards {
		m.pipe.project = b.Project.ID
		team, _, _, _ := m.pipelineTeam()
		for _, n := range team.Nodes {
			if n.Agent() && n.Key != "" && (n.Name == name || n.Key == name) {
				m.pipe.box = n.ID
				m.View()
				return pipeline.Member{Agent: pipeline.Agent{Key: n.Key, LeadKey: n.LeadKey, Name: n.Name}}
			}
		}
	}
	t.Fatalf("no box for %q on the diagram", name)
	return pipeline.Member{}
}

func diaKey(m *Model, name string) {
	_, cmd := m.Update(keyMsg(name))
	feed(m, cmd)
}

var diaProjectName = regexp.MustCompile(`proj-[0-9]+`)

type diaOutcome struct {
	notice                                      string
	cursor                                      string
	reply, answerMode, answerWait, shown, asked bool
	remote                                      remoteMode
	tmux                                        string
}

func diaOutcomeOf(t *testing.T, sc *keyScene, before int) diaOutcome {
	t.Helper()
	m := sc.m
	row, _ := m.agents.CursorRow()
	return diaOutcome{
		notice: diaProjectName.ReplaceAllString(m.notice, "PROJECT"), cursor: row.Key,
		reply: m.agents.ReplyOpen(), answerMode: m.agents.AnswerModeOn(), answerWait: m.agents.AnswerWaiting(),
		shown: m.agents.IsShown(), asked: m.listQuestionOpen(), remote: m.remote.mode,
		tmux: fmt.Sprint(sc.tmuxCalls(t)[before:]),
	}
}

func diaOnTheList(t *testing.T, name string, act func(m *Model)) diaOutcome {
	t.Helper()
	sc := diaScene(t, "pipeline")
	m := sc.m
	c := diaChoose(t, m, name)
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Fatal("Esc did not close the page")
	}
	if !m.agents.PointAtPipelineAgent(c.Agent.Key, c.Agent.LeadKey) {
		t.Fatalf("%s is not on the list", name)
	}
	m.one.onPinned = false
	m.View()
	before := len(sc.tmuxCalls(t))
	act(m)
	m.View()
	return diaOutcomeOf(t, sc, before)
}

func diaOnThePage(t *testing.T, name string, act func(m *Model)) (diaOutcome, *Model) {
	t.Helper()
	sc := diaScene(t, "pipeline")
	m := sc.m
	diaChoose(t, m, name)
	before := len(sc.tmuxCalls(t))
	act(m)
	m.View()
	return diaOutcomeOf(t, sc, before), m
}

var diaHandedKeys = []string{"enter", "r", "A", "w", "D", "b", "u", "P", "m", "c", "a", "R"}

func TestPipelineListKeysActOnTheChosenAgentAsOnTheList(t *testing.T) {
	for _, name := range []string{"needy", "bg-one", "first"} {
		for _, key := range diaHandedKeys {
			k := key
			list := diaOnTheList(t, name, func(m *Model) { press(m, k) })
			got, m := diaOnThePage(t, name, func(m *Model) { press(m, k) })
			if got != list {
				t.Errorf("%s on %s:\n pipeline %+v\n list     %+v", key, name, got, list)
			}
			if m.one.overlay != ovPipeline {
				t.Errorf("%s on %s: the page closed (%q)", key, name, m.one.overlay.name())
			}
		}
	}
	for _, name := range []string{"needy", "bg-one"} {
		list := diaOnTheList(t, name, func(m *Model) { command(m, "close") })
		got, m := diaOnThePage(t, name, func(m *Model) { command(m, "close") })
		if got != list || m.one.overlay != ovPipeline {
			t.Errorf(":close on %s:\n pipeline %+v\n list     %+v", name, got, list)
		}
	}
	got, m := diaOnThePage(t, "first", func(m *Model) { command(m, "close") })
	if !strings.Contains(got.notice, "which this page hides") || m.one.overlay != ovPipeline {
		t.Errorf(":close on a worker the list keeps folded: %+v", got)
	}
}

func TestPipelineKeysOnWorkNobodyIsOnOnlySaySo(t *testing.T) {
	sc := diaScene(t, "pipeline")
	m := sc.m
	pipeSelect(t, m, "#9")
	tmux := len(sc.tmuxCalls(t))
	for _, key := range diaHandedKeys {
		m.notice = ""
		if cmd := pressCmd(m, key); cmd != nil {
			t.Errorf("%q started a command", key)
		}
		if m.one.overlay != ovPipeline || !strings.Contains(m.notice, "Nobody is on #9") {
			t.Errorf("%q: overlay %q, notice %q", key, m.one.overlay.name(), m.notice)
		}
	}
	if len(sc.tmuxCalls(t)) != tmux {
		t.Error("a key on work nobody is on reached tmux")
	}
}

func TestPipelineOtherKeysReachNoAgent(t *testing.T) {
	sc := diaScene(t, "pipeline")
	m := sc.m
	skip := map[string]bool{"esc": true, "d": true, ":": true, "?": true, ",": true, "o": true, nextUpKey: true, flipKey: true}
	for _, k := range diaHandedKeys {
		skip[k] = true
	}
	var all []string
	for _, view := range []string{ui.KeyAgents, ui.KeyOne} {
		for _, k := range ui.KeysOf(view) {
			all = append(all, k.Keys...)
		}
	}
	for _, r := range "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-=+*!/\\@#$%^&()~ " {
		all = append(all, string(r))
	}
	all = append(all, "tab", "shift+tab", "ctrl+b", "pgup", "pgdown", "y", "n")
	checked, said := 0, 0
	for _, key := range all {
		if skip[key] {
			continue
		}
		m.pipe.doneOpen = false
		diaChoose(t, m, "needy")
		tmux := len(sc.tmuxCalls(t))
		m.notice = ""
		_, cmd := m.Update(keyOf(key))
		m.View()
		checked++
		if strings.Contains(m.notice, "Tab picks an agent") {
			said++
		}
		if cmd != nil {
			t.Errorf("%q started a command", key)
		}
		if m.one.overlay != ovPipeline {
			t.Fatalf("%q left the page (overlay %q)", key, m.one.overlay.name())
		}
		if len(sc.tmuxCalls(t)) != tmux || m.agents.ReplyOpen() || m.agents.AnswerModeOn() || m.agents.AnswerWaiting() || m.listQuestionOpen() {
			t.Errorf("%q acted on the agent", key)
		}
	}
	if checked < 80 {
		t.Errorf("only %d keys pressed", checked)
	}
	if said == 0 {
		t.Error("no key said that Tab picks an agent")
	}
}

func TestPipelineReplyFromTheDiagramTypesThroughTheListsReplyBox(t *testing.T) {
	sent := map[string][]string{}
	for _, from := range []string{"list", "pipeline"} {
		wantOverlay := ovNone
		e := newInboxPreviewEnv(t, treeIdleScreen)
		if from == "list" {
			e.pick(t, "arbor-live-one")
		} else {
			wantOverlay = ovPipeline
			command(e.m, "pipeline")
			e.m.View()
			diaChoose(t, e.m, "arbor-live-one")
		}
		feed(e.m, e.m.agentsAfterKey())
		before := len(e.sent(t))
		e.key("r")
		if !e.m.agents.ReplyOpen() || e.m.one.overlay != wantOverlay {
			t.Fatalf("%s: r did not open the list's reply box (notice %q, overlay %q)", from, e.m.notice, e.m.one.overlay.name())
		}
		e.m.View()
		if from == "pipeline" && (e.m.oneOverlayOpen() || e.m.pageOpen()) {
			t.Errorf("the page is read as open while the reply box is on screen")
		}
		for _, k := range []string{"o", "k", "enter"} {
			e.key(k)
		}
		sent[from] = e.sent(t)[before:]
		if from == "pipeline" {
			e.m.View()
			if e.m.one.overlay != ovPipeline || !e.m.pageOpen() {
				t.Errorf("the page did not come back after the reply: overlay %q", e.m.one.overlay.name())
			}
		}
	}
	if len(sent["list"]) == 0 || replyBuffer.ReplaceAllString(strings.Join(sent["pipeline"], "\n"), "B") != replyBuffer.ReplaceAllString(strings.Join(sent["list"], "\n"), "B") {
		t.Errorf("the reply went differently:\n pipeline %q\n list     %q", sent["pipeline"], sent["list"])
	}
}

func TestPipelineReplyBoxOwnsTheKeysAndEscBringsThePageBack(t *testing.T) {
	e := newInboxPreviewEnv(t, treeIdleScreen)
	command(e.m, "pipeline")
	e.m.View()
	diaChoose(t, e.m, "arbor-live-one")
	feed(e.m, e.m.agentsAfterKey())
	m := e.m
	sel := m.pipe.box
	diaKey(m, "r")
	m.View()
	if !m.agents.ReplyOpen() {
		t.Fatalf("no reply box (notice %q)", m.notice)
	}
	diaKey(m, "j")
	diaKey(m, "tab")
	if !m.agents.ReplyOpen() || m.pipe.box != sel {
		t.Errorf("j and Tab reached the page: reply %v, selection %q", m.agents.ReplyOpen(), m.pipe.box)
	}
	diaKey(m, "esc")
	m.View()
	if m.agents.ReplyOpen() || m.one.overlay != ovPipeline || !m.pageOpen() || m.pipe.box != sel {
		t.Errorf("Esc: reply %v, overlay %q, selection %q", m.agents.ReplyOpen(), m.one.overlay.name(), m.pipe.box)
	}
	diaKey(m, "esc")
	if m.one.overlay == ovPipeline {
		t.Error("Esc after the action did not leave the page")
	}
}

func TestPipelineAnswerFromTheDiagramUsesTheListsChoicesAndKeyGate(t *testing.T) {
	sent, held := map[string][]string{}, map[string]string{}
	for _, from := range []string{"list", "pipeline"} {
		wantOverlay := ovNone
		e := newInboxPreviewEnv(t, treePermScreen)
		if from == "list" {
			e.pick(t, "arbor-live-one")
		} else {
			wantOverlay = ovPipeline
			command(e.m, "pipeline")
			e.m.View()
			diaChoose(t, e.m, "arbor-live-one")
		}
		feed(e.m, e.m.agentsAfterKey())
		e.m.letterHold = true
		before := len(e.sent(t))
		_, cmd := e.m.Update(keyMsg("A"))
		e.m.Update(keyMsg("1"))
		if got := e.sent(t)[before:]; len(got) != 0 {
			t.Fatalf("%s: a digit right behind A typed %q", from, got)
		}
		feed(e.m, cmd)
		if !e.m.agents.AnswerModeOn() || e.m.one.overlay != wantOverlay {
			t.Fatalf("%s: A did not open the list's choices (notice %q, overlay %q)", from, e.m.notice, e.m.one.overlay.name())
		}
		_, _ = e.m.Update(keyMsg("1"))
		held[from] = e.m.notice
		sent[from] = e.sent(t)[before:]
	}
	if held["pipeline"] == "" || held["pipeline"] != held["list"] {
		t.Errorf("the gate said:\n pipeline %q\n list     %q", held["pipeline"], held["list"])
	}
	if fmt.Sprint(sent["pipeline"]) != fmt.Sprint(sent["list"]) {
		t.Errorf("the answer went differently:\n pipeline %q\n list     %q", sent["pipeline"], sent["list"])
	}
}

func diaAskStop(t *testing.T) *Model {
	t.Helper()
	e := ownScene(t)
	outsideInB(t, e)
	command(e.m, "pipeline")
	m := e.m
	m.pipe.done = true
	m.pipe.branches = map[string]pipeBranch{e.b.Path: {branch: "out-work", top: e.b.Path}}
	m.pipe.git = map[string]pipeline.GitState{e.a.Path: pipeline.GitYes, e.b.Path: pipeline.GitYes}
	m.View()
	diaChoose(t, m, "out-agent")
	diaKey(m, "w")
	m.View()
	if !m.tv.StopPending() || m.one.overlay != ovPipeline {
		t.Fatalf("w did not ask: pending %v, overlay %q, notice %q", m.tv.StopPending(), m.one.overlay.name(), m.notice)
	}
	return m
}

func TestPipelineStopQuestionFromTheDiagramOwnsYNAndEsc(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		m := diaAskStop(t)
		sel := m.pipe.box
		diaKey(m, key)
		m.View()
		if m.tv.StopPending() {
			t.Errorf("%s did not cancel the question", key)
		}
		if m.one.overlay != ovPipeline || !m.pageOpen() || m.pipe.box != sel {
			t.Errorf("%s: the page did not stay on the work (overlay %q)", key, m.one.overlay.name())
		}
	}
	m := diaAskStop(t)
	runFlow(m, pressCmd(m, "y"))
	m.View()
	if m.tv.StopPending() || m.one.overlay != ovPipeline {
		t.Errorf("y: pending %v, overlay %q", m.tv.StopPending(), m.one.overlay.name())
	}
}

func TestPipelineActionKeepsTheAgentAndReadsAgain(t *testing.T) {
	e := newInboxPreviewEnv(t, treeIdleScreen)
	command(e.m, "pipeline")
	e.m.View()
	c := diaChoose(t, e.m, "arbor-live-one")
	feed(e.m, e.m.agentsAfterKey())
	m := e.m
	sel, gen := m.pipe.box, m.pipe.gen
	diaKey(m, "enter")
	m.View()
	if m.pipe.gen == gen {
		t.Error("the page was not read again")
	}
	if m.one.overlay != ovPipeline || m.pipe.box != sel || m.pipe.box != c.Agent.Key {
		t.Errorf("overlay %q, selection %q (was %q), agent %q", m.one.overlay.name(), m.pipe.box, sel, c.Agent.Key)
	}
}

func TestPipelineEnterOnALeadsRequestOpensItFromTheDiagram(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	r := askFor(t, sc, "lit", m.oneNow())
	refreshRequests(m)
	feed(m, command(m, "pipeline"))
	refreshRequests(m)
	m.View()
	b, _, _ := diaFind(t, m, func(it pipeline.Item, _ pipeline.Member) bool {
		return it.Need != nil && it.Need.RequestID == r.ID
	})
	m.pipe.project, m.pipe.box = b.Project.ID, pipeline.YouID
	m.View()
	if !strings.Contains(oneScreenText(m), "a lead's request") {
		t.Errorf("the strip does not say it is a request:\n%s", oneScreenText(m))
	}
	tmux := len(sc.tmuxCalls(t))
	for _, k := range []string{"r", "A", "w"} {
		if cmd := pressCmd(m, k); cmd != nil || m.one.overlay != ovPipeline || !strings.Contains(m.notice, "request") {
			t.Errorf("%s on a request: overlay %q, notice %q", k, m.one.overlay.name(), m.notice)
		}
	}
	if len(sc.tmuxCalls(t)) != tmux {
		t.Error("a key on a request reached tmux")
	}
	settleInbox(m, pressCmd(m, "enter"))
	if m.one.overlay != ovRequest || m.reqPanel.id != r.ID {
		t.Errorf("Enter on a request: overlay %q", m.one.overlay.name())
	}
}

func TestPipelineAgentOnAnotherComputerShowsOnceAndGoesThroughIt(t *testing.T) {
	r := newRemoteNotifyScene(t)
	stub := stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "sent to alpha"}, nil
	})
	r.set(r.studio(machines.Connected, "needs you"))
	r.tick()
	feed(r.m, command(r.m, "pipeline"))
	r.m.View()
	boards, _ := r.m.pipelineBoards()
	seen := 0
	for i, b := range boards {
		for _, it := range b.Items() {
			for _, a := range it.Agents {
				if a.Key == "remote:studio:claude:a" {
					seen++
					if !b.Elsewhere || i != len(boards)-1 {
						t.Errorf("the remote agent is on %q, not the last board of other computers", b.Project.Name)
					}
				}
			}
		}
	}
	if seen != 1 {
		t.Fatalf("the remote agent shows %d times", seen)
	}
	diaChoose(t, r.m, "remote:studio:claude:a")
	if !strings.Contains(oneScreenText(r.m), "other computers") {
		t.Errorf("the page does not show the other computers:\n%s", oneScreenText(r.m))
	}
	tmuxBefore := len(r.tmuxCalls(t))
	diaKey(r.m, "r")
	if r.m.remote.mode != remoteReply || r.m.one.overlay != ovPipeline || !r.m.remoteStillPicked() {
		t.Fatalf("r on a remote agent: mode %v, overlay %q, notice %q", r.m.remote.mode, r.m.one.overlay.name(), r.m.notice)
	}
	for _, c := range r.tmuxCalls(t)[tmuxBefore:] {
		if len(c) > 0 && (c[0] == "send-keys" || c[0] == "paste-buffer" || c[0] == "set-buffer") {
			t.Errorf("a local tmux call typed: %v", c)
		}
	}
	_ = stub
}
