package agentsview

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const (
	codexTrustStartScreen  = "  You are running Codex in /tmp/x\n\n  Do you trust the contents of this directory?\n\n› 1. Yes, continue\n  2. No, quit\n\n  Press enter to continue\n"
	codexUpdateStartScreen = "  Update available · 0.166.0 → 0.167.0\n\n› 1. Update now (runs `npm install -g @openai/codex`)\n  2. Skip\n  3. Skip until next version\n\n  enter continue · esc skip\n"
)

func pollCodexScreen(t *testing.T, s *State, file, screen string) Row {
	t.Helper()
	if err := os.WriteFile(file, []byte(screen), 0o644); err != nil {
		t.Fatal(err)
	}
	res := paneResult(context.Background(), s.desk, s.host.Workspace(), []tmuxdesk.CodexPane{{Session: "cx1", Program: tmuxdesk.ProgramCodex, PaneID: "%7", Path: "/tmp/x"}}, true)
	s.agents.CodexPanes = res.Panes
	return s.codexRow(res.Panes[0])
}

func codexCapture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/codex/" + name + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func codexWrap(screen string, width int) string {
	var out []string
	for _, line := range strings.Split(screen, "\n") {
		cur := ""
		for _, w := range strings.Fields(line) {
			if cur != "" && len(cur)+1+len(w) > width {
				out, cur = append(out, cur), ""
			}
			cur = strings.TrimSpace(cur + " " + w)
		}
		out = append(out, cur)
	}
	return strings.Join(out, "\n")
}

func TestTheCodexStartScreensAreRefusedNotAnswered(t *testing.T) {
	for name, want := range map[string]string{
		"trust-0.179":  tmuxdesk.RefusalTrust,
		"signin-0.179": tmuxdesk.RefusalSignIn,
	} {
		p := tmuxdesk.ParsePrompt(codexCapture(t, name))
		if p.Kind != tmuxdesk.PromptRefused || p.Refusal != want || p.Answerable() || len(p.Options) != 0 {
			t.Errorf("%s: %+v", name, p)
		}
		if ok, _ := tmuxdesk.ReplyReady(codexCapture(t, name), tmuxdesk.ProgramCodex); ok {
			t.Errorf("%s: a reply could be typed into it", name)
		}
	}
}

func TestAListedCodexAgentOnThe0179TrustScreenIsFlagged(t *testing.T) {
	s, file := probeRig(t)
	s.agents.Started = map[string]StartedAgent{"cx1": {At: time.Now().Add(-time.Minute), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramCodex}}
	pollCodexScreen(t, s, file, codexCapture(t, "trust-0.179"))
	if got := runProbe(t, s); got != 1 || !s.OnStartupPrompt("cx1") {
		t.Fatalf("reads %d, flag %v", got, s.OnStartupPrompt("cx1"))
	}
}

func TestACodexStartScreenWaitsOnTheOwner(t *testing.T) {
	trust, signIn, update := "Codex asks whether you trust this folder", "Codex is asking you to sign in", "Codex is offering an update"
	for name, c := range map[string]struct{ screen, why string }{
		"old trust":         {codexTrustStartScreen, trust},
		"trust 0.179":       {codexCapture(t, "trust-0.179"), trust},
		"trust narrow":      {codexWrap(codexCapture(t, "trust-0.179"), 24), trust},
		"trust with quit":   {codexCapture(t, "trust-quit-40x17-source"), trust},
		"sign in":           {codexCapture(t, "signin-0.179"), signIn},
		"sign in narrow":    {codexWrap(codexCapture(t, "signin-0.179"), 24), signIn},
		"update":            {codexUpdateStartScreen, update},
		"update source":     {codexCapture(t, "update-source"), update},
		"update 28 columns": {codexCapture(t, "update-28x12-source"), update},
	} {
		s, file := probeRig(t)
		pollCodexScreen(t, s, file, "\n")
		s.screenEvents()
		row := pollCodexScreen(t, s, file, c.screen)
		if row.State != string(CodexNeedsYou) || !row.Warn || row.Rank != RankNeedsYou || !row.NeedsYou() {
			t.Errorf("%s: state %q warn %v rank %v", name, row.State, row.Warn, row.Rank)
		}
		if row.Asks != c.why {
			t.Errorf("%s: the inbox line is %q", name, row.Asks)
		}
		if events := s.screenEvents(); len(events) != 1 || events[0].Kind != common.EventNeedsYou {
			t.Errorf("%s: events %+v", name, events)
		}
		if d := s.CodexRowDetail(row); !strings.HasPrefix(d.Reason, c.why) {
			t.Errorf("%s: detail %q", name, d.Reason)
		}
	}
}

func TestAnOrdinaryCodexScreenReadsAsBefore(t *testing.T) {
	for name, screen := range map[string]string{
		"idle":               "› Ask Codex to do anything\n\n  ? for shortcuts\n",
		"numbered list":      "• Two choices:\n  1. Update now\n  2. Skip\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n",
		"quotes the trust":   "• It asks \"Do you trust the contents of this directory?\" then \"Press enter to continue\".\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n",
		"quotes trust 0.179": codexCapture(t, "trust-0.179") + "\n› Ask Codex to do anything\n\n  ? for shortcuts\n",
		"quotes the sign in": codexCapture(t, "signin-0.179") + "\n› Ask Codex to do anything\n\n  ? for shortcuts\n",
		"typed text":         "› 1. Update now, 2. Skip, press enter to continue\n\n  ? for shortcuts\n",
	} {
		s, file := probeRig(t)
		if row := pollCodexScreen(t, s, file, screen); row.State != string(CodexIdle) || row.Asks != "" {
			t.Errorf("%s: state %q asks %q", name, row.State, row.Asks)
		}
	}
}

func TestAListedCodexAgentOnItsTrustScreenIsFlagged(t *testing.T) {
	s, file := probeRig(t)
	s.agents.Started = map[string]StartedAgent{"cx1": {At: time.Now().Add(-time.Minute), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramCodex}}
	pollCodexScreen(t, s, file, codexTrustStartScreen)
	if got := runProbe(t, s); got != 1 || !s.OnStartupPrompt("cx1") {
		t.Fatalf("reads %d, flag %v", got, s.OnStartupPrompt("cx1"))
	}
	pollCodexScreen(t, s, file, "› Ask Codex to do anything\n\n  ? for shortcuts\n")
	st := s.agents.Started["cx1"]
	st.ProbedAt = time.Now().Add(-time.Minute)
	s.agents.Started["cx1"] = st
	if got := runProbe(t, s); got != 1 || s.OnStartupPrompt("cx1") {
		t.Fatalf("after the answer: reads %d, flag %v", got, s.OnStartupPrompt("cx1"))
	}
}
