package settingsview

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var mcpImportLook = mcpview.ImportLookWithin

var mcpImportEnv = programsImportEnv

func programsImportEnv(home string) mcpview.ImportEnv {
	return mcpview.ImportEnv{
		Home:           home,
		CodexHome:      os.Getenv("CODEX_HOME"),
		OpenCodeConfig: os.Getenv("OPENCODE_CONFIG"),
		XDGConfigHome:  os.Getenv("XDG_CONFIG_HOME"),
		GrokHome:       programs.ByID(programs.IDGrok).SettingsFolderSet(home),
	}
}

func cachedWorktrees(f func(context.Context, string) []string) func(context.Context, string) []string {
	if f == nil {
		return nil
	}
	var mu sync.Mutex
	seen := map[string][]string{}
	return func(ctx context.Context, dir string) []string {
		mu.Lock()
		defer mu.Unlock()
		if got, ok := seen[dir]; ok {
			return got
		}
		got := f(ctx, dir)
		seen[dir] = got
		return got
	}
}

const mcpValueLimit = 4096

func importPrograms(imp mcpview.ImportServer) string { return strings.Join(imp.Programs(), ", ") }

func importPlaces(imp mcpview.ImportServer) string { return strings.Join(imp.WhereFound(), "; ") }

func (s *State) mcpImportRows(rows []mcpRow) []mcpRow {
	tab := &s.page.mcp
	head := "Other programs' own (read only)"
	for _, imp := range tab.imports {
		r := ui.SettingsRow{Text: mcpview.Visible(imp.Name) + " (" + importPrograms(imp) + ")", Head: head, Dim: true}
		head = ""
		rows = append(rows, mcpRow{kind: mcpRowImport, imp: imp, row: r})
	}
	return rows
}

func importable(imp mcpview.ImportServer) (workspace.MCPDef, error) {
	if imp.Problem != "" {
		return workspace.MCPDef{}, mcpError(imp.Problem)
	}
	return workspace.ParseMCPDef(imp.Def)
}

func (s *State) importDetail(imp mcpview.ImportServer) ui.SettingsDetail {
	d := ui.SettingsDetail{
		Title: mcpview.Visible(imp.Name) + " (" + importPrograms(imp) + ")",
		Value: importPlaces(imp),
		Explain: "Arbor only reads " + plural(len(imp.Places), "file", "files") + ": " + importPrograms(imp) + ", and never writes them. Taking it over copies it into Arbor's list in the form Claude Code takes, saved off; a value written out in the file is not copied, and turning it on asks for it. " +
			"The program keeps its own copy.",
		Keys: "t takes it over into Arbor's list (saved off)",
	}
	def, err := importable(imp)
	if err != nil {
		d.Problem = "Arbor can't take it over: " + mcpview.Visible(err.Error())
		d.Keys = "read only"
		return d
	}
	d.Extra = mcpview.ServerLines(imp.Name, def, importPrograms(imp)+"'s", nil)
	if want := mcpview.ValuesToEnter(def, imp.Emptied); len(want) > 0 {
		d.Extra = append(d.Extra, "      values to enter: "+mcpview.Visible(strings.Join(want, ", ")))
	}
	for _, n := range imp.Notes {
		d.Extra = append(d.Extra, "      "+mcpview.Visible(n))
	}
	if s.mcpHas(imp.Name) {
		d.Problem = "Arbor's list has a server called " + mcpview.Visible(imp.Name) + " already"
		d.Keys = "read only"
	}
	return d
}

func (s *State) mcpDir() string { return filepath.Dir(s.page.mcp.cfg.Path) }

func (s *State) mcpPending(sv workspace.MCPServer) []string {
	if s.page.mcp.cfg.Path == "" {
		return nil
	}
	return mcpview.PendingSlots(s.mcpDir(), sv.Name, sv.Def)
}

func (s *State) mcpRememberImport(o mcpOpen) error {
	if len(o.imp.Emptied) == 0 || s.page.mcp.cfg.Path == "" {
		return nil
	}
	return mcpview.RememberPending(s.mcpDir(), o.name, o.def, o.imp.Emptied)
}

func (s *State) MCPAddValues() bool {
	return s.MCPAddOpen() && s.page.mcp.open.stage == addValues
}

func (o mcpOpen) importedFrom() string {
	if o.imp == nil {
		return ""
	}
	return " (from " + importPrograms(*o.imp) + ")"
}

func (s *State) mcpImportStill(shown mcpview.ImportServer) bool {
	for _, imp := range s.page.mcp.imports {
		if imp.Name == shown.Name && bytes.Equal(imp.Def, shown.Def) {
			return true
		}
	}
	return false
}

func (s *State) mcpStartImport(h Host, imp mcpview.ImportServer) {
	tab := &s.page.mcp
	if s.mcpHas(imp.Name) {
		h.Notice("Arbor's list has a server called " + mcpview.Visible(imp.Name) + " already: nothing to take over")
		return
	}
	def, err := importable(imp)
	if err != nil {
		h.Notice("Arbor can't take " + mcpview.Visible(imp.Name) + " over: " + mcpview.Visible(err.Error()))
		return
	}
	target := workspace.MCPEntry{Off: true, Server: def.Given}
	if imp.UserLevel() {
		target.All = true
	} else if ids := imp.ProjectIDs(); len(ids) > 0 {
		target.Projects = map[string]bool{}
		for _, id := range ids {
			target.Projects[id] = true
		}
	}
	o := mcpOpen{ask: askTakeOver, name: imp.Name, def: def, target: target, imp: &imp, clash: tab.clash[imp.Name]}
	if len(o.clash) > 0 {
		o.warn = append(o.warn, mcpview.ClashWarning(imp.Name, o.clash))
	}
	if want := mcpview.ValuesToEnter(def, imp.Emptied); len(want) > 0 {
		o.warn = append(o.warn, "Values written out in the file are left empty: "+mcpview.Visible(strings.Join(want, ", "))+". Turning it on asks for them.")
	}
	for _, p := range imp.Places {
		if p.Folder != "" {
			o.warn = append(o.warn, "It is in a file of the repository ("+mcpview.Visible(p.Path)+"): once it is in Arbor's list, Arbor's agents get it without "+p.Program+" asking.")
			break
		}
	}
	o.warn = append(o.warn, "Found in "+importPlaces(imp)+".")
	s.mcpOpenQuestion(o)
}

func (s *State) mcpStartValues(sv workspace.MCPServer, target workspace.MCPEntry, want []string) {
	tab := &s.page.mcp
	tab.mode, tab.scroll, tab.drawn = mcpAdd, 0, false
	tab.open = mcpOpen{name: sv.Name, entry: sv.MCPEntry, def: sv.Def, target: target, stage: addValues, want: want, got: map[string]string{}}
}

func (s *State) handleMCPValueKey(h Host, msg tea.KeyMsg) tea.Cmd {
	tab := &s.page.mcp
	o := &tab.open
	switch {
	case msg.Type == tea.KeyEsc:
		tab.mode, tab.open, tab.drawn = mcpBrowse, mcpOpen{}, false
		h.Notice("Nothing changed")
	case msg.Type == tea.KeyEnter:
		s.mcpValueNext(h)
	case msg.Type == tea.KeyBackspace:
		if n := len(o.typed); n > 0 {
			o.size -= utf8.RuneLen(o.typed[n-1])
			o.typed = o.typed[:n-1]
		}
	case msg.Type == tea.KeyCtrlU:
		o.typed, o.size, o.tooBig = nil, 0, false
	case msg.Type == tea.KeySpace:
		s.mcpValueType(' ')
	case msg.Type == tea.KeyRunes && !msg.Alt:
		s.mcpValueType(msg.Runes...)
	}
	return nil
}

func (s *State) mcpValueType(rs ...rune) {
	o := &s.page.mcp.open
	for _, r := range rs {
		if r == '\n' || r == '\r' || r == 0 {
			continue
		}
		if len(o.typed) >= mcpValueLimit {
			o.tooBig = true
			return
		}
		o.size += utf8.RuneLen(r)
		o.typed = append(o.typed, r)
	}
}

func (s *State) mcpValueNext(h Host) {
	tab := &s.page.mcp
	o := &tab.open
	if len(o.typed) > 0 {
		o.got[o.want[o.at]] = string(o.typed)
	}
	o.typed, o.size, o.tooBig = nil, 0, false
	o.at++
	if o.at < len(o.want) {
		return
	}
	s.mcpValuesDone(h)
}

func (s *State) mcpValuesDone(h Host) {
	tab := &s.page.mcp
	o := tab.open
	tab.mode, tab.open, tab.drawn = mcpBrowse, mcpOpen{}, false
	if len(o.got) > 0 {
		raw, err := mcpview.FillValues(o.def, o.got)
		if err == nil {
			err = h.Workspace().ChangeMCP(func(doc *workspace.MCPDoc) error {
				doc.By = "the MCP tab: values"
				cur, ok := workspace.MCPPlacement(doc.Servers[o.name])
				if !ok || !sameServer(cur, o.entry, o.def) {
					return mcpError("the list changed; look again")
				}
				cur.Projects = maps.Clone(cur.Projects)
				cur.Server = raw
				return doc.Put(o.name, cur)
			})
		}
		s.loadArborList(h)
		if err != nil {
			h.Notice("Nothing changed: " + mcpview.Visible(err.Error()))
			return
		}
	}
	for _, sv := range tab.cfg.Servers {
		if sv.Name == o.name {
			s.mcpAskOnChecked(sv, o.target)
			return
		}
	}
	h.Notice("Arbor's list changed under the box; look again. Nothing changed.")
}

func (s *State) mcpValuesDetail() ui.SettingsDetail {
	o := s.page.mcp.open
	d := ui.SettingsDetail{Tabs: tabNames, Current: int(TabMCP), Problem: o.refused}
	d.Title = "Values to enter for " + mcpview.Visible(o.name)
	at := min(o.at, len(o.want)-1)
	d.Explain = "Type the value of " + mcpview.Visible(o.want[at]) + " (" + strconv.Itoa(at+1) + " of " + strconv.Itoa(len(o.want)) + "). It was written out in another program's file, so Arbor did not copy it. What you type is not shown. Enter keeps it and goes on; Enter with nothing typed leaves it empty, and the next turn-on asks again."
	d.Extra = []string{"typed: " + plural(len(o.typed), "character", "characters")}
	if o.tooBig {
		d.Problem = "That is too long to be a value; the rest was not taken."
	}
	d.Keys = "↵ keeps it · Ctrl+U clears · Esc cancels, nothing is saved"
	return d
}
