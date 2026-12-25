package settingsview

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func allSettingRows() []SettingRow {
	var rows []SettingRow
	for _, tab := range searchTabs {
		rows = append(rows, tabSettingRows(tab)...)
	}
	return rows
}

func TestTabsAndSectionsAreInTheApprovedOrder(t *testing.T) {
	if want := []string{"Agents", "Theme", "Alerts", "Autopilot", "MCP", "Advanced"}; !slices.Equal(tabNames, want) {
		t.Fatalf("tabs %v, want %v", tabNames, want)
	}
	want := map[Tab][]section{
		TabAgents: {
			{"New agents", []SettingRow{RowAgentModel, RowAgentEffort, RowPermissions}},
			{"What agents are told", []SettingRow{RowRules, RowArborTools, RowTeam}},
			{"Leads and specialists", []SettingRow{RowLeadPrompt, RowLeadNudge, RowRetire, RowLeadWorkers}},
		},
		TabTheme: {
			{"Colours", []SettingRow{RowTheme, RowAccent, RowProgramMarks}},
			{"Agent list", []SettingRow{RowSummaries, RowContextWrap, RowContextClose}},
			{"Motion", []SettingRow{RowMovingLights}},
			{"Keys", []SettingRow{RowVim, RowNextAfterAnswer}},
		},
		TabAutopilot: {
			{"Limits", []SettingRow{RowHardStop, RowOpenCodeCap, RowUsageAuto}},
			{"Outside reviews", []SettingRow{RowChecker, RowCheckerCommand, RowCheckerEnv, RowCodexChecks, RowCodexAuto, RowCodexRead}},
		},
		TabAdvanced: {
			{"Arbor's own notes", []SettingRow{RowProvider, RowModel, RowEffort, RowSummaryModel}},
			{"Programs", programRows()},
			{"Housekeeping", []SettingRow{RowPoll, RowSweep, RowUpdates, RowEditor}},
		},
	}
	for tab, secs := range want {
		got := tabSections(tab)
		if len(got) != len(secs) {
			t.Fatalf("%s: %d sections, want %d", tabNames[tab], len(got), len(secs))
		}
		for i := range secs {
			if got[i].name != secs[i].name || !slices.Equal(got[i].rows, secs[i].rows) {
				t.Errorf("%s section %d = %v, want %v", tabNames[tab], i, got[i], secs[i])
			}
		}
	}
	seen := map[SettingRow]string{RowQuiet: "Alerts"}
	for _, tab := range searchTabs {
		for _, r := range tabSettingRows(tab) {
			if other, dup := seen[r]; dup {
				t.Errorf("%s is on %s and %s", r.Title(), other, tabNames[tab])
			}
			seen[r] = tabNames[tab]
		}
	}
	for r := RowProvider; r <= RowOpenCodeCap; r++ {
		if _, ok := seen[r]; !ok {
			t.Errorf("%s is on no tab", r.Title())
		}
	}
}

func TestSectionsAreDrawnWithFaintHeadingsAndIndentedRows(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	rows := s.currentRows()
	var heads []string
	for _, r := range rows {
		if r.Head != "" {
			heads = append(heads, r.Head)
		}
		if r.Indent != sectionIndent {
			t.Errorf("%q is moved in %d, want %d", r.Text, r.Indent, sectionIndent)
		}
	}
	if want := []string{"New agents", "What agents are told", "Leads and specialists"}; !slices.Equal(heads, want) {
		t.Errorf("headings %v, want %v", heads, want)
	}
	list := s.List(40, 20)
	for _, want := range []string{"‹ Agents ›", "New agents", "What agents are told", "Leads and specialists"} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %q:\n%s", want, list)
		}
	}
}

func TestBracesMoveBetweenSections(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	var at []int
	for range 4 {
		s.HandleKey(h, press("}"))
		at = append(at, *s.Cursor())
	}
	if want := []int{3, 6, 9, 9}; !slices.Equal(at, want) {
		t.Errorf("} went to %v, want %v", at, want)
	}
	*s.Cursor() = 4
	s.HandleKey(h, press("{"))
	if *s.Cursor() != 3 {
		t.Errorf("{ from inside a section went to %d, want its first row 3", *s.Cursor())
	}
	at = nil
	for range 3 {
		s.HandleKey(h, press("{"))
		at = append(at, *s.Cursor())
	}
	if want := []int{0, 0, 0}; !slices.Equal(at, want) {
		t.Errorf("{ went to %v, want %v", at, want)
	}
	if !s.HasSections() || !s.RowStartsSection(0) || s.RowStartsSection(1) || !s.RowStartsSection(3) {
		t.Error("the Agents tab does not report its section starts")
	}
}

func TestBracesOnTheAlertsTabSkipTheHiddenMutedHeading(t *testing.T) {
	ws := &fakeWS{notify: workspace.DefaultNotifyConfig()}
	ws.hooks = workspace.HookConfig{Path: "/h/hooks.json"}
	h := &fakeHost{ws: ws}
	s := newState(t, h, nil)
	s.Enter(h)
	for s.Tab() != TabAlerts {
		s.HandleKey(h, press("]"))
	}
	rows := s.currentRows()
	if rows[0].Head != "Notifications" || rows[1].Text != RowQuiet.label()+": "+s.settingShortValue(RowQuiet) || rows[3].Head != "Hooks" {
		t.Fatalf("Alerts rows %+v", rows)
	}
	for _, r := range rows {
		if r.Head == "Muted agents" {
			t.Error("the Muted agents heading shows with no agent muted")
		}
	}
	s.HandleKey(h, press("}"))
	if *s.Cursor() != 3 {
		t.Errorf("} went to %d, want the Hooks row 3", *s.Cursor())
	}

	ws.notify.Muted = []string{"agent-1"}
	s.reloadNotifyTab(h)
	rows = s.currentRows()
	if rows[3].Head != "Muted agents" || rows[3].Text != "Muted: agent-1" || rows[4].Head != "Hooks" {
		t.Fatalf("with a muted agent: %+v", rows)
	}
	*s.Cursor() = 0
	s.HandleKey(h, press("}"))
	s.HandleKey(h, press("}"))
	if *s.Cursor() != 4 {
		t.Errorf("} } went to %d, want the Hooks row 4", *s.Cursor())
	}
}

func TestTheQuietRowOnAlertsIsTheSettingsJSONRow(t *testing.T) {
	ws := &fakeWS{notify: workspace.DefaultNotifyConfig()}
	h := &fakeHost{ws: ws}
	s := newState(t, h, nil)
	s.Enter(h)
	for s.Tab() != TabAlerts {
		s.HandleKey(h, press("]"))
	}
	s.HandleKey(h, press("j"))
	if r, ok := s.Row(); !ok || r != RowQuiet {
		t.Fatalf("the second Alerts row is %v %v, want Quiet", r, ok)
	}
	before := s.Settings.QuietMinutes
	s.HandleKey(h, press(" "))
	if s.Settings.QuietMinutes == before {
		t.Error("space did not change Quiet after")
	}
	if back, _ := keys.LoadSettings(s.SettingsPath); back.QuietMinutes != s.Settings.QuietMinutes {
		t.Errorf("not saved: %d", back.QuietMinutes)
	}
	if d := s.Detail(h, 60, 20); !strings.Contains(d, RowQuiet.Title()) {
		t.Errorf("the right pane:\n%s", d)
	}
	s.HandleKey(h, press("j"))
	was := ws.notify.QuietNotices
	s.HandleKey(h, press("enter"))
	if ws.notify.QuietNotices == was {
		t.Error("enter on the row under Quiet did not switch Quiet notices")
	}
}

func TestSearchLabelsNameTheTabAndTheSection(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{notify: workspace.DefaultNotifyConfig()}}
	s := newState(t, h, nil)
	s.Enter(h)
	s.HandleKey(h, press("/"))
	for _, hit := range s.searchHits() {
		if hit.tab == TabMCP {
			continue
		}
		if hit.section == "" {
			t.Errorf("%s has no section", hit.label)
		}
		if got := fitHit(hit, 200); !strings.HasPrefix(got, tabNames[hit.tab]+" › "+hit.section+" › "+hit.label) {
			t.Errorf("wide label %q", got)
		}
	}
	typeInto(s, h, "accent")
	hits := s.searchHits()
	if len(hits) == 0 || hits[0].tab != TabTheme || hits[0].section != "Colours" {
		t.Fatalf("accent hits %v", labels(hits))
	}
	if d := s.searchDetail(); d.Title != "Theme › Colours › "+RowAccent.Title() {
		t.Errorf("right pane title %q", d.Title)
	}
	if got := fitHit(hits[0], 20); !strings.HasPrefix(got, "Theme › Accent") {
		t.Errorf("narrow label %q", got)
	}
	s.HandleKey(h, press("enter"))
	if r, _ := s.Row(); s.Tab() != TabTheme || r != RowAccent {
		t.Errorf("Enter landed on %v row %v", s.Tab(), r)
	}
	s.HandleKey(h, press("/"))
	typeInto(s, h, "housekeeping")
	for _, hit := range s.searchHits() {
		if hit.section != "Housekeeping" {
			t.Errorf("housekeeping found %s › %s", hit.place(), hit.label)
		}
	}
}

func TestProgramsSectionHasAStatusLineForEveryProgram(t *testing.T) {
	old := programLookPath
	programLookPath = func(name string) (string, error) {
		if name == "opencode" {
			return "/bin/opencode", nil
		}
		return "", exec.ErrNotFound
	}
	t.Cleanup(func() { programLookPath = old })
	t.Setenv("PATH", t.TempDir())
	setClaude(t, false)
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	s.Enter(h)
	var got []string
	for _, r := range programRows() {
		got = append(got, r.label()+": "+s.settingShortValue(r))
	}
	want := []string{"Claude Code: not found", "Codex: not installed", "OpenCode: installed", "Antigravity: not found", "Grok Build: not found", "Muse Code: not found"}
	if !slices.Equal(got, want) {
		t.Errorf("status lines %q, want %q", got, want)
	}
	for _, id := range []string{"opencode", "antigravity", "grok", "muse"} {
		r := BackendRow(id)
		if r.keysHint() != "status only" || !strings.Contains(r.explanation(), "no sign-in check") {
			t.Errorf("%s: %q / %q", id, r.keysHint(), r.explanation())
		}
	}
	if long := s.SettingValue(BackendRow("opencode")); !strings.Contains(long, "opencode program is on PATH") {
		t.Errorf("long form %q", long)
	}
}

func TestCheckerChildRowsAreFaintUnlessTheCheckerIsCustom(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	s.page.tab = TabAutopilot
	child := func() []bool {
		var dim []bool
		for i, r := range tabSettingRows(TabAutopilot) {
			row := s.currentRows()[i]
			if r.checkerChild() {
				if row.Indent != 2*sectionIndent {
					t.Errorf("%s is moved in %d", r.Title(), row.Indent)
				}
				dim = append(dim, row.Dim)
			} else if row.Dim {
				t.Errorf("%s is faint", r.Title())
			}
		}
		return dim
	}
	if got := child(); !slices.Equal(got, []bool{true, true}) {
		t.Errorf("with Codex: faint %v", got)
	}
	s.Settings.OutsideChecker = keys.CheckerCustom
	if got := child(); !slices.Equal(got, []bool{false, false}) {
		t.Errorf("with a custom command: faint %v", got)
	}
}
