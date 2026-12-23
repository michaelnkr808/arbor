package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestYOnASpecialistOfAnAnyProgramIdentityAsksForTheProgramAndModel(t *testing.T) {
	sc := requestScene(t)
	sc.desk.CodexBin = sc.bin
	m := sc.m
	sc.writeRole(t, "anyone.md", "---\nname: Anyone\nkind: agent\nbackend: any\nmodel.codex: gpt-5.5\n---\nYou help.\n")
	r, err := m.ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: sc.a.ID, Lead: "boss", Craft: "Anyone", Name: "helper", Why: "we need help"}, m.oneNow())
	if err != nil {
		t.Fatal(err)
	}
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "y"))
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Fatalf("y on the row started an agent with no program picked: %v", calls)
	}
	if !strings.Contains(m.notice, "No program was named") {
		t.Errorf("row y notice %q", m.notice)
	}
	openOn(m, "request:"+r.ID)
	settleInbox(m, pressCmd(m, "enter"))
	if m.one.overlay != ovRequest {
		t.Fatal("the details did not open")
	}
	if details := strings.Join(m.reqPanel.lines, "\n"); !strings.Contains(details, "y asks you for the program and model") {
		t.Errorf("details:\n%s", details)
	}
	settleInbox(m, pressCmd(m, "y"))
	if calls := sc.tmuxCallsNamed(t, "new-session"); len(calls) != 0 {
		t.Fatalf("y started an agent before the program was picked: %v", calls)
	}
	screen := oneScreenText(m)
	if !strings.Contains(screen, "Pick the program") || !strings.Contains(screen, "Codex") || strings.Contains(screen, "  OpenCode") || strings.Contains(screen, "▶ OpenCode") {
		t.Fatalf("the program question:\n%s", screen)
	}
	for i := 0; i < 8 && !strings.Contains(oneScreenText(m), "▶ Codex"); i++ {
		settleInbox(m, pressCmd(m, "j"))
	}
	settleInbox(m, pressCmd(m, "enter"))
	if screen := oneScreenText(m); !strings.Contains(screen, "Pick the model") || !strings.Contains(screen, "▶ gpt-5.5 (from Anyone)") {
		t.Fatalf("the model question:\n%s", screen)
	}
	settleInbox(m, pressCmd(m, "enter"))
	calls := sc.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v (notice %q)", calls, m.notice)
	}
	args := strings.Join(calls[0], " ")
	if !strings.Contains(args, "-m gpt-5.5") || strings.Contains(args, "--permission-mode") {
		t.Errorf("tmux args:\n%s", args)
	}
}
