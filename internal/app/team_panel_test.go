package app

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// :team shows the project's team file over the right side; e changes an
// agent's line in the owner's editor; :team refresh asks the model again. The
// model is a fake that answers by the agent's name.

// teamModel answers the team file's question with a line per agent name.
type teamModel struct {
	mu    sync.Mutex
	lines map[string]string
	calls int
}

func (f *teamModel) Name() string  { return "claudecode" }
func (f *teamModel) Model() string { return "haiku" }
func (f *teamModel) Stream(_ context.Context, req llm.Request) <-chan llm.Event {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	q := req.Conversation[0].Blocks[0].Text
	answer := "Helps."
	for name, line := range f.lines {
		if strings.HasPrefix(q, "Agent name: "+name+"\n") {
			answer = line
		}
	}
	ch := make(chan llm.Event, 2)
	ch <- llm.Event{Kind: llm.EventText, Text: answer}
	ch <- llm.Event{Kind: llm.EventDone, StopReason: llm.StopFinished}
	close(ch)
	return ch
}

// teamScene is the one screen with the settings (the team file on), two
// agents started as identities, and the fake model; one poll has written the
// team file and the model's answers are in.
func teamScene(t *testing.T, w, h int) (*keyScene, *teamModel) {
	t.Helper()
	model := &teamModel{lines: map[string]string{
		"needy":  "Plans the project and splits the work between the agents.",
		"bg-one": "Finds and summarizes papers for the project's questions.",
	}}
	was := teamSummaryProvider
	teamSummaryProvider = func(*Model) (llm.Provider, error) { return model, nil }
	t.Cleanup(func() { teamSummaryProvider = was })
	sc := oneSceneKeys(t, w, h)
	in := sc.m.agents.Inner()
	in.PollEvery = time.Millisecond
	if in.Started == nil {
		in.Started = map[string]agentsview.StartedAgent{}
	}
	in.Started["needy"] = agentsview.StartedAgent{Role: "Planner", Program: tmuxdesk.ProgramClaude}
	in.Started["bg-one"] = agentsview.StartedAgent{Role: "Literature", Program: tmuxdesk.ProgramClaude}
	feed(sc.m, sc.poll(t))
	return sc, model
}

func TestTeamPanelShowsTheFileAndClosesWithEsc(t *testing.T) {
	sc, model := teamScene(t, 120, 30)
	m := sc.m
	if model.calls != 2 {
		t.Errorf("%d model calls, want one per agent with an identity", model.calls)
	}
	colon(m, "team")
	if m.one.overlay != ovTeam {
		t.Fatalf(":team did not open the panel (notice %q)", m.notice)
	}
	screen := oneScreenText(m)
	wantAll(t, "panel", screen, "team · "+sc.a.Name, "Arbor keeps this file", "needy (message it as needy): Plans the project", "bg-one (message it as bg-one): Finds and summarizes papers",
		"term (message it as term): no description yet")
	if strings.Contains(screen, "To hand an agent work") {
		t.Errorf("the panel repeats the file's header:\n%s", screen)
	}
	if parts := hintTexts(m.oneOverlayParts()); !strings.Contains(parts, "Esc closes") || !strings.Contains(parts, "e edit") {
		t.Errorf("bottom line %q", parts)
	}
	if strings.Contains(screen, "w1") || strings.Contains(screen, "far") {
		t.Errorf("a worker or another project's agent is listed:\n%s", screen)
	}
	// later polls ask nothing more
	feed(m, sc.poll(t))
	feed(m, sc.poll(t))
	if model.calls != 2 {
		t.Errorf("later polls asked again: %d calls", model.calls)
	}
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Errorf("Esc left overlay %v", m.one.overlay)
	}
}

// e opens a copy of the file (in Arbor's home) in the editor; the changed
// line becomes the owner's and stays through the next poll.
func TestTeamPanelEditKeepsTheOwnersLine(t *testing.T) {
	sc, _ := teamScene(t, 120, 30)
	m := sc.m
	colon(m, "team")
	m.lastAgentEdit = nil
	press(m, "e")
	if m.lastAgentEdit == nil {
		t.Fatalf("e did not open the editor (notice %q)", m.notice)
	}
	path := m.ws.TeamEditPath(sc.a.ID)
	if args := m.lastAgentEdit.Args; args[len(args)-1] != path {
		t.Fatalf("the editor was given %q, want %q", args, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "- term (message it as term): no description yet", "- term (message it as term): My own terminal; ask it about the deploy.", 1)
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	send(m, teamEditedMsg{Project: sc.a.ID})
	if !strings.Contains(m.notice, "1 line now yours") {
		t.Errorf("notice %q", m.notice)
	}
	feed(m, sc.poll(t))
	wantAll(t, "after the edit and a poll", oneScreenText(m), "term (message it as term): My own terminal; ask it about the deploy.", "1 line yours")
	// an editor that failed changes nothing
	send(m, teamEditedMsg{Project: sc.a.ID, Err: os.ErrPermission})
	if !strings.Contains(m.notice, "The team file is unchanged") {
		t.Errorf("notice %q", m.notice)
	}
}

// :team refresh asks the model again about the agents it can describe.
func TestTeamRefreshAsksAgain(t *testing.T) {
	sc, model := teamScene(t, 120, 30)
	m := sc.m
	model.lines["needy"] = "Plans and reviews."
	cmd := command(m, "team refresh")
	if !strings.Contains(m.notice, "Asking the model again about 2 agents") {
		t.Fatalf("notice %q", m.notice)
	}
	feed(m, cmd)
	text, _, _ := m.ws.ReadTeam(sc.a.ID)
	if model.calls != 4 || !strings.Contains(text, "- needy (message it as needy): Plans and reviews.") {
		t.Errorf("%d calls, file:\n%s", model.calls, text)
	}
	command(m, "team refresh nobody")
	if !strings.Contains(m.notice, "not listed") {
		t.Errorf("notice %q", m.notice)
	}
}

// The Settings row turns it all off: the panel says so, and no prompt gets
// the lines (agentsview's tests cover the prompt).
func TestTeamPanelWithTheSettingOff(t *testing.T) {
	sc := oneSceneKeys(t, 120, 30)
	m := sc.m
	m.keys.settings.TeamOff = true
	m.agents.AfterUpdate()
	colon(m, "team")
	wantAll(t, "off", oneScreenText(m), "The team file is off", "turns it on")
	press(m, "esc")
	command(m, "team refresh")
	if !strings.Contains(m.notice, "off") {
		t.Errorf("notice %q", m.notice)
	}
}

// On another machine's rows :team is refused like :brief.
func TestTeamWordIsRefusedOnARemoteRow(t *testing.T) {
	g := newGuardScene(t, false)
	for _, target := range remoteTargets {
		tmux, side, wrote, quit := g.pressOn(t, target, typed("team")...)
		if len(tmux) > 0 || len(side) > 0 || wrote || quit {
			t.Errorf("%s: tmux %q, swaps %q, written %v, quit %v", target, tmux, side, wrote, quit)
		}
		if g.m.notice != refusal || g.m.one.overlay != ovNone {
			t.Errorf("%s: notice %q, overlay %v", target, g.m.notice, g.m.one.overlay)
		}
	}
}

// The panel at 80 and 120 columns: every row fits, and the screen is the
// golden one.
func TestTeamPanelDrawsAt80And120(t *testing.T) {
	setClaudeAvailable(t, false) // the golden files were written with claude missing: the status bar's reminder is in them
	for _, size := range [][2]int{{80, 24}, {120, 30}} {
		sc, _ := teamScene(t, size[0], size[1])
		colon(sc.m, "team")
		screen := oneScreenText(sc.m)
		rows := strings.Split(screen, "\n")
		if len(rows) != size[1] {
			t.Errorf("%dx%d: %d rows", size[0], size[1], len(rows))
		}
		for i, l := range rows {
			if ansi.StringWidth(l) > size[0] {
				t.Errorf("%dx%d: row %d is %d wide", size[0], size[1], i, ansi.StringWidth(l))
			}
		}
		wantAll(t, "80/120", screen, "needy (message it as needy)", "bg-one (message it as bg-one)")
		name := "team_panel_" + map[int]string{80: "80x24", 120: "120x30"}[size[0]]
		checkOneGolden(t, name, strings.ReplaceAll(screen, sc.a.Name, "proj-NNN"))
	}
}

// hintTexts is the bottom line's parts as one string.
func hintTexts(parts []ui.Hint) string {
	var out []string
	for _, p := range parts {
		out = append(out, p.Text())
	}
	return strings.Join(out, " · ")
}
