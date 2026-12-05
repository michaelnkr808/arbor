package app

import (
	"os"
	"strings"
	"testing"
	"time"
)

// cursorWhere moves the cursor (j, then k) until the row satisfies ok.
func cursorWhere(t *testing.T, sc *keyScene, ok func(name string, head bool, project string) bool) {
	t.Helper()
	m := sc.m
	for _, key := range []string{"j", "k"} {
		for i := 0; i < 40; i++ {
			if row, have := m.agents.CursorRow(); have && ok(row.Name, row.Head, row.ProjectID) && !m.one.onPinned {
				return
			}
			press(m, key)
		}
	}
	t.Fatal("the cursor never reached the row")
}

func onHeading(sc *keyScene) func(string, bool, string) bool {
	return func(_ string, head bool, id string) bool { return head && id == sc.a.ID }
}

// With the cursor on a project heading and nothing shown beside Arbor, the
// right pane shows the project's brief in three states: no lead yet, a lead
// who has not written it, and a written brief with its age. The lead's row
// carries the mark.
func TestOneScreenHeadingShowsTheBrief(t *testing.T) {
	sc := catchScene(t, 160, 45)
	m := sc.m
	norm := func(s string) string { return strings.ReplaceAll(s, sc.a.Name, "proj-NNN") }

	// 1. No lead: one line on how to pick one, the welcome's keys below it.
	cursorWhere(t, sc, onHeading(sc))
	screen := oneScreenText(m)
	for _, want := range []string{"brief · " + sc.a.Name, "No lead yet", ":lead", "Nothing open yet."} {
		if !strings.Contains(screen, want) {
			t.Errorf("no lead: no %q:\n%s", want, screen)
		}
	}
	checkOneGolden(t, "brief_nolead_160x45", norm(screen))

	// Set the lead from the agent row under the cursor.
	cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
	if note := m.agents.SetProjectLead(); !strings.Contains(note, "needy is now the lead") {
		t.Fatalf("notice %q", note)
	}
	if m.agents.LeadOf(sc.a.ID) != "needy" {
		t.Fatalf("lead %q", m.agents.LeadOf(sc.a.ID))
	}
	if got := oneScreenText(m); !strings.Contains(got, "needy ◆") {
		t.Errorf("the lead's row has no mark:\n%s", got)
	}

	// 2. A lead, a brief that is still only the template.
	cursorWhere(t, sc, onHeading(sc))
	screen = oneScreenText(m)
	if !strings.Contains(screen, "needy is the lead but hasn't written the brief yet") {
		t.Errorf("empty brief:\n%s", screen)
	}
	if strings.Contains(screen, "No lead yet") {
		t.Errorf("empty brief still says no lead:\n%s", screen)
	}
	checkOneGolden(t, "brief_empty_160x45", norm(screen))

	// 3. A written brief, three hours old.
	path := m.ws.BriefPath(sc.a.ID)
	text := "# Brief\n\n## Goal\nShip the encoder ablation.\n\n## Decided\nUse three seeds.\n\n## In flight (who is doing what)\nbg-one runs the sweep.\n\n## Open questions\nNone yet.\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	then := m.agents.QuietNow(time.Time{}).Add(-3 * time.Hour)
	if err := os.Chtimes(path, then, then); err != nil {
		t.Fatal(err)
	}
	screen = oneScreenText(m)
	for _, want := range []string{"lead · needy · 3h", "Ship the encoder ablation.", "bg-one runs the sweep."} {
		if !strings.Contains(screen, want) {
			t.Errorf("written brief: no %q:\n%s", want, screen)
		}
	}
	checkOneGolden(t, "brief_written_160x45", norm(screen))

	// Clearing the lead leaves the file, which still shows, with the hint.
	cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
	command(m, "lead")
	press(m, "y")
	if !strings.Contains(m.notice, "no lead now") {
		t.Errorf("clear notice %q", m.notice)
	}
	cursorWhere(t, sc, onHeading(sc))
	if got := oneScreenText(m); !strings.Contains(got, "no lead · ") || !strings.Contains(got, ":lead on an agent's row sets one") || !strings.Contains(got, "Ship the encoder ablation.") || strings.Contains(got, "needy ◆") {
		t.Errorf("after clearing:\n%s", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the brief was removed: %v", err)
	}
}

// An agent row shows no brief.
func TestOneScreenBriefOnlyOnProjectHeadings(t *testing.T) {
	sc := catchScene(t, 160, 45)
	cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
	if got := oneScreenText(sc.m); strings.Contains(got, "brief · ") {
		t.Errorf("an agent row shows a brief:\n%s", got)
	}
}

// :lead (and :lead again, which takes the lead off) act on the agent under the cursor, from the palette.
func TestPaletteLeadAndUnlead(t *testing.T) {
	sc := catchScene(t, 160, 45)
	m := sc.m
	cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
	command(m, "lead")
	if !strings.Contains(m.notice, "needy is now the lead") || m.agents.LeadOf(sc.a.ID) != "needy" {
		t.Fatalf("notice %q, lead %q", m.notice, m.agents.LeadOf(sc.a.ID))
	}
	if _, err := os.Stat(m.ws.BriefPath(sc.a.ID)); err != nil {
		t.Errorf("no brief: %v", err)
	}
	command(m, "lead") // on the lead: asks first
	press(m, "n")
	if m.agents.LeadOf(sc.a.ID) != "needy" {
		t.Errorf("n removed the lead: %q", m.notice)
	}
	command(m, "lead")
	press(m, "y")
	if m.agents.LeadOf(sc.a.ID) != "" || !strings.Contains(m.notice, "no lead now") {
		t.Errorf("notice %q, lead %q", m.notice, m.agents.LeadOf(sc.a.ID))
	}
	cursorWhere(t, sc, onHeading(sc))
	command(m, "lead")
	if !strings.Contains(m.notice, "cursor on an agent") {
		t.Errorf("on a heading: %q", m.notice)
	}
}
