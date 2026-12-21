package settingsview

import (
	"github.com/charmbracelet/x/ansi"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func searchState(t *testing.T) (*State, *fakeHost) {
	t.Helper()
	h := &fakeHost{ws: &fakeWS{}}
	return newState(t, h, nil), h
}

func typeInto(s *State, h *fakeHost, text string) {
	for _, r := range text {
		s.HandleKey(h, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func labels(hits []searchHit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, tabNames[h.tab]+" > "+h.label)
	}
	return out
}

func TestSearchMatchesWordsCaseTabNameAndHelp(t *testing.T) {
	h := searchHit{tab: TabTheme, label: "Accent", help: "The colour of Arbor's highlights"}
	cases := []struct {
		q    string
		want bool
	}{
		{"", true},
		{"ACCENT", true},
		{"accent colour", true},    // two words, label and help
		{"highlights theme", true}, // help and tab name
		{"theme", true},            // the tab name alone
		{"accent notifications", false},
		{"zzz", false},
		{"  accent  ", true},
	}
	for _, c := range cases {
		if got := matchSearch(c.q, h); got != c.want {
			t.Errorf("matchSearch(%q) = %v, want %v", c.q, got, c.want)
		}
	}
	// The value is not searched.
	if matchSearch("green", searchHit{tab: TabTheme, label: "Accent", text: "Accent: green"}) {
		t.Error("a value matched")
	}
}

func TestSearchListsEveryTabWhenEmpty(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	if !s.SearchOpen() || !s.CapturesKeys() {
		t.Fatal("/ did not open the box")
	}
	seen := map[Tab]bool{}
	for _, hit := range s.searchHits() {
		seen[hit.tab] = true
	}
	for _, tab := range []Tab{TabAgents, TabTheme, TabAlerts, TabAutopilot, TabAdvanced} {
		if !seen[tab] {
			t.Errorf("tab %v has no row in the empty search", tab)
		}
	}
	if seen[TabMCP] {
		t.Error("MCP rows are listed with no server in mcp.json")
	}
	if n := len(s.searchHits()); n != len(allSettingRows())+len(s.alertsRows()) {
		t.Errorf("empty box lists %d rows", n)
	}
	list := s.List(60, 30)
	if !strings.Contains(list, "Agents › ") || !strings.Contains(list, "/ █") {
		t.Errorf("list does not show the box and the rows:\n%s", list)
	}
}

func TestSearchOpenAndEscLeaveTabAndCursor(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("]")) // Theme
	s.HandleKey(h, press("j"))
	s.HandleKey(h, press("j"))
	tab, cur := s.Tab(), *s.Cursor()
	s.HandleKey(h, press("/"))
	typeInto(s, h, "vim")
	s.HandleKey(h, press("down"))
	if s.Tab() != tab || *s.Cursor() != cur {
		t.Fatal("the page moved while the box was open")
	}
	_, used := s.HandleKey(h, press("esc"))
	if !used || s.SearchOpen() || s.Tab() != tab || *s.Cursor() != cur {
		t.Errorf("Esc: used=%v open=%v tab=%v cursor=%d, want tab %v cursor %d", used, s.SearchOpen(), s.Tab(), *s.Cursor(), tab, cur)
	}
	if len(h.views) != 0 {
		t.Error("Esc in the box left the Settings page")
	}
}

func TestSearchEnterLandsOnTheRowOfEachTab(t *testing.T) {
	s, h := searchState(t)
	for _, tab := range searchTabs {
		var rows []searchHit
		for _, hit := range s.searchAll() {
			if hit.tab == tab {
				rows = append(rows, hit)
			}
		}
		if len(rows) == 0 {
			continue // the MCP tab has no server here (see TestSearchFindsMCPServers)
		}
		// the first, a middle and the last row of the tab
		for _, target := range []searchHit{rows[0], rows[len(rows)/2], rows[len(rows)-1]} {
			s.HandleKey(h, press("/"))
			typeInto(s, h, strings.ToLower(target.label))
			for i := 0; i < len(s.searchHits()); i++ {
				if cur := s.searchHits()[s.page.search.cursor]; cur.tab == tab && cur.index == target.index {
					break
				}
				s.HandleKey(h, press("down"))
			}
			s.HandleKey(h, press("enter"))
			if s.SearchOpen() || s.Tab() != tab || *s.Cursor() != target.index || s.page.editing {
				t.Errorf("%v row %d (%s): open=%v tab=%v cursor=%d editing=%v", tab, target.index, target.label, s.SearchOpen(), s.Tab(), *s.Cursor(), s.page.editing)
			}
		}
	}
}

func TestSearchNoMatchLine(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	typeInto(s, h, "xyz")
	if len(s.searchHits()) != 0 {
		t.Fatal("xyz matched something")
	}
	if got := s.List(60, 10); !strings.Contains(got, "No setting matches \"xyz\"") {
		t.Errorf("no-match line missing:\n%s", got)
	}
	s.HandleKey(h, press("enter")) // nothing to go to
	if !s.SearchOpen() {
		t.Error("Enter with no match closed the box")
	}
}

func TestSearchKeysAreInertWhileOpen(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	before := reflect.ValueOf(s.Settings).Interface()
	for _, k := range []string{"[", "]", "s", " ", ",", "j", "k", "tab", "1", "q", "h", "o"} {
		if _, used := s.HandleKey(h, press(k)); !used {
			t.Errorf("key %q was not used by the box", k)
		}
	}
	if s.Tab() != TabAgents || *s.Cursor() != 0 || !reflect.DeepEqual(s.Settings, before) || s.page.editing {
		t.Error("a key acted on the page behind the box")
	}
	if got := s.page.search.input.Value(); got != "[]s ,jk1qho" {
		t.Errorf("typed text = %q", got)
	}
	if len(h.views) != 0 {
		t.Error("a key changed the view")
	}
}

func TestSearchUpDownMove(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	n := len(s.searchHits())
	s.HandleKey(h, press("up"))
	if s.page.search.cursor != 0 {
		t.Error("Up went above the first row")
	}
	for i := 0; i < n+3; i++ {
		s.HandleKey(h, press("down"))
	}
	if s.page.search.cursor != n-1 {
		t.Errorf("cursor = %d, want %d", s.page.search.cursor, n-1)
	}
}

func TestSearchListsOnlyRowsTheTabShows(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	for _, hit := range s.searchHits() {
		var drawn []string
		if hit.tab == TabAlerts {
			for _, r := range s.alertsRows() {
				drawn = append(drawn, r.Text)
			}
		} else {
			for _, r := range tabSettingRows(hit.tab) {
				drawn = append(drawn, r.label()+": "+s.settingShortValue(r))
			}
		}
		if hit.index >= len(drawn) || drawn[hit.index] != hit.text {
			t.Errorf("%s: hit %d is not what the tab draws", labels([]searchHit{hit}), hit.index)
		}
	}
	// A row that is not in a tab's list (the Codex rows of the Theme tab, say) is never listed.
	for _, hit := range s.searchAll() {
		if hit.tab == TabTheme && !slices.ContainsFunc(tabSettingRows(TabTheme), func(r SettingRow) bool { return r.label() == hit.label }) {
			t.Errorf("Theme lists %q", hit.label)
		}
	}
}

func TestSlashOnIdentitiesDoesNotOpenSearch(t *testing.T) {
	s, h := searchState(t)
	s.ShowIdentities(h)
	s.HandleKey(h, press("/"))
	if s.SearchOpen() || s.CapturesKeys() || s.Tab() != TabRoles {
		t.Errorf("Identities: open=%v captures=%v tab=%v", s.SearchOpen(), s.CapturesKeys(), s.Tab())
	}
}

func TestSearchFindsMCPServers(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	s, h := e.s, e.h
	s.MoveTab(h, 1) // off the MCP tab
	for s.Tab() != TabAgents {
		s.MoveTab(h, 1)
	}
	tab, cur := s.Tab(), *s.Cursor()
	s.HandleKey(h, press("/"))
	typeInto(s, h, "remo")
	hits := s.searchHits()
	at := -1
	for i, hit := range hits { // other rows' explanations may mention "remote" too
		if hit.tab == TabMCP {
			at = i
		}
	}
	if at < 0 || hits[at].label != "remote" {
		t.Fatalf("hits for remo = %v", labels(hits))
	}
	s.page.search.cursor = at
	if got := s.List(60, 10); !strings.Contains(got, "MCP › remote") {
		t.Errorf("the list does not show the server:\n%s", got)
	}
	if s.Tab() != tab || *s.Cursor() != cur {
		t.Error("opening and typing moved the page")
	}
	s.HandleKey(h, press("enter"))
	if s.SearchOpen() || s.Tab() != TabMCP {
		t.Fatalf("Enter: open=%v tab=%v", s.SearchOpen(), s.Tab())
	}
	rows := s.mcpRowList()
	if got := rows[*s.Cursor()]; got.kind != mcpRowServer || got.server.Name != "remote" {
		t.Errorf("cursor is on %+v, want the remote server", got.row)
	}
	// "mcp" the tab name finds every server; Esc leaves the page alone.
	s.page.tab, s.page.cursors[TabAgents] = TabAgents, 0
	s.HandleKey(h, press("/"))
	typeInto(s, h, "mcp")
	n := 0
	for _, hit := range s.searchHits() {
		if hit.tab == TabMCP {
			n++
		}
	}
	if n != 2 {
		t.Errorf("mcp finds %d servers, want 2", n)
	}
	s.HandleKey(h, press("esc"))
	if s.Tab() != TabAgents {
		t.Error("Esc moved the tab")
	}
}

func TestSearchFindsNotificationsByTheirExplanation(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	typeInto(s, h, "bell")
	var got []Tab
	var enabled bool
	for _, hit := range s.searchHits() {
		got = append(got, hit.tab)
		if hit.tab == TabAlerts && hit.label == "Notifications" {
			enabled = true
		}
	}
	if !enabled {
		t.Fatalf("bell did not find Alerts > Notifications: %v", labels(s.searchHits()))
	}
	for i, hit := range s.searchHits() {
		if hit.tab == TabAlerts && hit.label == "Notifications" {
			s.page.search.cursor = i
		}
	}
	if d := s.searchDetail(); d.Explain != notifyEnabledHelp {
		t.Errorf("right pane explanation = %q", d.Explain)
	}
	_ = got
}

func TestSearchBoxShowsTheTailOnANarrowPane(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	typeInto(s, h, "notifications")
	box := s.page.search.searchBox(13) // a 14-column list
	if !strings.HasSuffix(box, "ions█") || !strings.HasPrefix(box, "/ ") {
		t.Errorf("box = %q, want the tail and the block", box)
	}
	if w := ansi.StringWidth(box); w > 13 {
		t.Errorf("box is %d wide, room is 13", w)
	}
	if got := ansi.StringWidth(s.List(14, 5)); got == 0 {
		t.Error("nothing drawn")
	}
	for _, line := range strings.Split(ansi.Strip(s.List(14, 5)), "\n")[:1] {
		if !strings.Contains(line, "█") {
			t.Errorf("heading %q lost the block", line)
		}
	}
	// Moving the cursor left keeps the block in view.
	for i := 0; i < 5; i++ {
		s.HandleKey(h, tea.KeyMsg{Type: tea.KeyLeft})
	}
	if box := s.page.search.searchBox(13); !strings.Contains(box, "█") || ansi.StringWidth(box) > 13 {
		t.Errorf("box with the cursor inside = %q", box)
	}
}

func TestEnterClearsAStaleSearch(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	s.Enter(h)
	if s.SearchOpen() {
		t.Error("the box survived Enter")
	}
}

func TestOpeningTheSearchKeepsTheListSearch(t *testing.T) {
	s, h := searchState(t)
	h.resets = 0
	s.HandleKey(h, press("/"))
	if h.resets != 0 {
		t.Error("opening the box reset the motions")
	}
}

func TestSearchRowsKeepTheStartOfTheNameOnNarrowLists(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	for _, width := range []int{14, 20, 24, 40} {
		for _, hit := range s.searchHits() {
			line := fitHit(hit, width)
			want := string([]rune(hit.label)[:min(4, len([]rune(hit.label)))])
			if !strings.Contains(line, want) {
				t.Errorf("width %d: %q lost the start of %q", width, line, hit.label)
			}
		}
		for i, l := range strings.Split(ansi.Strip(s.List(width, 40)), "\n")[1:] {
			if hits := s.searchHits(); i < len(hits) && !strings.Contains(l, string([]rune(hits[i].label)[:min(3, len([]rune(hits[i].label)))])) {
				t.Errorf("width %d row %d drawn as %q, label %q", width, i, l, hits[i].label)
			}
		}
	}
	if got := fitHit(searchHit{tab: TabAlerts, section: "Notifications", label: "Quiet", text: "Quiet: 20 min"}, 80); got != "Alerts › Notifications › Quiet: 20 min" {
		t.Errorf("wide list: %q", got)
	}
}

func TestSearchLongQueryKeepsTheBlockInView(t *testing.T) {
	s, h := searchState(t)
	s.HandleKey(h, press("/"))
	typeInto(s, h, strings.Repeat("abcdefghij", 4))
	for moved := 0; moved < 40; moved += 7 {
		box := s.page.search.searchBox(13)
		if !strings.Contains(box, "█") || ansi.StringWidth(box) > 13 {
			t.Fatalf("after %d moves left: %q", moved, box)
		}
		for i := 0; i < 7; i++ {
			s.HandleKey(h, tea.KeyMsg{Type: tea.KeyLeft})
		}
	}
}

func TestCanSearchOnlyWhereSlashOpensIt(t *testing.T) {
	s, h := searchState(t)
	if !s.CanSearch() {
		t.Error("not offered on a plain tab")
	}
	s.HandleKey(h, press("/"))
	if s.CanSearch() {
		t.Error("offered while the box is open")
	}
	s.HandleKey(h, press("esc"))
	s.ShowIdentities(h)
	if s.CanSearch() {
		t.Error("offered on Identities")
	}
}
