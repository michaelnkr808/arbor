package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/docs"
	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestInboxPullRequestWithNoLeadDoesNotOfferEnterForTheLead(t *testing.T) {
	sc := oneScene(t, 120, 40)
	m := sc.m
	press(m, "tab")
	fakeInboxData(m, sc.a.ID, sc.a.Name)
	m.inbox.Point("pr:o/web#9")
	line := bottomLine(m)
	if strings.Contains(line, "↵ lead") {
		t.Errorf("the bottom line offers Enter for a lead that is not there: %q", line)
	}
	for _, want := range []string{"o open", "x dismiss", "Tab list"} {
		if !strings.Contains(line, want) {
			t.Errorf("the bottom line lacks %q: %q", want, line)
		}
	}
}

func TestPaletteRowsFitTheWindowWithoutCuttingTheHelpMidSentence(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	send(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	for _, word := range []string{"close", "autopilot", "restart", "lead", "project", "mcp"} {
		rows := openPalette(m, word)
		pressK(m, "esc")
		if len(rows) == 0 {
			t.Fatalf(":%s lists nothing", word)
		}
		row := rows[len(rows)-1]
		if w := ansi.StringWidth("  " + row); w > 120 {
			t.Errorf(":%s row is %d columns wide, the window has 120: %q", word, w, row)
		}
	}
	rows := openPalette(m, "close")
	pressK(m, "esc")
	if row := rows[len(rows)-1]; !strings.Contains(row, "end a stretch of work on the agent under the cursor") || strings.HasSuffix(row, "…") {
		t.Errorf("the close row lost its useful part or ends cut: %q", row)
	}
}

func TestPaletteRowsFitAnEightyColumnWindow(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	send(m, tea.WindowSizeMsg{Width: 80, Height: 30})
	for _, word := range []string{"close", "autopilot", "restart", "lead", "project", "mcp", "usage", "team"} {
		rows := openPalette(m, word)
		pressK(m, "esc")
		if len(rows) == 0 {
			t.Fatalf(":%s lists nothing", word)
		}
		row := rows[len(rows)-1]
		if w := ansi.StringWidth("  " + row); w > 80 {
			t.Errorf(":%s row is %d columns wide, the window has 80: %q", word, w, row)
		}
	}
	rows := openPalette(m, "close")
	pressK(m, "esc")
	if row := rows[len(rows)-1]; !strings.HasPrefix(row, "close [NAME | off]  end a stretch of work") {
		t.Errorf("the close row: %q", row)
	}
}

func TestFitHelpWithNoRoomDropsTheHelpInsteadOfReturningItAll(t *testing.T) {
	long := "end a stretch of work on the agent under the cursor (or the agent named NAME): Arbor types /close"
	if got := fitHelp(long, 5); got != "" {
		t.Errorf("room 5: %q", got)
	}
	if got := fitHelp(long, 30); ansi.StringWidth(got) > 30 || got == "" {
		t.Errorf("room 30: %q", got)
	}
}

func TestGuideDoesNotTellYouHowToOpenTheGuide(t *testing.T) {
	if strings.Contains(docs.Guide, "to read this same text there") || strings.Contains(docs.Guide, "pick Guide") {
		t.Errorf("the guide explains how to open itself:\n%s", docs.Guide[:400])
	}
}
