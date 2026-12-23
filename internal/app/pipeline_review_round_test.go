package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestPipelineOneAOpensTheChoicesWhenTheScreenIsNotReadYet(t *testing.T) {
	e := newInboxPreviewEnv(t, treePermScreen)
	command(e.m, "pipeline")
	e.m.View()
	c := diaChoose(t, e.m, "arbor-live-one")
	for _, r := range e.m.agents.InboxRows() {
		if r.TmuxName != "" && r.Key != c.Agent.Key {
			e.m.agents.PointAgentsAt(r.Key)
			feed(e.m, e.m.agentsAfterKey())
			break
		}
	}
	e.m.View()
	_, cmd := e.m.Update(keyMsg("A"))
	if !e.m.agents.AnswerWaiting() {
		t.Fatalf("A did not wait for the screen (notice %q)", e.m.notice)
	}
	e.m.View()
	feed(e.m, cmd)
	e.m.View()
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("one A did not open the choices: notice %q", e.m.notice)
	}
	if strings.Contains(e.m.notice, "Stopped waiting") {
		t.Errorf("notice %q", e.m.notice)
	}
	if e.m.one.overlay != ovPipeline || e.m.oneOverlayOpen() {
		t.Errorf("the choices are not on screen over the page: overlay %q", e.m.one.overlay.name())
	}
	diaKey(e.m, "esc")
	e.m.View()
	if e.m.agents.AnswerModeOn() || e.m.one.overlay != ovPipeline || !e.m.pageOpen() {
		t.Errorf("Esc did not bring the page back: overlay %q", e.m.one.overlay.name())
	}
}

func TestPipelineOneAOnAnotherComputerShowsItsQuestion(t *testing.T) {
	r := newRemoteNotifyScene(t)
	stub := stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
		if req.Act == machines.ActPrompt {
			return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "alpha asks", Block: "Run it?\n1. Yes\n2. No",
				Above: []string{"Bash command", "make test"}, Options: []machines.ActOption{{Number: 1, Label: "Yes"}, {Number: 2, Label: "No"}}}, nil
		}
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "answered alpha: No"}, nil
	})
	r.set(r.studio(machines.Connected, "needs you"))
	r.tick()
	feed(r.m, command(r.m, "pipeline"))
	r.m.View()
	diaChoose(t, r.m, "remote:studio:claude:a")
	_, cmd := r.m.Update(keyMsg("A"))
	r.m.View()
	feed(r.m, cmd)
	screen := ansi.Strip(r.m.View())
	if r.m.remote.mode != remoteAnswer || len(stub.sent()) != 1 {
		t.Fatalf("one A: mode %v, %d requests, notice %q", r.m.remote.mode, len(stub.sent()), r.m.notice)
	}
	if !strings.Contains(screen, "2. No") {
		t.Errorf("the question is not on screen:\n%s", screen)
	}
}

func TestPipelineBottomLineNamesTheAgentKeysAndOnlyOffersOWithARemote(t *testing.T) {
	sc := diaScene(t, "pipeline")
	pipeAgentInSecondProject(t, sc)
	m := sc.m
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 34})
	pipeSelect(t, m, "#7")
	b := bottomLine(m)
	for _, want := range []string{"↵ open agent", "e save picture", "o open pull request", "r A reply", "Tab follow arrow"} {
		if !strings.Contains(b, want) {
			t.Errorf("160 columns: no %q on %q", want, b)
		}
	}
	boards, _ := m.pipelineBoards()
	for _, bd := range boards {
		if bd.Project.Repo != "" || bd.Elsewhere {
			continue
		}
		m.pipe.project, m.pipe.box = bd.Project.ID, ""
		m.View()
		if b := bottomLine(m); strings.Contains(b, "o open pull request") {
			t.Errorf("%s has no remote, but the bottom line offers o: %q", bd.Project.Name, b)
		}
		return
	}
	t.Fatal("no project without a remote to look at")
}

func TestPipelineSaysSoWhenTheChosenAgentLeavesTheWork(t *testing.T) {
	sc := diaScene(t, "pipeline")
	m := sc.m
	pipeSelect(t, m, "#7")
	m.pipe.box, m.pipe.boxName = "claude:gone", "ghost"
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	if !strings.Contains(m.notice, "ghost is not on the diagram any more: pick an agent with j, k or Tab") || m.pipe.box == "claude:gone" {
		t.Errorf("a refresh after the chosen agent left: notice %q, box %q", m.notice, m.pipe.box)
	}
	m.pipe.box, m.pipe.boxName = "claude:gone", "ghost"
	m.notice = ""
	m.View()
	tmux := len(sc.tmuxCalls(t))
	if cmd := pressCmd(m, "w"); cmd != nil || m.tv.StopPending() || len(sc.tmuxCalls(t)) != tmux {
		t.Errorf("w acted on the agent the choice fell back to")
	}
	if !strings.Contains(m.notice, "ghost is not on the diagram any more") || m.one.overlay != ovPipeline {
		t.Errorf("w after the chosen agent left: notice %q", m.notice)
	}
	if _, n, ok := m.pipelineSelectedNode(); !ok || n.Name != "first" {
		t.Errorf("the highlight is on %q, want the nearest box", n.Name)
	}
	if aim, ok := m.pipelineAim(); ok {
		t.Errorf("the next key goes to %q before you picked an agent", aim.name)
	}
}

func TestPipelineOpenedOverAnOpenReplyBoxShowsThePage(t *testing.T) {
	e := newInboxPreviewEnv(t, treeIdleScreen)
	e.pick(t, "arbor-live-one")
	feed(e.m, e.m.agentsAfterKey())
	e.key("r")
	if !e.m.agents.ReplyOpen() || e.m.pageOpen() {
		t.Fatalf("no reply box over the list: reply %v", e.m.agents.ReplyOpen())
	}
	feed(e.m, e.m.openOverlay(ovPipeline))
	e.m.View()
	if !e.m.agents.ReplyOpen() || !e.m.pageOpen() || !e.m.oneOverlayOpen() || !regexp.MustCompile("[◆◇] you").MatchString(oneScreenText(e.m)) {
		t.Errorf("opening the page over an open reply box did not show the page: reply %v page %v overlay %v %q:\n%s", e.m.agents.ReplyOpen(), e.m.pageOpen(), e.m.oneOverlayOpen(), e.m.one.overlay.name(), oneScreenText(e.m))
	}
}

func TestPipelineNeedsYouCountsTheWaitFromTheAgentsOwnTime(t *testing.T) {
	sc := diaScene(t, "pipeline")
	m := sc.m
	now := m.oneNow()
	for i, s := range m.agents.Inner().Sessions {
		if s.Name == "needy" {
			m.agents.Inner().Sessions[i].SessionID = "11111111-2222-3333-4444-555555555555"
		}
	}
	var path string
	for _, r := range m.agents.InboxRows() {
		if r.Name == "needy" && r.Session != nil {
			path = closeTranscript(m.userHome, r.Session.Cwd, r.Session.SessionID)
		}
	}
	if path == "" {
		t.Fatal("no needy row")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	asked := now.Add(-7 * time.Minute).Truncate(time.Second)
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, asked, asked); err != nil {
		t.Fatal(err)
	}
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	found := false
	for _, n := range m.pipelineStatus().Needs {
		if n.Name == "needy" {
			found = true
			if !n.When.Equal(asked) {
				t.Errorf("NEEDS YOU has needy at %v, want its transcript's time %v", n.When, asked)
			}
		}
	}
	if !found {
		t.Fatal("needy is not under NEEDS YOU")
	}
	_, it, _ := diaFind(t, m, func(it pipeline.Item, c pipeline.Member) bool { return it.Need != nil && c.Agent.Name == "needy" })
	if !it.LastMove.Equal(asked) {
		t.Errorf("needy's line on the diagram is at %v, want %v", it.LastMove, asked)
	}
	if s := oneScreenText(m); !strings.Contains(s, "◆ needy") || !strings.Contains(s, "7m") {
		t.Errorf("the diagram does not show the 7 minutes:\n%s", s)
	}
}

func TestPipelinePageRefreshStartsTheDuePullRequestRead(t *testing.T) {
	sc, clock := pageClockScene(t, 120, 34)
	m := sc.m
	m.inboxLive = true
	pageOpen(t, m)
	if m.inbox.PRsPolling() {
		m.inbox.TakePRs(inboxview.PRResult{At: clock.t, Flow: true})
	}
	clock.t = clock.t.Add(inboxview.PollEvery + time.Second)
	m.pipelineUpdate(pipelineTickMsg{gen: m.pipe.gen})
	if !m.inbox.PRsPolling() {
		t.Error("the page's refresh did not start the pull request read that was due")
	}
	m.inbox.TakePRs(inboxview.PRResult{At: clock.t, Flow: true})
	clock.t = clock.t.Add(time.Minute)
	m.pipelineUpdate(pipelineTickMsg{gen: m.pipe.gen})
	if m.inbox.PRsPolling() {
		t.Error("the page's refresh read pull requests again before they were due")
	}
}
