package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// :brief opens the project's brief as a panel over the right side, and e in it
// (or on a project heading that shows it) edits brief.md in the owner's editor.

const briefText = "# Brief\n\n## Goal\nShip the encoder ablation.\n\n## Decided\nUse three seeds.\n\n## Open questions\nNone yet.\n"

// writeBrief puts a brief on disk for the scene's project, aged by "ago".
func writeBrief(t *testing.T, sc *keyScene, text string, ago time.Duration) string {
	t.Helper()
	path := sc.m.ws.BriefPath(sc.a.ID)
	if err := os.MkdirAll(sc.m.ws.Home()+"/projects/"+sc.a.ID, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	then := sc.m.agents.QuietNow(time.Time{}).Add(-ago)
	if err := os.Chtimes(path, then, then); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantAll(t *testing.T, where, screen string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(screen, w) {
			t.Errorf("%s: no %q in\n%s", where, w, screen)
		}
	}
}

// The brief opens while an agent is shown on the right: it is a page over the
// whole window (page.go), so the agent is put back first and the notice says
// so; Esc closes the page to the list.
func TestBriefPanelOpensOverAShownAgent(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	sc.shownBesideArbor()
	if m.project.ID != sc.a.ID {
		t.Fatalf("the open project is %q, not %q", m.project.ID, sc.a.ID)
	}
	writeBrief(t, sc, briefText, 3*time.Hour)
	if !m.agents.IsShown() {
		t.Fatal("no agent is shown")
	}
	colon(m, "brief")
	if m.one.overlay != ovBrief {
		t.Fatalf(":brief did not open the panel (notice %q)", m.notice)
	}
	screen := oneScreenText(m)
	wantAll(t, "shown agent", screen, "arbor › Brief", "brief · "+sc.a.Name, "no lead · 3h", "Ship the encoder ablation.", "Use three seeds.",
		"Agents are told to read the brief", "so Brief can take the whole window")
	if m.agents.IsShown() {
		t.Error("the agent is still shown beside the brief page")
	}
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Errorf("Esc: overlay %v", m.one.overlay)
	}
}

// With nothing shown the panel takes the welcome's place; a lead is named; no
// lead says how to set one; no file says so.
func TestBriefPanelLeadNoLeadNoFile(t *testing.T) {
	sc := catchScene(t, 120, 30)
	m := sc.m
	// no lead, no file
	colon(m, "brief")
	wantAll(t, "no lead, no file", oneScreenText(m), "no lead · no file yet", ":lead on an agent's row sets one", "There is no brief file yet", "e edit")
	press(m, "esc")
	// a lead sets the file; the panel names the lead and the age
	cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
	m.agents.SetProjectLead()
	path := writeBrief(t, sc, briefText, 2*time.Hour)
	colon(m, "brief") // the cursor is on an agent row of the project: its brief
	screen := oneScreenText(m)
	wantAll(t, "lead", screen, "lead · needy · 2h", "Ship the encoder ablation.")
	if strings.Contains(screen, ":lead on an agent's row sets one") {
		t.Errorf("a project with a lead still says how to set one:\n%s", screen)
	}
	press(m, "esc")
	// the lead has not written it yet: only the template
	if err := os.WriteFile(path, []byte(workspace.BriefTemplate), 0o644); err != nil {
		t.Fatal(err)
	}
	colon(m, "brief")
	wantAll(t, "template only", oneScreenText(m), "needy is the lead but hasn't written the brief yet")
	press(m, "esc")
	// a lead but the file is gone
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	colon(m, "brief")
	wantAll(t, "lead, no file", oneScreenText(m), "lead · needy · no file yet", "There is no brief file yet")
}

// e in the panel opens brief.md (and only that file) in the editor, made from
// the template when it is missing; the panel then shows the edited text.
func TestBriefPanelEditOpensTheEditorAndShowsTheNewText(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	path := m.ws.BriefPath(sc.a.ID)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the brief already exists")
	}
	colon(m, "brief")
	m.lastAgentEdit = nil
	press(m, "e")
	if m.lastAgentEdit == nil {
		t.Fatalf("e did not open the editor (notice %q)", m.notice)
	}
	if args := m.lastAgentEdit.Args; args[len(args)-1] != path {
		t.Errorf("the editor was given %q, want exactly %q", args, path)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != workspace.BriefTemplate {
		t.Fatalf("the brief was not made from the template: %q, %v", data, err)
	}
	// the editor closes, having saved new text
	if err := os.WriteFile(path, []byte("# Brief\n\n## Goal\nA brand new goal.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	send(m, briefEditedMsg{})
	wantAll(t, "after edit", oneScreenText(m), "A brand new goal.")
	if m.one.overlay != ovBrief {
		t.Error("the panel closed after the editor did")
	}
	// an editor that failed says so
	send(m, briefEditedMsg{Err: os.ErrPermission})
	if !strings.Contains(m.notice, "The editor stopped with an error") {
		t.Errorf("notice %q", m.notice)
	}
	// an existing file is never overwritten by e
	writeBrief(t, sc, briefText, time.Hour)
	press(m, "e")
	if data, _ := os.ReadFile(path); string(data) != briefText {
		t.Errorf("e rewrote an existing brief: %q", data)
	}
}

// On a project heading the brief shows with no lead when a file exists, and e
// edits it there too; the bottom line names :brief and e.
func TestBriefOnAHeadingWithoutALeadAndEdit(t *testing.T) {
	sc := catchScene(t, 160, 45)
	m := sc.m
	path := writeBrief(t, sc, briefText, 5*time.Minute)
	cursorWhere(t, sc, onHeading(sc))
	screen := oneScreenText(m)
	wantAll(t, "heading", screen, "no lead · 5m", "Ship the encoder ablation.", "e edit brief")
	m.lastAgentEdit = nil
	press(m, "e")
	if m.lastAgentEdit == nil || m.lastAgentEdit.Args[len(m.lastAgentEdit.Args)-1] != path {
		t.Fatalf("e on the heading did not open %s (notice %q)", path, m.notice)
	}
	// e on an agent row does not edit a brief
	cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
	m.lastAgentEdit = nil
	press(m, "e")
	if m.lastAgentEdit != nil {
		t.Error("e on an agent row opened an editor")
	}
}

// :brief starts nothing and types into no agent: no tmux command at all.
func TestBriefWordIssuesNoTmuxCommand(t *testing.T) {
	sc := catchScene(t, 120, 30)
	m := sc.m
	cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
	before := len(sc.tmuxCalls(t))
	colon(m, "brief")
	if m.one.overlay != ovBrief {
		t.Fatalf("the panel is not open (notice %q)", m.notice)
	}
	press(m, "esc")
	if after := sc.tmuxCalls(t); len(after) != before {
		t.Errorf(":brief made tmux calls: %q", after[before:])
	}
	if m.agents.PromptOpen() {
		t.Error(":brief opened a question")
	}
}

// On another machine's rows :brief is refused like the other row words.
func TestBriefWordIsRefusedOnARemoteRow(t *testing.T) {
	g := newGuardScene(t, false)
	for _, target := range remoteTargets {
		tmux, side, wrote, quit := g.pressOn(t, target, typed("brief")...)
		if len(tmux) > 0 || len(side) > 0 || wrote || quit {
			t.Errorf("%s: tmux %q, swaps %q, written %v, quit %v", target, tmux, side, wrote, quit)
		}
		if g.m.notice != refusal || g.m.one.overlay != ovNone {
			t.Errorf("%s: notice %q, overlay %v", target, g.m.notice, g.m.one.overlay)
		}
	}
}

// The panel at 80 and 120 columns: every row fits, the text is there, and the
// screen is the golden one.
func TestBriefPanelDrawsAt80And120(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 30}} {
		sc := oneScene(t, size[0], size[1])
		writeBrief(t, sc, briefText, 3*time.Hour)
		colon(sc.m, "brief")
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
		wantAll(t, "80/120", screen, "Ship the encoder ablation.", "Esc closes", "e edit")
		name := "brief_panel_" + map[int]string{80: "80x24", 120: "120x30"}[size[0]]
		checkOneGolden(t, name, strings.ReplaceAll(screen, sc.a.Name, "proj-NNN"))
	}
}
