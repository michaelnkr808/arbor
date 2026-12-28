package settingsview

import (
	"errors"
	"maps"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const mcpAddRowText = "Add a server: press a"

const mcpAddExplain = "Press a here, or Enter on this row, and paste the server's JSON. Arbor then shows what it would run, with secrets hidden, and asks y/n before anything is saved. In a terminal the same thing is: arbor mcp add NAME < server.json"

const mcpAddLimit = 256 << 10

const PasteTailNotice = "Keys that came right behind a paste were not taken"

func (s *State) PasteTail(msg tea.KeyMsg) bool {
	tab := &s.page.mcp
	if tab.addKeyAt.IsZero() || msg.String() == "ctrl+c" || tab.mode == mcpAdd || (tab.mode == mcpAsk && tab.open.ask == askAdd) {
		return false
	}
	if MCPNow().Sub(tab.addKeyAt) < mcpTailGap {
		tab.addKeyAt = MCPNow()
		return true
	}
	return false
}

func (s *State) MCPAddNaming() bool {
	return s.MCPAddOpen() && s.page.mcp.open.stage == addName
}

func (s *State) MCPAddOpen() bool {
	return s.page.tab == TabMCP && s.page.mcp.mode == mcpAdd
}

func (s *State) OnMCPList() bool {
	return s.page.tab == TabMCP && s.page.mcp.mode == mcpBrowse && !s.page.search.open
}

func (s *State) mcpStartAdd() {
	tab := &s.page.mcp
	tab.mode, tab.open, tab.scroll, tab.drawn = mcpAdd, mcpOpen{}, 0, false
}

func (s *State) handleMCPAddKey(h Host, msg tea.KeyMsg) tea.Cmd {
	tab := &s.page.mcp
	o := &tab.open
	tab.addKeyAt = MCPNow()
	if o.stage == addValues {
		return s.handleMCPValueKey(h, msg)
	}
	if tab.enterPending && msg.Type != tea.KeyEsc {
		tab.enterPending = false
		s.mcpAddType('\n')
	}
	tab.enterPending = false
	if o.stage == addName && (msg.Paste || len(msg.Runes) > 1) {
		s.mcpAddNameTyped(msg.Runes)
		return nil
	}
	switch msg.Type {
	case tea.KeyEsc:
		tab.mode, tab.open, tab.drawn = mcpBrowse, mcpOpen{}, false
		h.Notice("Nothing changed")
	case tea.KeyEnter:
		if o.stage == addName {
			if s.mcpNameTail() {
				return nil
			}
			s.mcpAddSubmit(h)
			return nil
		}
		tab.enterPending = true
		tab.addSeq++
		seq := tab.addSeq
		return tea.Tick(mcpEnterGap, func(time.Time) tea.Msg { return MCPMsg{mcpAddEnterMsg{seq: seq}} })
	case tea.KeyBackspace:
		if n := len(o.typed); n > 0 {
			o.size -= utf8.RuneLen(o.typed[n-1])
			o.typed = o.typed[:n-1]
		}
		o.refused = ""
	case tea.KeyCtrlU:
		o.typed, o.size, o.tooBig, o.refused = nil, 0, false, ""
	case tea.KeySpace:
		s.mcpAddType(' ')
	case tea.KeyTab:
		s.mcpAddType('\t')
	case tea.KeyRunes:
		if !msg.Alt {
			s.mcpAddType(msg.Runes...)
		}
	default:
		// no other key is text
	}
	return nil
}

func (s *State) mcpAddTypes(k tea.KeyMsg) bool {
	switch k.Type {
	case tea.KeyBackspace, tea.KeyCtrlU, tea.KeySpace:
		return true
	case tea.KeyRunes:
		return !k.Alt
	case tea.KeyEnter, tea.KeyTab:
		stage := s.page.mcp.open.stage
		return stage != addName && stage != addValues
	default:
		return false
	}
}

type mcpAddEnterMsg struct{ seq int }

var mcpEnterGap = common.BurstGap

var mcpTailGap = common.BurstGap

const mcpNameWords = "Not taken: a server's name is letters, digits, _ and -, at most 64."

func validNameRune(r rune) bool {
	return r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-')
}

func (s *State) mcpNameTail() bool {
	o := &s.page.mcp.open
	if !o.nameRefusedAt.IsZero() && MCPNow().Sub(o.nameRefusedAt) < mcpTailGap {
		o.nameRefusedAt = MCPNow()
		o.refused = mcpNameWords
		return true
	}
	return false
}

func (s *State) mcpAddNameTyped(rs []rune) {
	o := &s.page.mcp.open
	ok := len(o.typed)+len(rs) <= 64 && !s.mcpNameTail()
	for _, r := range rs {
		ok = ok && validNameRune(r)
	}
	if !ok {
		o.nameRefusedAt = MCPNow()
		o.refused = mcpNameWords
		return
	}
	o.refused = ""
	o.typed = append(o.typed, rs...)
}

func (s *State) mcpAddType(rs ...rune) {
	o := &s.page.mcp.open
	if o.stage == addName {
		s.mcpAddNameTyped(rs)
		return
	}
	o.refused = ""
	for _, r := range rs {
		if o.size+utf8.RuneLen(r) > mcpAddLimit {
			o.tooBig = true
			return
		}
		o.size += utf8.RuneLen(r)
		o.typed = append(o.typed, r)
	}
}

func mcpAddWhy(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "no server definition"):
		return "there is no server definition in it"
	case strings.Contains(msg, "can't be read"):
		return "it is not one JSON object"
	case strings.Contains(msg, "is not an object"):
		return "its mcpServers is not an object"
	case strings.Contains(msg, "there is no server in it"):
		return "there is no server in it"
	case strings.Contains(msg, "defines"):
		return "it defines more than one server, or none that can be taken: add them one at a time"
	case strings.Contains(msg, "can't be a server's name"):
		return "a server's name is letters, digits, _ and -, at most 64"
	}
	return "its definition has a field or a value Arbor can't pass on (docs/reference/mcp.md lists the fields it takes)"
}

func (s *State) mcpAddRefuse(why string, keep bool) {
	o := &s.page.mcp.open
	o.refused = "Not added: " + mcpview.Visible(why) + ". Nothing was saved."
	if !keep {
		o.typed, o.size, o.tooBig = nil, 0, false
	}
}

func (s *State) handleMCPAddEnter(h Host, seq int) {
	tab := &s.page.mcp
	if tab.mode == mcpAdd && tab.enterPending && tab.addSeq == seq {
		tab.enterPending = false
		s.mcpAddSubmit(h)
	}
}

func (s *State) mcpAddSubmit(h Host) {
	o := &s.page.mcp.open
	text, name := string(o.typed), ""
	if o.stage == addName {
		text, name = o.text, strings.TrimSpace(string(o.typed))
		if name == "" {
			o.refused = "Type a name for the server first: letters, digits, _ and -, at most 64."
			return
		}
	}
	if o.tooBig {
		s.mcpAddRefuse("that is too large to be one server's definition", false)
		return
	}
	name, def, err := mcpview.ParseEntry(text, name)
	switch {
	case errors.Is(err, mcpview.ErrNoName):
		o.text, o.typed, o.size, o.stage, o.refused = text, nil, 0, addName, ""
	case err != nil:
		s.mcpAddRefuse(mcpAddWhy(err), false)
	default:
		s.mcpAddCheck(name, def)
	}
}

func (s *State) mcpAddCheck(name string, def workspace.MCPDef) {
	tab := &s.page.mcp
	switch {
	case tab.cfg.Refused != "":
		s.mcpAddRefuse("Arbor's list is refused ("+tab.cfg.Refused+"), so it is left as it is; fix it first", true)
		return
	case tab.cfg.Twice != "":
		s.mcpAddRefuse("mcp.json gives a name twice ("+tab.cfg.Twice+"); remove one copy by hand first", true)
		return
	case tab.reading == mcpReadWanted || tab.reading == mcpReadRunning:
		s.mcpAddRefuse("Arbor is still reading Claude Code's servers and can't yet tell whether Claude Code uses that name; press Enter again in a moment", true)
		return
	case len(tab.problems) > 0:
		s.mcpAddRefuse("Arbor can't tell whether Claude Code already uses that name ("+strings.Join(tab.problems, "; ")+"); press Enter to try again", true)
		return
	case len(tab.clash[name]) > 0:
		s.mcpAddRefuse("Claude Code already has a server with that name ("+strings.Join(tab.clash[name], "; ")+"); two definitions under one name make Claude pick one without saying which, so give this one another name", false)
		return
	}
	q := mcpOpen{ask: askAdd, name: name, def: def, target: workspace.MCPEntry{Server: def.Given}}
	for _, sv := range tab.cfg.Servers {
		if sv.Name == name {
			q.replaces, q.entry, q.oldDef = true, sv.MCPEntry, sv.Def
			q.target = sv.MCPEntry
			q.target.Projects = maps.Clone(sv.Projects)
			q.target.Server = def.Given
		}
	}
	if !q.replaces && s.mcpHas(name) {
		s.mcpAddRefuse("Arbor's list has an entry with that name that Arbor can't read; fix or remove it by hand first", false)
		return
	}
	s.mcpOpenQuestion(q)
}

func (s *State) mcpAddStale() bool {
	o := s.page.mcp.open
	for _, sv := range s.page.mcp.cfg.Servers {
		if sv.Name == o.name {
			return !o.replaces || !sameServer(sv.MCPEntry, o.entry, o.oldDef)
		}
	}
	return o.replaces || s.mcpHas(o.name)
}

func (s *State) mcpAddYes(h Host) {
	o := s.page.mcp.open
	err := h.Workspace().ChangeMCP(func(doc *workspace.MCPDoc) error {
		doc.By = "the MCP tab: a, then y"
		raw, now := doc.Servers[o.name]
		if now != o.replaces {
			return mcpError("the list changed; look again")
		}
		if now {
			cur, ok := workspace.MCPPlacement(raw)
			if !ok || !sameServer(cur, o.entry, o.oldDef) {
				return mcpError("the list changed; look again")
			}
		}
		return doc.Put(o.name, o.target)
	})
	names := s.page.mcp.names
	done, where := "Added", mcpview.WhereOn(o.target, names)
	if o.replaces {
		done = "Replaced"
	}
	said := done + " " + mcpview.Visible(o.name) + " (" + where + "). "
	if mcpview.IsOn(o.target, names) {
		said += mcpGetsNow
	} else {
		said += "It stays off: agents Arbor starts don't get it until it is turned on (w chooses where it goes)."
	}
	s.mcpDone(h, err, said)
	if err == nil {
		s.mcpCursorTo("arbor\x00" + o.name)
	}
}

func addServerLines(name string, def workspace.MCPDef, where string) []string {
	left := len(def.LeftOut)
	def.LeftOut = nil
	lines := mcpview.ServerLines(name, def, where, nil)
	if left > 0 {
		lines = append(lines, "      "+plural(left, "field Arbor does not know is left out", "fields Arbor does not know are left out")+": Claude Code does not document them, so Claude never gets them")
	}
	return lines
}

func (s *State) mcpAddAskParts() (body []string, question string) {
	tab := &s.page.mcp
	o := tab.open
	name := mcpview.Visible(o.name)
	where := "saved off: w chooses where it goes once it is added"
	verb := "Add"
	if o.replaces {
		verb = "Replace"
		where = mcpview.WhereOn(o.target, tab.names)
		body = append(body, "Arbor's list has a server called "+name+" already ("+mcpview.WhereOn(o.entry, tab.names)+"). Replacing it keeps where it is on.", "What it runs now:")
		for _, l := range addServerLines(o.name, o.oldDef, mcpview.WhereOn(o.entry, tab.names)) {
			body = append(body, "  "+l)
		}
		body = append(body, "What it would run:")
	}
	body = append(body, addServerLines(o.name, o.def, where)...)
	shown := mcpview.Describe(o.def)
	if shown.Odd > 0 {
		body = append(body, plural(shown.Odd, "odd character is shown as an escape", "odd characters are shown as escapes")+".")
	}
	hiddenN := shown.Hidden
	if o.replaces {
		hiddenN += mcpview.Describe(o.oldDef).Hidden
	}
	hidden := "Nothing is hidden above."
	if hiddenN > 0 {
		hidden = plural(hiddenN, "value is hidden above.", "values are hidden above.")
	}
	ask := verb + " " + name + " to Arbor's list, saved off? "
	if o.replaces {
		ask = verb + " " + name + " in Arbor's list? "
	}
	if o.shown {
		body = append(body, "The whole new definition, as Claude gets it:")
		for _, l := range mcpview.Unmasked(o.def) {
			body = append(body, "  "+l)
		}
		return body, ask + "y/n"
	}
	return body, ask + hidden + " y/n, or s to see everything first"
}

func (s *State) mcpAddDetail() ui.SettingsDetail {
	o := s.page.mcp.open
	if o.stage == addValues {
		return s.mcpValuesDetail()
	}
	d := ui.SettingsDetail{Tabs: tabNames, Current: int(TabMCP), Problem: o.refused}
	if o.stage == addName {
		d.Title = "Name the server"
		d.Explain = "What you pasted has no name in it. Type one: letters, digits, _ and -, at most 64."
		d.Input = "> " + string(o.typed) + "█"
		d.Keys = "↵ checks the name · Esc cancels, nothing is saved"
		d.Extra = []string{d.Input}
		d.Input = ""
		return d
	}
	d.Title = "Add a server"
	d.Explain = "Paste the server's JSON: a whole {\"mcpServers\": {...}} block, {\"name\": {...}}, or just the definition (then it asks for a name). What you paste is not shown, so a key in it never appears; the next screen shows what it would run, with secrets hidden, and asks y/n before anything is saved."
	d.Input = "nothing pasted yet"
	if n := len(o.typed); n > 0 {
		text := strings.ReplaceAll(strings.ReplaceAll(string(o.typed), "\r\n", "\n"), "\r", "\n")
		lines := strings.Count(text, "\n") + 1
		d.Input = "pasted: " + plural(lines, "line", "lines") + ", " + strconv.Itoa(n) + " characters"
	}
	d.Keys = "↵ checks it · Ctrl+U clears · Esc cancels, nothing is saved"
	d.Extra = []string{d.Input}
	d.Input = ""
	return d
}
