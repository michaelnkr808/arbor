package app

import (
	"fmt"
	"maps"
	"sort"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/inboxview"
)

func inboxOnAFlag(t *testing.T) *Model {
	t.Helper()
	sc := oneScene(t, 120, 30)
	m := sc.m
	tabFeed(m)
	fakeInboxData(m, sc.a.ID, sc.a.Name)
	for i := 0; i < 8; i++ {
		if it, ok := m.inbox.Selected(m.inboxItems()); ok && it.Kind == inboxview.KindFlag {
			return m
		}
		press(m, "j")
	}
	t.Fatal("the inbox has no flag to select")
	return nil
}

func TestRowWordsAreRefusedInTheInboxWhenItsSelectionIsNotTheListRow(t *testing.T) {
	words := make([]string, 0, len(homeRowWords))
	for w := range homeRowWords {
		words = append(words, w)
	}
	sort.Strings(words)
	for _, word := range words {
		m := inboxOnAFlag(t)
		row, ok := m.agents.CursorRow()
		if !ok || row.Name != "needy" {
			t.Fatalf("the list's cursor is on %q, want needy", row.Name)
		}
		m.notice = ""
		command(m, word)
		want := ":" + word + " works on the agent under the list's cursor, which the Inbox hides: Tab goes back to the list; check the row there, then type it"
		if m.notice != want {
			t.Errorf(":%s in the inbox on a flag: notice %q, want %q", word, m.notice, want)
		}
		if m.oneOverlayOpen() || m.line.open() {
			t.Errorf(":%s in the inbox on a flag opened something", word)
		}
	}
}

func TestRowWordsStayInTheInboxOnTheSelectedAgent(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	tabFeed(m)
	it, ok := m.inbox.Selected(m.inboxItems())
	if !ok || it.Kind != inboxview.KindNeeds {
		t.Fatalf("the inbox's selection is %+v", it)
	}
	command(m, "mute")
	if m.notice != "Muted needy" {
		t.Errorf(":mute on the selected agent: notice %q", m.notice)
	}
}

func TestAHeadingUnderTheHiddenCursorStandsForNothingInTheInbox(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	for i := 0; i < 30; i++ {
		if row, ok := m.agents.CursorRow(); ok && row.Head && row.Remote == nil && row.ProjectID != "" {
			break
		}
		press(m, "k")
	}
	if _, ok := m.headingUnderCursor(); !ok {
		t.Fatal("could not put the list's cursor on a heading")
	}
	press(m, "tab")
	if !m.inboxShowing() {
		t.Fatal("Tab did not open the inbox")
	}
	if row, ok := m.headingUnderCursor(); ok {
		t.Errorf("the inbox hides the list, but %q counts as the heading under the cursor", row.Name)
	}
}

func TestListRowKeysDoNothingToTheHiddenRowInTheInbox(t *testing.T) {
	want := "That key works on a row of the list; Tab goes back to it"
	rowKeys := maps.Clone(inboxListRowKeys)
	delete(rowKeys, "z")
	for key := range rowKeys {
		m := inboxOnAFlag(t)
		before := probeRow(m)
		m.notice = ""
		press(m, key)
		if m.notice != want {
			t.Errorf("%q in the inbox: notice %q", key, m.notice)
		}
		if after := probeRow(m); after != before {
			t.Errorf("%q in the inbox changed the list's row: %s -> %s", key, before, after)
		}
	}
	m := inboxOnAFlag(t)
	before := probeRow(m)
	press(m, "z")
	press(m, "a")
	if after := probeRow(m); after != before || strings.HasPrefix(m.notice, "Muted") {
		t.Errorf("za in the inbox changed the list's row: %s -> %s", before, after)
	}
}

func probeRow(m *Model) string {
	row, ok := m.agents.CursorRow()
	return strings.Join([]string{row.Key, row.Name, fmt.Sprint(m.agents.Inner().Folded), boolStr(ok), boolStr(m.tv.ConfirmOpen()), boolStr(m.agents.ReplyOpen()), boolStr(m.oneOverlayOpen())}, "|")
}

func boolStr(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func selectFlag(t *testing.T, m *Model) {
	t.Helper()
	for i := 0; i < 8; i++ {
		if it, ok := m.inbox.Selected(m.inboxItems()); ok && it.Kind == inboxview.KindFlag {
			return
		}
		press(m, "j")
	}
	t.Fatal("the inbox has no flag to select")
}

func TestTeamRefreshIsRefusedWhereTheListRowIsHidden(t *testing.T) {
	where := map[string]struct {
		hider, back string
		open        func(sc *keyScene)
	}{
		"inbox": {"the Inbox", "Tab", func(sc *keyScene) {
			tabFeed(sc.m)
			fakeInboxData(sc.m, sc.a.ID, sc.a.Name)
			selectFlag(t, sc.m)
		}},
		"page": {"this page", "Esc", func(sc *keyScene) { command(sc.m, "home") }},
	}
	for name, w := range where {
		for _, form := range []string{"team refresh", "team refresh needy"} {
			sc, model := teamScene(t, 120, 30)
			m := sc.m
			before, _, _ := m.ws.ReadTeam(sc.a.ID)
			calls := model.calls
			w.open(sc)
			m.notice = ""
			feed(m, command(m, form))
			want := ":team refresh works on the project under the list's cursor, which " + w.hider + " hides: " + w.back + " goes back to the list; check the row there, then type it"
			if m.notice != want {
				t.Errorf("%s, :%s: notice %q, want %q", name, form, m.notice, want)
			}
			after, _, _ := m.ws.ReadTeam(sc.a.ID)
			if model.calls != calls || after != before {
				t.Errorf("%s, :%s asked the model (%d calls) or changed the team file", name, form, model.calls-calls)
			}
		}
	}
}

func TestNamedAndOffFormsStillRunInTheInbox(t *testing.T) {
	for _, form := range []string{"close needy", "close off", "autopilot off"} {
		m := inboxOnAFlag(t)
		m.notice = ""
		feed(m, command(m, form))
		if strings.Contains(m.notice, "hides") {
			t.Errorf(":%s in the inbox on a flag was refused: %q", form, m.notice)
		}
	}
	m := inboxOnAFlag(t)
	command(m, "close needy")
	if m.notice != "Not closed: needy: waiting for you" {
		t.Errorf(":close needy in the inbox: notice %q, as on the list it is the close's own refusal", m.notice)
	}
}
