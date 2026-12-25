package settingsview

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

type section struct {
	name string
	rows []SettingRow
}

const sectionIndent = 2

const indentFromWidth = 100

func (s *State) SetWindowWidth(width int) { s.page.flat = width < indentFromWidth }

func (s *State) rowIndent() int {
	if s.page.flat {
		return 0
	}
	return sectionIndent
}

func (s *State) PageListWidth() int {
	if s.page.tab == TabRoles {
		return s.ListWidth()
	}
	if want := s.searchListWidth(); want > 0 {
		return want
	}
	if !s.page.flat {
		return 0
	}
	most := 0
	for _, tab := range searchTabs {
		for _, r := range tabSettingRows(tab) {
			indent := s.rowIndent()
			if r.checkerChild() {
				indent += sectionIndent
			}
			most = max(most, ansi.StringWidth(r.label()+": "+s.settingShortValue(r))+indent+3)
		}
	}
	for _, row := range s.alertsRows() {
		most = max(most, ansi.StringWidth(row.Text)+row.Indent+3)
	}
	return most
}

func (s *State) searchListWidth() int {
	if !s.page.search.open {
		return 0
	}
	most := 0
	for _, tab := range searchTabs {
		for _, sec := range tabSections(tab) {
			for _, r := range sec.rows {
				most = max(most, ansi.StringWidth(tabNames[tab]+" › "+sec.name+" › "+r.label())+3)
			}
		}
	}
	return most
}

func tabSections(tab Tab) []section {
	switch tab {
	case TabAgents:
		return []section{
			{"New agents", []SettingRow{RowAgentModel, RowAgentEffort, RowPermissions}},
			{"What agents are told", []SettingRow{RowRules, RowArborTools, RowTeam}},
			{"Leads and specialists", []SettingRow{RowLeadPrompt, RowLeadNudge, RowRetire, RowLeadWorkers}},
		}
	case TabTheme:
		return []section{
			{"Colours", []SettingRow{RowTheme, RowAccent, RowProgramMarks}},
			{"Agent list", []SettingRow{RowSummaries, RowContextWrap, RowContextClose}},
			{"Motion", []SettingRow{RowMovingLights}},
			{"Keys", []SettingRow{RowVim, RowNextAfterAnswer}},
		}
	case TabAutopilot:
		return []section{
			{"Limits", []SettingRow{RowHardStop, RowOpenCodeCap, RowUsageAuto}},
			{"Outside reviews", []SettingRow{RowChecker, RowCheckerCommand, RowCheckerEnv, RowCodexChecks, RowCodexAuto, RowCodexRead}},
		}
	case TabAdvanced:
		return []section{
			{"Arbor's own notes", []SettingRow{RowProvider, RowModel, RowEffort, RowSummaryModel}},
			{"Programs", programRows()},
			{"Housekeeping", []SettingRow{RowPoll, RowSweep, RowUpdates, RowEditor}},
		}
	case TabAlerts, TabMCP, TabCount, TabRoles, tabSlots:
	}
	return nil
}

func tabSettingRows(tab Tab) []SettingRow {
	var rows []SettingRow
	for _, sec := range tabSections(tab) {
		rows = append(rows, sec.rows...)
	}
	return rows
}

func (r SettingRow) checkerChild() bool {
	return r == RowCheckerCommand || r == RowCheckerEnv
}

const alertsQuietRow = 1

func (s *State) alertsCount() int { return s.notifyCount() + 1 }

func alertsNotifyIndex(i int) (int, bool) {
	switch {
	case i < alertsQuietRow:
		return i, true
	case i == alertsQuietRow:
		return 0, false
	}
	return i - 1, true
}

const (
	alertsNotifyHead = "Notifications"
	alertsMutedHead  = "Muted agents"
	alertsHooksHead  = "Hooks"
)

func (s *State) alertsRows() []ui.SettingsRow {
	notif := s.notifyRows()
	quiet := ui.SettingsRow{Text: RowQuiet.label() + ": " + s.settingShortValue(RowQuiet)}
	rows := append([]ui.SettingsRow{notif[0], quiet}, notif[1:]...)
	for i := range rows {
		rows[i].Indent = s.rowIndent()
		rows[i].Head = s.alertsHead(i)
	}
	return rows
}

func (s *State) alertsHead(i int) string {
	muted := len(s.page.notif.cfg.Muted)
	mutedAt := notifyFixedRows + 1
	switch {
	case i == 0:
		return alertsNotifyHead
	case muted > 0 && i == mutedAt:
		return alertsMutedHead
	case i == mutedAt+muted && i < s.alertsCount():
		return alertsHooksHead
	}
	return ""
}

func (s *State) alertsSection(i int) string {
	muted := len(s.page.notif.cfg.Muted)
	mutedAt := notifyFixedRows + 1
	switch {
	case i < mutedAt:
		return alertsNotifyHead
	case i < mutedAt+muted:
		return alertsMutedHead
	}
	return alertsHooksHead
}

func sectionOfRow(tab Tab, i int) string {
	for _, sec := range tabSections(tab) {
		if i < len(sec.rows) {
			return sec.name
		}
		i -= len(sec.rows)
	}
	return ""
}

func (s *State) RowStartsSection(i int) bool {
	if s.page.tab == TabRoles {
		return false
	}
	rows := s.currentRows()
	return i >= 0 && i < len(rows) && rows[i].Head != ""
}

func (s *State) HasSections() bool {
	for i := range s.RowCount() {
		if s.RowStartsSection(i) {
			return true
		}
	}
	return false
}

func (s *State) moveSection(dir int) {
	n := s.RowCount()
	if n == 0 || s.page.tab == TabRoles {
		return
	}
	cursor := s.page.cursor()
	next := common.ClampTo(*cursor, n) + dir
	for next >= 0 && next < n && !s.RowStartsSection(next) {
		next += dir
	}
	*cursor = common.ClampTo(next, n)
}
