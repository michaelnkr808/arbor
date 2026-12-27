package settingsview

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/michaelnkr808/arbor/internal/programs"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the MCP tab of the Settings page (docs/reference/mcp.md).
//
// The idea in plain words: Arbor keeps its own list of MCP servers (mcp.json
// in its home, on this computer) and hands each Claude agent it starts the
// ones that are on for its project. This tab shows that list the way "arbor
// mcp" prints it, lets you turn a server off or on, choose where it goes, or
// remove it, and shows Claude Code's own servers, read only, with a way to
// take one over into Arbor's list, or to add a new one by pasting its JSON
// (mcp_add.go). Every change goes through the same workspace functions
// "arbor mcp" uses (ChangeMCP, and Put, ChangeEntry or Remove inside it), and
// reaches agents started from now on. Arbor never edits Claude Code's own
// files.
//
// Three rules keep a y/n honest. Every turn-on is a y/n that names where the
// server will run and shows what it runs. A question is answered only while
// it is on screen: it is pinned to the bottom of the pane, the lines above
// it scroll, and when the pane is too small for it no answer is taken. And a
// question keeps what it showed: when the list under it changes, it closes,
// and nothing is saved.
//
// Claude Code's files are read in the background with a time limit (they can
// be large, and git is asked for each project's worktrees), so the tab never
// waits for them; Arbor's own list is read at once.

// mcpMode is what the tab is doing.
type mcpMode int

const (
	mcpBrowse mcpMode = iota // the list
	mcpPick                  // choosing where a server goes
	mcpAsk                   // a y/n question is open
	mcpAdd                   // the box for a pasted server definition is open
)

// mcpQuestion is which y/n is open.
type mcpQuestion int

const (
	askRemove   mcpQuestion = iota // remove a server from Arbor's list
	askTakeOver                    // copy one of Claude's servers into Arbor's list
	askOn                          // turn a server on, or put it somewhere new
	askRestart                     // restart the agents that keep an old list (mcp_old.go)
	askAdd                         // add a pasted server to Arbor's list, or replace the one of that name
)

type addStage int

const (
	addPaste addStage = iota // the definition is being pasted
	addName                  // the definition has no name: one is being typed
	addValues
)

// mcpChoice is one line of the picker: where a server can go.
type mcpChoice struct {
	label    string
	all      bool
	projects map[string]bool
}

// mcpOpen is the open pick or question: everything it shows, as it was when
// it opened, so the answer is to exactly that.
type mcpOpen struct {
	ask  mcpQuestion
	name string
	// entry is Arbor's server as the question showed it (remove, on, pick),
	// def its checked definition.
	entry workspace.MCPEntry
	def   workspace.MCPDef
	// target is where the server goes when the answer is y (askOn).
	target workspace.MCPEntry
	// choices and pick are the picker's lines and cursor.
	choices []mcpChoice
	pick    int
	// claude is the server a take-over copies; clash where Claude's files
	// used the name when the question opened.
	claude mcpview.ClaudeServer
	clash  []string
	warn   []string // the warnings the question shows
	shown  bool     // s was pressed: the whole definition is on screen
	// restart are the agents a restart question (askRestart) named for a
	// restart, the only ones y restarts; left the ones it leaves alone, with
	// why.
	restart []MCPAgent
	left    []MCPLeft
	typed   []rune
	size    int

	nameRefusedAt time.Time
	text          string
	stage         addStage
	refused       string
	tooBig        bool
	replaces      bool
	oldDef        workspace.MCPDef

	imp  *mcpview.ImportServer
	want []string
	got  map[string]string
	at   int
}

// mcpReading is where the read of Claude Code's files is.
type mcpReading int

const (
	mcpReadIdle    mcpReading = iota // nothing asked
	mcpReadWanted                    // the next Cmd starts a read
	mcpReadRunning                   // a read is under way, inside its time limit
	mcpReadSlow                      // a read is past its time limit and still going
	mcpReadDone                      // the last read answered
)

// mcpTab is the tab's state: the lists as last read, and an open pick or
// question.
type mcpTab struct {
	cfg      workspace.MCPConfig
	projects []workspace.Project
	names    map[string]string // project names by id
	home     string            // the owner's home folder, for Claude's files

	theirs   []mcpview.ClaudeServer
	imports  []mcpview.ImportServer
	impProbs []string
	signIn   mcpview.SignIn
	problems []string            // what of Claude's files could not be read
	clash    map[string][]string // where Claude's files define each name
	reading  mcpReading
	readSeq  int64 // the read whose answer counts (mcpReads)

	ws    Workspace // where Arbor's list was last read from
	stamp string    // mcp.json's size and time then, to see a change made elsewhere
	// old are the running Claude agents that keep an old list of Arbor's
	// servers, as the shell last said (mcp_old.go).
	old []MCPAgent

	mode   mcpMode
	open   mcpOpen
	scroll int  // the first line of the question's body on screen
	drawn  bool // the open question was on screen in the last frame
	// shownAt is when the open question came on screen (drawn became true).
	shownAt time.Time

	enterPending bool
	addSeq       int
	addKeyAt     time.Time
}

// claudeConfigDir is CLAUDE_CONFIG_DIR, where Claude Code keeps .claude.json
// when it is set (a variable so a test can point it at a sandbox).
var claudeConfigDir = func() string { return os.Getenv("CLAUDE_CONFIG_DIR") }

// mcpClaudeLook reads Claude Code's own servers; git is stopped when its
// context ends, a file read is not (a variable so a test can make it slow).
var mcpClaudeLook = mcpview.ClaudeLookWithin

// mcpWorktrees are a project's other checked-out folders (git worktree list).
var mcpWorktrees = mcpview.GitWorktreesWithin

// mcpAnswerHold is how long a question is on screen before a y counts: a y
// typed with the key that opened it (Space then y, quickly) answers a
// question nobody read. 300 ms is under a person's reading time and over
// two keys typed in a row.
var mcpAnswerHold = common.AnswerHold

// MCPNow is the clock of the hold (a variable so a test can move it).
var MCPNow = time.Now

// mcpReadLimit is how long reading Claude Code's files may take before the
// tab says they are not answering. The read goes on: its answer is used
// when it lands, if no newer read was asked for.
var mcpReadLimit = 4 * time.Second

// mcpGitLimit is how long git worktree list may take for all the projects
// of one read; git is stopped then (a read of a file can't be).
var mcpGitLimit = 15 * time.Second

// mcpAfter is the clock of the time limit (a variable so a test can say when
// the limit passes).
var mcpAfter = time.After

// mcpRunning is the read of Claude Code's files under way (its number in
// mcpReads), 0 for none; mcpSlow is the read that is past its limit. They
// outlive the tab: coming back to the tab while a read runs waits for that
// read instead of starting another, so at most one read is outstanding, even
// one stuck on a file that does not answer.
var mcpRunning, mcpSlow atomic.Int64

// mcpSlowText is what the tab says while a read is past its limit.
const mcpSlowText = "Claude Code's files are not answering (the read is past its time limit), so none of its servers is shown yet; they show here when the read ends"

// ShowMCP switches to the MCP tab (":mcp" opens it) and reads the lists.
func (s *State) ShowMCP(h Host) {
	s.page.tab = TabMCP
	h.ResetMotion()
	s.reloadMCPTab(h)
}

// reloadMCPTab reads Arbor's list at once (as a start does: a list others
// can read is made private, and a note says so) and the projects, and asks
// for a read of Claude Code's files in the background. It ends any pick or
// question.
func (s *State) reloadMCPTab(h Host) {
	tab := &s.page.mcp
	s.loadArborList(h)
	tab.mode, tab.open, tab.drawn = mcpBrowse, mcpOpen{}, false
	tab.home = h.UserHome()
	tab.reading = mcpReadWanted
	s.page.cursors[TabMCP] = common.ClampTo(s.page.cursors[TabMCP], s.mcpCount())
}

// loadArborList reads Arbor's own list and the projects.
func (s *State) loadArborList(h Host) {
	tab := &s.page.mcp
	ws := h.Workspace()
	tab.ws = ws
	tab.cfg = ws.LoadMCP()
	tab.stamp = mcpStamp(tab.cfg.Path)
	s.readSignIn()
	tab.projects, _ = ws.ListProjects()
	tab.names = map[string]string{}
	for _, p := range tab.projects {
		tab.names[p.ID] = p.Name
	}
	s.refreshMCPOld(h, true) // the list may have changed: work out again what the agents would get
}

func (s *State) readSignIn() {
	tab := &s.page.mcp
	tab.signIn = mcpview.SignIn{}
	if tab.cfg.Path != "" {
		tab.signIn = mcpview.LoadSignIn(s.mcpDir())
	}
}

// MCPMsg carries an answer of the MCP tab's background work to Update: the
// shell hands every one to Settings, whichever view is showing.
type MCPMsg struct{ msg tea.Msg }

// mcpReads counts the reads of Claude Code's files of this run. The count
// outlives the tab (opening Settings starts the tab afresh), so the answer
// of a read started before a reopen never passes for a newer one.
var mcpReads atomic.Int64

// mcpReadMsg is the answer of a read of Claude Code's files.
type mcpReadMsg struct {
	seq      int64
	slow     bool    // the read is past its time limit; rest waits for its answer
	rest     tea.Cmd // (slow) the rest of the wait
	theirs   []mcpview.ClaudeServer
	problems []string
	imports  []mcpview.ImportServer
	impProbs []string
}

// mcpReadCmd starts the read of Claude Code's files when one is wanted, off
// the Update loop, with a time limit. nil otherwise.
func (s *State) mcpReadCmd() tea.Cmd {
	tab := &s.page.mcp
	var changed tea.Cmd
	if s.page.tab == TabMCP && tab.ws != nil {
		if now := mcpStamp(tab.cfg.Path); now != tab.stamp {
			tab.stamp = now
			changed = func() tea.Msg { return MCPMsg{mcpListChangedMsg{}} }
		}
	}
	var read tea.Cmd
	if tab.reading == mcpReadWanted {
		read = s.mcpReadStart()
	}
	switch {
	case changed == nil:
		return read
	case read == nil:
		return changed
	}
	return tea.Batch(changed, read)
}

// mcpStamp is the size and time of mcp.json, "" when it is not there: a
// change made elsewhere (arbor mcp, another window) changes it.
func mcpStamp(path string) string {
	if path == "" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return strconv.FormatInt(info.Size(), 10) + "/" + strconv.FormatInt(info.ModTime().UnixNano(), 10)
}

// mcpListChangedMsg says mcp.json changed since the tab read it.
type mcpListChangedMsg struct{}

// handleMCPListChanged reads Arbor's list again after a change made
// elsewhere. An open pick or question about a server the change touched
// closes, saving nothing.
func (s *State) handleMCPListChanged(h Host) {
	tab := &s.page.mcp
	keep := s.mcpRowKey()
	s.loadArborList(h)
	s.mcpCursorTo(keep)
	if tab.mode == mcpBrowse {
		if len(tab.old) > 0 {
			h.Notice("Arbor's list was changed elsewhere. " + mcpOldWords(tab.old))
		}
		return
	}
	o := tab.open
	stale := false
	switch {
	case tab.mode == mcpAdd:
		return
	case tab.mode == mcpAsk && o.ask == askAdd:
		stale = s.mcpAddStale()
	case tab.mode == mcpAsk && o.ask == askTakeOver:
		stale = s.mcpHas(o.name)
	default:
		stale = true
		for _, sv := range tab.cfg.Servers {
			if sv.Name == o.name {
				stale = !sameServer(sv.MCPEntry, o.entry, o.def)
			}
		}
	}
	if stale {
		tab.mode, tab.open, tab.drawn = mcpBrowse, mcpOpen{}, false
		h.Notice("Arbor's list changed under the question; look again. Nothing changed.")
	}
}

// mcpReadStart is the background read of Claude Code's files.
//
// A read already under way (asked for on an earlier visit) is waited for
// instead: its answer counts for this visit too. The command answers once
// the read ends, or at the time limit with a "slow" message that carries the
// rest of the wait, so the read's late answer is still used.
func (s *State) mcpReadStart() tea.Cmd {
	tab := &s.page.mcp
	if seq := mcpRunning.Load(); seq != 0 {
		tab.readSeq, tab.reading = seq, mcpReadRunning
		if mcpSlow.Load() == seq {
			tab.reading, tab.theirs, tab.clash, tab.problems = mcpReadSlow, nil, nil, []string{mcpSlowText}
			tab.imports, tab.impProbs = nil, nil
		}
		return nil
	}
	tab.reading = mcpReadRunning
	tab.readSeq = mcpReads.Add(1)
	seq, dir, home := tab.readSeq, claudeConfigDir(), tab.home
	mcpRunning.Store(seq)
	projects := append([]workspace.Project(nil), tab.projects...)
	look, worktrees, limit, gitLimit, after := mcpClaudeLook, mcpWorktrees, mcpReadLimit, mcpGitLimit, mcpAfter
	importLook, importEnv := mcpImportLook, mcpImportEnv(home)
	return func() tea.Msg {
		done := make(chan tea.Msg, 1)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), gitLimit)
			defer cancel()
			wt := cachedWorktrees(worktrees)
			theirs, problems := look(ctx, dir, home, projects, wt)
			imports, impProbs := importLook(ctx, importEnv, projects, wt, theirs)
			mcpRunning.CompareAndSwap(seq, 0)
			mcpSlow.CompareAndSwap(seq, 0)
			done <- MCPMsg{mcpReadMsg{seq: seq, theirs: theirs, problems: problems, imports: imports, impProbs: impProbs}}
		}()
		select {
		case msg := <-done:
			return msg
		case <-after(limit):
			mcpSlow.Store(seq)
			return MCPMsg{mcpReadMsg{seq: seq, slow: true, rest: func() tea.Msg { return <-done }}}
		}
	}
}

// handleMCPRead takes a read's answer. A question about one of Claude's
// servers, or one that warned about Claude's copy, closes when the answer
// changes what it showed: it saves nothing, and says to look again.
func (s *State) handleMCPRead(h Host, msg mcpReadMsg) tea.Cmd {
	tab := &s.page.mcp
	if msg.slow {
		// Past the limit: say so, and go on waiting for the answer. The wait
		// goes on whatever the tab shows now: the answer still counts if it
		// is of the read the tab waits for.
		if msg.seq == tab.readSeq && tab.reading == mcpReadRunning {
			keep := s.mcpRowKey()
			tab.reading, tab.theirs, tab.clash, tab.problems = mcpReadSlow, nil, nil, []string{mcpSlowText}
			tab.imports, tab.impProbs = nil, nil
			s.mcpCursorTo(keep)
		}
		return msg.rest
	}
	if msg.seq != tab.readSeq {
		return nil // an older read: a newer one counts
	}
	keep := s.mcpRowKey()
	tab.theirs, tab.problems, tab.reading = msg.theirs, msg.problems, mcpReadDone
	tab.imports, tab.impProbs = msg.imports, msg.impProbs
	tab.clash = mcpview.Clashes(msg.theirs)
	if tab.mode == mcpAsk && s.mcpQuestionStale() {
		tab.mode, tab.open, tab.drawn = mcpBrowse, mcpOpen{}, false
		h.Notice("Claude Code's servers changed under the question; look again. Nothing changed.")
	}
	s.mcpCursorTo(keep)
	return nil
}

// mcpQuestionStale reports whether a new read of Claude's files changes what
// the open question showed.
func (s *State) mcpQuestionStale() bool {
	tab := &s.page.mcp
	o := tab.open
	switch o.ask {
	case askTakeOver:
		if o.imp != nil {
			return !s.mcpImportStill(*o.imp)
		}
		for _, cs := range tab.theirs {
			if cs.Name == o.claude.Name && cs.Scope == o.claude.Scope && cs.Folder == o.claude.Folder {
				return !bytes.Equal(cs.Server, o.claude.Server)
			}
		}
		return true
	case askOn:
		return strings.Join(tab.clash[o.name], "\n") != strings.Join(o.clash, "\n")
	case askAdd:
		return len(tab.clash[o.name]) > 0
	case askRemove, askRestart:
		return false
	}
	return false
}

// mcpRowKind is what a row of the tab is.
type mcpRowKind int

const (
	mcpRowServer mcpRowKind = iota // one of Arbor's servers
	mcpRowClaude                   // one of Claude Code's own
	mcpRowImport
	mcpRowNote // a line to read
	mcpRowOld  // the agents that keep an old list (mcp_old.go)
)

// mcpRow is one row of the tab.
type mcpRow struct {
	kind   mcpRowKind
	server workspace.MCPServer  // mcpRowServer
	claude mcpview.ClaudeServer // mcpRowClaude
	imp    mcpview.ImportServer
	row    ui.SettingsRow // as drawn
	name   string         // the shown name and place (servers), so a
	place  string         // narrow list cuts the name, not the place or the tag
	title  string         // the detail's title (notes)
	detail string         // the detail's text (notes)
	bad    bool           // the note is a problem
}

// key names a row so the cursor can stay on it when rows come and go.
func (r mcpRow) key() string {
	switch r.kind {
	case mcpRowServer:
		return "arbor\x00" + r.server.Name
	case mcpRowClaude:
		return "claude\x00" + r.claude.Scope + "\x00" + r.claude.Folder + "\x00" + r.claude.Name
	case mcpRowImport:
		return "import\x00" + r.imp.Name + "\x00" + string(r.imp.Def)
	case mcpRowNote:
		return "note\x00" + r.title
	case mcpRowOld:
		return "old"
	}
	return ""
}

// mcpRowList are the tab's rows: Arbor's servers, what was left out of the
// list and its notes, Claude Code's own servers, and how to add one.
func (s *State) mcpRowList() []mcpRow {
	tab := &s.page.mcp
	var rows []mcpRow
	note := func(text, detail string, bad bool) {
		rows = append(rows, mcpRow{kind: mcpRowNote, row: ui.SettingsRow{Text: text, Bad: bad, Dim: !bad}, title: text, detail: detail, bad: bad})
	}
	if row, ok := s.mcpOldRow(); ok { // first: what is left to do after a change
		rows = append(rows, row)
	}
	head := "Arbor's servers (this computer)"
	if tab.cfg.Refused != "" {
		note("Refused: "+mcpview.Visible(tab.cfg.Refused), "Arbor passes none of the servers in mcp.json while it is refused. Fix it and every server in it is used again.", true)
		rows[len(rows)-1].row.Head, head = head, ""
	}
	for _, sv := range tab.cfg.Servers {
		name, place := mcpview.Visible(sv.Name), mcpview.WhereOn(sv.MCPEntry, tab.names)
		r := ui.SettingsRow{Text: name + ": " + place, Head: head}
		if tag := mcpview.AlsoTag(mcpview.AlsoPrograms(sv.Name, tab.clash[sv.Name], tab.imports)); tag != "" {
			r.Tag = tag
		}
		head = ""
		rows = append(rows, mcpRow{kind: mcpRowServer, server: sv, row: r, name: name, place: place})
	}
	if len(tab.cfg.Servers) == 0 && tab.cfg.Refused == "" {
		note("No servers yet", programs.With(programs.MCPServers)+" agents Arbor starts get the servers of this list that are on for their project. "+programs.Without(programs.MCPServers), false)
		rows[len(rows)-1].row.Head = head
	}
	for _, why := range tab.cfg.LeftOut {
		note("Left out: "+mcpview.Visible(why), "This entry of mcp.json is not used. Fix it by hand, or remove it and add it again.", true)
	}
	if tab.cfg.Twice != "" {
		note("Given twice: "+mcpview.Visible(tab.cfg.Twice), "Arbor reads the last copy of the name and won't change mcp.json (from here or arbor mcp) until one copy is removed by hand.", true)
	}
	for _, n := range tab.cfg.Notes {
		note("Note: "+mcpview.Visible(n), "", false)
	}
	if tab.cfg.Managed != "" {
		note("A managed-mcp.json is in place", "A managed-mcp.json is in place ("+mcpview.Visible(tab.cfg.Managed)+"): Claude Code refuses extra servers then, so Arbor passes none.", true)
	}
	head = "Claude Code's own (read only)"
	if tab.reading == mcpReadWanted || tab.reading == mcpReadRunning {
		note("Reading Claude Code's servers…", "Arbor reads Claude Code's own files in the background; Arbor's list above works meanwhile.", false)
		rows[len(rows)-1].row.Head, head = head, ""
	}
	for _, cs := range tab.theirs {
		r := ui.SettingsRow{Text: mcpview.Visible(cs.Name) + " (" + claudePlace(cs) + ")", Tag: "Claude's", Head: head, Dim: true}
		head = ""
		rows = append(rows, mcpRow{kind: mcpRowClaude, claude: cs, row: r})
	}
	rows = s.mcpImportRows(rows)
	for _, p := range tab.problems {
		note("Can't read: "+mcpview.Visible(p), "Arbor reads Claude Code's own files to show their servers and to warn about a name both use; it never writes them. The rest of this tab works without them.", true)
	}
	for _, p := range tab.impProbs {
		note("Can't read: "+mcpview.Visible(p), "Arbor reads the other programs' files to show their servers; it never writes them. The rest of this tab works without them.", true)
	}
	note(mcpAddRowText, mcpAddExplain, false)
	return rows
}

// claudePlace says where Claude Code defines a server, in a few words.
func claudePlace(cs mcpview.ClaudeServer) string {
	project := ""
	if cs.ProjectName != "" {
		project = " of project " + mcpview.Visible(cs.ProjectName)
	}
	switch cs.Scope {
	case mcpview.ScopeLocal:
		return "your local settings for " + mcpview.Visible(cs.Folder) + project
	case mcpview.ScopeProject:
		return cs.Where() + ", a file in the repository" + project
	}
	return "your settings, every folder"
}

// mcpCount is the number of rows.
func (s *State) mcpCount() int { return len(s.mcpRowList()) }

// mcpRows are the tab's rows as drawn.
func (s *State) mcpRows() []ui.SettingsRow {
	var out []ui.SettingsRow
	for _, r := range s.mcpRowList() {
		out = append(out, r.row)
	}
	return out
}

// mcpAlsoTag marks a server whose name Claude Code's own files use too.
const mcpAlsoTag = "also in Claude Code"

// mcpList draws the tab's list at its width and height. A server's row keeps
// its place and its "also in Claude Code" mark when the list is narrow: the
// name is cut first, with a mark. A list longer than the pane says how many
// rows are above and below.
func (s *State) mcpList(heading string, width, height int) string {
	room := width - 1 // the row's margin
	var rows []ui.SettingsRow
	for _, r := range s.mcpRowList() {
		if r.kind == mcpRowServer {
			r.row.Text, r.row.Tag = fitServerRow(r.name, r.place, r.row.Tag, room)
		}
		rows = append(rows, r.row)
	}
	cursor := common.ClampTo(s.page.cursors[TabMCP], len(rows))
	if len(rows) == 0 {
		cursor = -1
	}
	all := strings.Split(ui.RenderSettingsList(ui.SettingsList{Heading: heading, Rows: rows, Cursor: cursor, Width: width, Height: 1 << 20}), "\n")
	if len(all) <= height {
		return strings.Join(all, "\n")
	}
	// The line of the cursor's row, counted as RenderSettingsList lays rows
	// out: a heading of a group takes a line, and an empty one before it
	// unless it is the first.
	line := 1
	for i, r := range rows {
		if r.Head != "" {
			if line > 1 {
				line++
			}
			line++
		}
		if i == cursor {
			break
		}
		line++
	}
	body := all[1:]
	at := line - 1
	mark := func(text string) string {
		return ui.RenderSettingsList(ui.SettingsList{Rows: []ui.SettingsRow{{Text: text, Dim: true}}, Cursor: -1, Width: width, Height: 1})
	}
	fit := max(height-1, 1)      // under the tab's heading
	show := func(from int) int { // how many rows show from from, with the marks
		n := fit
		if from > 0 {
			n--
		}
		if from+n < len(body) {
			n--
		}
		return max(n, 1)
	}
	from := 0
	for from < at && at >= from+show(from) {
		from++
	}
	end := min(from+show(from), len(body))
	out := []string{all[0]}
	if from > 0 {
		out = append(out, mark("↑ "+plural(from, "more line", "more lines")+" above"))
	}
	out = append(out, body[from:end]...)
	if end < len(body) {
		out = append(out, mark("↓ "+plural(len(body)-end, "more line", "more lines")+" below"))
	}
	return strings.Join(out[:min(len(out), height)], "\n")
}

// fitServerRow is a server's row text (and the tag drawn after it) for a row
// of room columns: whole when it fits; else the place and the mark stay,
// the mark moving into the text (the list would
// drop a tag it can't fit). The place is said shorter first ("off" for a
// server that is off), then the name is cut, then the mark is said shorter;
// the whole row is cut only when not even that fits.
func fitServerRow(name, place, tag string, room int) (string, string) {
	w := ansi.StringWidth
	full := name + ": " + place
	if w(full) <= room && (tag == "" || w(full)+2+w(tag) <= room && room-2-w(tag) >= 8) {
		return full, tag
	}
	places := []string{place}
	switch {
	case strings.HasPrefix(place, "off"):
		places = append(places, "off")
	case strings.HasPrefix(place, "on for all projects"):
		places = append(places, "on for all", "on")
	case strings.HasPrefix(place, "on for "):
		places = append(places, "on")
	}
	marks := []string{""}
	if tag != "" {
		marks = []string{"  " + tag, "  also Claude's", "  +Claude"}
	}
	for _, mark := range marks {
		for _, p := range places {
			if w(name+": "+p+mark) <= room {
				return name + ": " + p + mark, ""
			}
		}
		for _, p := range places {
			if keep := room - w(": "+p+mark); keep >= 2 {
				return ansi.Truncate(name, keep, "…") + ": " + p + mark, ""
			}
		}
	}
	last := marks[len(marks)-1]
	return ansi.Truncate(name+": "+places[len(places)-1], max(room-w(last), 1), "…") + last, ""
}

// mcpSelected is the selected row.
func (s *State) mcpSelected() (mcpRow, bool) {
	rows := s.mcpRowList()
	if len(rows) == 0 {
		return mcpRow{}, false
	}
	return rows[common.ClampTo(s.page.cursors[TabMCP], len(rows))], true
}

// mcpRowKey names the selected row ("" for none).
func (s *State) mcpRowKey() string {
	if r, ok := s.mcpSelected(); ok {
		return r.key()
	}
	return ""
}

// mcpCursorTo puts the cursor back on the row of that key, when it is still
// there.
func (s *State) mcpCursorTo(key string) {
	for i, r := range s.mcpRowList() {
		if r.key() == key {
			s.page.cursors[TabMCP] = i
			return
		}
	}
	s.page.cursors[TabMCP] = common.ClampTo(s.page.cursors[TabMCP], s.mcpCount())
}

// The words every change ends with, as arbor mcp says them.
const (
	mcpGetsNow  = "Claude agents Arbor starts or restarts from now on get it, and so do Codex, OpenCode and Muse Code ones; running ones keep what they have until they are restarted."
	mcpLosesNow = "Claude agents Arbor starts or restarts from now on don't get it, and neither do Codex, OpenCode and Muse Code ones; running ones keep it until they are restarted."
)

// mcpDetail is the right pane for the selected row while nothing is open.
func (s *State) mcpDetail() ui.SettingsDetail {
	tab := &s.page.mcp
	r, ok := s.mcpSelected()
	if !ok {
		return ui.SettingsDetail{Title: "MCP servers"}
	}
	switch r.kind {
	case mcpRowServer:
		name := r.server.Name
		d := ui.SettingsDetail{
			Title:   mcpview.Visible(name),
			Value:   mcpview.WhereOn(r.server.MCPEntry, tab.names),
			Explain: "This computer's list. Claude Code, Codex, OpenCode and Muse Code agents Arbor starts or restarts here get the servers that are on for their project (or on for all), each in the form its program takes; a server a program can't take is named in that agent's pane, with why. Running agents keep what they have until they are restarted. Grok and Antigravity keep their own MCP list: to add this server to theirs, run the line given for each, once, yourself (Arbor never runs it).",
			Extra:   mcpview.ServerLinesAlso(name, r.server.Def, mcpview.WhereOn(r.server.MCPEntry, tab.names), mcpview.AlsoPrograms(name, tab.clash[name], tab.imports)),
			Keys:    "␣ or ↵ turns it off or on · w chooses where it goes · d takes it out of the list",
		}
		d.Explain += s.mcpAddWords(r.server)
		if copy := s.mcpCopyKeys(r.server); copy != "" {
			d.Keys += " · " + copy
		}
		if r.server.Def.Remote() {
			d.Explain += s.mcpSignInWords(name)
			d.Keys += " · n turns the sign-in notice off or on"
		}
		return d
	case mcpRowClaude:
		return s.claudeDetail(r.claude)
	case mcpRowImport:
		return s.importDetail(r.imp)
	case mcpRowOld:
		return s.mcpOldDetail()
	case mcpRowNote:
		// below
	}
	d := ui.SettingsDetail{Title: r.title, Explain: r.detail, Keys: "read only"}
	if r.title == mcpAddRowText {
		d.Keys = "a or ↵ pastes a server's JSON"
	}
	if r.bad {
		d.Problem, d.Title = r.title, "MCP servers"
	}
	return d
}

// claudeDetail is the right pane for one of Claude Code's own servers.
func (s *State) claudeDetail(cs mcpview.ClaudeServer) ui.SettingsDetail {
	d := ui.SettingsDetail{
		Title:   mcpview.Visible(cs.Name) + " (Claude Code's)",
		Value:   claudePlace(cs),
		Explain: claudeExplain(cs),
		Keys:    "t takes it over into Arbor's list (saved off)",
	}
	def, err := takeable(cs)
	if err != nil {
		d.Problem = "Arbor can't take it over: " + mcpview.Visible(err.Error())
		d.Keys = "read only"
		return d
	}
	d.Extra = mcpview.ServerLines(cs.Name, def, "Claude Code's", nil)
	if s.mcpHas(cs.Name) {
		d.Problem = "Arbor's list has a server called " + mcpview.Visible(cs.Name) + " already"
		d.Keys = "read only"
	}
	return d
}

// claudeExplain says what Claude Code does with a server of its own, and
// only what is known: a server of a project's .mcp.json comes with the
// repository, and Claude Code asks before it runs one (whether someone said
// yes is kept in several of Claude's files, so Arbor does not claim it
// either way).
func claudeExplain(cs mcpview.ClaudeServer) string {
	takeOver := " Arbor only reads it. Taking it over copies it into Arbor's list, saved off; Claude Code keeps its copy until you remove it (claude mcp remove " + mcpview.Visible(cs.Name) + ")."
	switch cs.Scope {
	case mcpview.ScopeProject:
		return "It comes from a file in the repository (" + cs.Where() + "). Claude Code asks before it runs this one." + takeOver
	case mcpview.ScopeLocal:
		return "Claude Code starts this server for its sessions in that folder, Arbor's agents there included." + takeOver
	}
	return "Claude Code starts this server for all its sessions, Arbor's agents included." + takeOver
}

// mcpHas reports whether Arbor's list has a server of that name, used or
// left out.
func (s *State) mcpHas(name string) bool {
	for _, sv := range s.page.mcp.cfg.Servers {
		if sv.Name == name {
			return true
		}
	}
	for _, why := range s.page.mcp.cfg.LeftOut {
		if strings.HasPrefix(why, "mcp.json: "+name+" ") || strings.HasPrefix(why, "mcp.json: "+strconv.Quote(name)+" ") {
			return true
		}
	}
	return false
}

// pickable are the projects the picker offers: those with a folder (an agent
// of Personal is in no project, and gets the servers on for all).
func (tab *mcpTab) pickable() []workspace.Project {
	var out []workspace.Project
	for _, p := range tab.projects {
		if p.Path != "" {
			out = append(out, p)
		}
	}
	return out
}

// mcpChoicesFor are the picker's lines for a server: where it goes now when
// that is more than one project or all with exceptions, then every agent,
// then each project; and the line of the place it has.
func (s *State) mcpChoicesFor(e workspace.MCPEntry) ([]mcpChoice, int) {
	tab := &s.page.mcp
	var out []mcpChoice
	place := mcpview.PlaceWords(e, tab.names)
	simple := place == "off" || place == "on for all projects"
	var oneID string
	if !e.All {
		var on []string
		for id, v := range e.Projects {
			if v {
				on = append(on, id)
			}
		}
		if len(on) == 1 {
			oneID, simple = on[0], true
		}
	}
	if !simple {
		out = append(out, mcpChoice{label: "As it was: " + place, all: e.All, projects: maps.Clone(e.Projects)})
	}
	out = append(out, mcpChoice{label: "Every agent (all projects)", all: true})
	pick := len(out) - 1
	if !simple {
		pick = 0
	}
	for _, p := range tab.pickable() {
		out = append(out, mcpChoice{label: "Agents of " + mcpview.Visible(p.Name), projects: map[string]bool{p.ID: true}})
		if p.ID == oneID {
			pick = len(out) - 1
		}
	}
	return out, pick
}

// handleMCPKey handles a key on the tab's list. It returns false for a key
// that is not one of the tab's.
func (s *State) handleMCPKey(h Host, msg tea.KeyMsg) bool {
	r, ok := s.mcpSelected()
	if !ok {
		return false
	}
	key := msg.String()
	if key == "R" { // on any row: restart the agents that keep an old list
		s.mcpAskRestart(h)
		return true
	}
	if key == "a" {
		s.mcpStartAdd()
		return true
	}
	switch r.kind {
	case mcpRowServer:
		switch key {
		case "enter", " ":
			s.mcpToggle(h, r.server)
		case "w":
			s.mcpStartPick(r.server)
		case "d":
			s.mcpOpenQuestion(mcpOpen{ask: askRemove, name: r.server.Name, entry: r.server.MCPEntry, def: r.server.Def})
		case "n":
			s.mcpToggleSignIn(h, r.server)
		case "y":
			s.mcpCopyAdd(h, r.server, 0)
		case "Y":
			s.mcpCopyAdd(h, r.server, 1)
		default:
			return false
		}
	case mcpRowClaude:
		switch key {
		case "t":
			s.mcpStartTakeOver(h, r.claude)
		case "enter", " ", "d", "w":
			h.Notice("Claude Code's own servers are read only here: t takes one over into Arbor's list")
		default:
			return false
		}
	case mcpRowImport:
		switch key {
		case "t":
			s.mcpStartImport(h, r.imp)
		case "enter", " ", "d", "w":
			h.Notice("Other programs' own servers are read only here: t takes one over into Arbor's list")
		default:
			return false
		}
	case mcpRowNote, mcpRowOld:
		switch key {
		case "enter", " ":
			if r.title == mcpAddRowText {
				s.mcpStartAdd()
				return true
			}
			h.Notice("Nothing to change on this row")
		case "d", "w", "t":
			h.Notice("Nothing to change on this row")
		default:
			return false
		}
	}
	return true
}

// mcpOpenQuestion opens a question; it is not answered until it is drawn.
func (s *State) mcpOpenQuestion(o mcpOpen) {
	tab := &s.page.mcp
	tab.mode, tab.open, tab.scroll, tab.drawn = mcpAsk, o, 0, false
}

// mcpToggle is ␣ or ↵ on one of Arbor's servers: off at once (that gives
// nothing new to run), or on again after a y/n that names where it will run
// and shows what it runs (the picker first when it goes nowhere).
func (s *State) mcpToggle(h Host, sv workspace.MCPServer) {
	tab := &s.page.mcp
	if mcpview.IsOn(sv.MCPEntry, tab.names) {
		err := h.Workspace().ChangeMCP(func(doc *workspace.MCPDoc) error {
			doc.By = "the MCP tab"
			return doc.ChangeEntry(sv.Name, func(e *workspace.MCPEntry) error { e.Off = true; return nil })
		})
		s.mcpDone(h, err, mcpview.Visible(sv.Name)+" is now off. "+mcpLosesNow)
		return
	}
	if mcpview.PlaceWords(sv.MCPEntry, tab.names) == "off" {
		s.mcpStartPick(sv)
		return
	}
	target := sv.MCPEntry
	target.Off = false
	s.mcpAskOn(sv, target)
}

// mcpStartPick opens the picker on where a server goes, its cursor on the
// place it has.
func (s *State) mcpStartPick(sv workspace.MCPServer) {
	tab := &s.page.mcp
	choices, pick := s.mcpChoicesFor(sv.MCPEntry)
	tab.mode, tab.scroll, tab.drawn = mcpPick, 0, false
	tab.open = mcpOpen{name: sv.Name, entry: sv.MCPEntry, def: sv.Def, choices: choices, pick: pick}
}

// mcpAskOn opens the y/n before a server runs somewhere: where, what it
// runs, and what Claude Code's own files say about the name.
func (s *State) mcpAskOn(sv workspace.MCPServer, target workspace.MCPEntry) {
	if want := mcpview.ValuesToEnter(sv.Def, s.mcpPending(sv)); len(want) > 0 {
		s.mcpStartValues(sv, target, want)
		return
	}
	s.mcpAskOnChecked(sv, target)
}

func (s *State) mcpAskOnChecked(sv workspace.MCPServer, target workspace.MCPEntry) {
	tab := &s.page.mcp
	o := mcpOpen{ask: askOn, name: sv.Name, entry: sv.MCPEntry, def: sv.Def, target: target, clash: tab.clash[sv.Name]}
	switch {
	case len(o.clash) > 0:
		o.warn = append(o.warn, mcpview.ClashWarning(sv.Name, o.clash))
	case tab.reading == mcpReadWanted || tab.reading == mcpReadRunning:
		o.warn = append(o.warn, "Arbor has not finished reading Claude Code's servers, so it can't tell whether Claude Code uses the name "+mcpview.Visible(sv.Name)+" too. If it does, an agent gets one of the two, and which one is not known.")
	case len(tab.problems) > 0:
		o.warn = append(o.warn, "Arbor can't tell whether Claude Code's own files use the name "+mcpview.Visible(sv.Name)+" too ("+mcpview.Visible(strings.Join(tab.problems, "; "))+"). If they do, an agent gets one of the two, and which one is not known.")
	}
	for _, cs := range tab.theirs {
		if cs.Name == sv.Name && cs.FromRepository() && reachesBeyond(target, cs.ProjectID) {
			o.warn = append(o.warn, "Claude Code has "+mcpview.Visible(sv.Name)+" from a file in the repository ("+cs.Where()+") and asks before it runs it there. Turned "+mcpview.WhereOn(target, tab.names)+" on Arbor's list, Arbor's agents get it without that question.")
			break
		}
	}
	s.mcpOpenQuestion(o)
}

// reachesBeyond reports whether an entry is on anywhere but that project.
func reachesBeyond(e workspace.MCPEntry, projectID string) bool {
	if e.All {
		return true
	}
	for id, on := range e.Projects {
		if on && id != projectID {
			return true
		}
	}
	return false
}

// handleMCPModeKey handles a key while a pick or a question is open: every
// key belongs to it.
func (s *State) handleMCPModeKey(h Host, msg tea.KeyMsg) tea.Cmd {
	tab := &s.page.mcp
	if tab.mode == mcpAdd {
		return s.handleMCPAddKey(h, msg)
	}
	key := msg.String()
	if tab.mode == mcpAsk && tab.open.ask == askAdd {
		now := MCPNow()
		tab.addKeyAt = now
		if key != "esc" && key != "y" && now.Sub(tab.shownAt) < mcpAnswerHold {
			h.Notice("That key came as the question appeared, so it was not taken: read it, then answer")
			return nil
		}
	}
	if tab.mode == mcpPick {
		switch key {
		case "j", "down":
			tab.open.pick = common.ClampTo(tab.open.pick+1, len(tab.open.choices))
		case "k", "up":
			tab.open.pick = common.ClampTo(tab.open.pick-1, len(tab.open.choices))
		case "enter":
			c := tab.open.choices[common.ClampTo(tab.open.pick, len(tab.open.choices))]
			sv := workspace.MCPServer{Name: tab.open.name, MCPEntry: tab.open.entry, Def: tab.open.def}
			s.mcpAskOn(sv, workspace.MCPEntry{All: c.all, Projects: maps.Clone(c.projects)})
		case "esc", "q":
			tab.mode, tab.open = mcpBrowse, mcpOpen{}
			h.Notice("Nothing changed")
		}
		return nil
	}
	switch {
	case key == "j" || key == "down":
		tab.scroll++
	case key == "k" || key == "up":
		tab.scroll = max(tab.scroll-1, 0)
	case key == "y" && !tab.drawn:
		h.Notice("The question is not on screen: make the window taller to answer it, or press Esc")
	case key == "y" && MCPNow().Sub(tab.shownAt) < mcpAnswerHold:
		h.Notice("That y came as the question appeared, so it was not taken: read it, then press y (or Esc)")
	case key == "y":
		return s.mcpAnswerYes(h)
	case key == "s" && (tab.open.ask == askTakeOver || tab.open.ask == askAdd) && !tab.open.shown:
		tab.open.shown = true
		tab.shownAt = MCPNow() // the screen under the question changed: the pause starts again
	default:
		tab.mode, tab.open, tab.drawn = mcpBrowse, mcpOpen{}, false
		h.Notice("Nothing changed")
	}
	return nil
}

// mcpAnswerYes is y to the open question.
func (s *State) mcpAnswerYes(h Host) tea.Cmd {
	o := s.page.mcp.open
	switch o.ask {
	case askRestart:
		return s.mcpRestartYes(h)
	case askAdd:
		s.mcpAddYes(h)
	case askRemove:
		err := h.Workspace().ChangeMCP(func(doc *workspace.MCPDoc) error {
			doc.By = "the MCP tab: d, then y"
			now, ok := workspace.MCPPlacement(doc.Servers[o.name])
			if !ok || !sameServer(now, o.entry, o.def) {
				return mcpError("the list changed; look again")
			}
			doc.Remove(o.name)
			return nil
		})
		s.mcpDone(h, err, "Removed "+mcpview.Visible(o.name)+". "+mcpLosesNow)
	case askOn:
		err := h.Workspace().ChangeMCP(func(doc *workspace.MCPDoc) error {
			doc.By = "the MCP tab"
			return doc.ChangeEntry(o.name, func(e *workspace.MCPEntry) error {
				if !sameServer(*e, o.entry, o.def) {
					return mcpError("the list changed; look again")
				}
				e.All, e.Projects, e.Off = o.target.All, maps.Clone(o.target.Projects), false
				return nil
			})
		})
		s.mcpDone(h, err, mcpview.Visible(o.name)+" is now "+mcpview.WhereOn(o.target, s.page.mcp.names)+". "+mcpGetsNow)
	case askTakeOver:
		err := h.Workspace().ChangeMCP(func(doc *workspace.MCPDoc) error {
			doc.By = "the MCP tab"
			if doc.Has(o.name) {
				return mcpError("the list changed; look again (Arbor's list has a server called " + o.name + " now)")
			}
			return doc.Put(o.name, o.target)
		})
		said := "Took over " + mcpview.Visible(o.name) + o.importedFrom() + " into Arbor's list, saved off. " + strings.Join(o.warn, " ")
		if err == nil && o.imp != nil {
			if err := s.mcpRememberImport(o); err != nil {
				said += " Which values are still to be typed could not be saved: " + mcpview.Visible(err.Error())
			}
		}
		s.mcpDone(h, err, said)
	}
	return nil
}

// sameServer reports whether the entry in the file now is the one a question
// showed: the same place and the same checked definition.
func sameServer(now, shown workspace.MCPEntry, def workspace.MCPDef) bool {
	if now.All != shown.All || now.Off != shown.Off || !maps.Equal(now.Projects, shown.Projects) {
		return false
	}
	got, err := workspace.ParseMCPDef(now.Server)
	if err != nil {
		return false
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(def)
	return bytes.Equal(a, b)
}

// mcpStartTakeOver opens the take-over question for one of Claude's servers,
// as the row showed it: its definition is checked as strictly as arbor mcp
// add checks one. It goes where Claude runs it (a project's server to that
// project only), and starts off.
func (s *State) mcpStartTakeOver(h Host, cs mcpview.ClaudeServer) {
	tab := &s.page.mcp
	if s.mcpHas(cs.Name) {
		h.Notice("Arbor's list has a server called " + mcpview.Visible(cs.Name) + " already: nothing to take over")
		return
	}
	def, err := takeable(cs)
	if err != nil {
		h.Notice("Arbor can't take " + mcpview.Visible(cs.Name) + " over: " + mcpview.Visible(err.Error()))
		return
	}
	target := workspace.MCPEntry{Off: true, Server: def.Given}
	switch {
	case cs.Scope == mcpview.ScopeUser:
		target.All = true
	case cs.ProjectID != "":
		target.Projects = map[string]bool{cs.ProjectID: true}
	}
	where := tab.clash[cs.Name]
	if len(where) == 0 {
		where = []string{cs.Where()}
	}
	o := mcpOpen{ask: askTakeOver, name: cs.Name, def: def, target: target, claude: cs, clash: where}
	o.warn = append(o.warn, mcpview.ClashWarning(cs.Name, where))
	if cs.FromRepository() {
		project := ""
		if cs.ProjectName != "" {
			project = " of project " + mcpview.Visible(cs.ProjectName)
		}
		o.warn = append(o.warn, "It comes from a file in the repository"+project+" ("+cs.Where()+"): Claude Code would ask before running it, and once it is in Arbor's list Arbor's agents get it without that question.")
	}
	s.mcpOpenQuestion(o)
}

// takeable is the checked definition of one of Claude's servers, or why
// Arbor can't keep it: its name, then its definition, as arbor mcp add
// checks them.
func takeable(cs mcpview.ClaudeServer) (workspace.MCPDef, error) {
	if !workspace.ValidMCPName(cs.Name) {
		return workspace.MCPDef{}, mcpError("a server's name in Arbor's list is letters, digits, _ and -, at most 64")
	}
	return workspace.ParseMCPDef(cs.Server)
}

// mcpDone reads Arbor's list again and says what happened.
func (s *State) mcpDone(h Host, err error, said string) {
	tab := &s.page.mcp
	keep := s.mcpRowKey()
	tab.mode, tab.open, tab.drawn = mcpBrowse, mcpOpen{}, false
	s.loadArborList(h)
	s.mcpCursorTo(keep)
	if err != nil {
		h.Notice("Nothing changed: " + mcpview.Visible(err.Error()))
		return
	}
	if len(tab.old) > 0 { // how many running agents keep the old list (mcp_old.go)
		said += " " + mcpOldWords(tab.old)
	}
	h.Notice(said)
}

type mcpError string

func (e mcpError) Error() string { return string(e) }

// ---- the open pick or question, pinned to the bottom of the pane ----

// mcpOpenParts are the open pick's or question's title, body lines, and the
// question (or, for the picker, the keys).
func (s *State) mcpOpenParts() (title string, body []string, question string, keys string) {
	tab := &s.page.mcp
	o := tab.open
	name := mcpview.Visible(o.name)
	if tab.mode == mcpAdd {
		d := s.mcpAddDetail()
		return d.Title, append([]string{d.Explain}, append(d.Extra, d.Problem)...), "", d.Keys
	}
	if tab.mode == mcpPick {
		body = append(body, "Where should "+name+" go?")
		for i, c := range o.choices {
			mark := "  "
			if i == o.pick {
				mark = "› "
			}
			body = append(body, mark+c.label)
		}
		return name, body, "", "j k choose · ↵ picks (a y/n follows) · Esc leaves it as it is"
	}
	shown := mcpview.Describe(o.def)
	switch o.ask {
	case askRemove:
		body = mcpview.ServerLines(o.name, o.def, mcpview.WhereOn(o.entry, tab.names), nil)
		return name, body, "Remove " + name + " from Arbor's list? y/n", ""
	case askOn:
		where := mcpview.WhereOn(o.target, tab.names)
		body = append(body, "It will run in "+programs.With(programs.MCPServers)+" agents Arbor starts or restarts: "+where+".")
		body = append(body, mcpview.ServerLines(o.name, o.def, where, nil)...)
		body = append(body, o.warn...)
		return name, body, "Turn " + name + " " + where + "? y/n", ""
	case askTakeOver:
		body = mcpview.ServerLines(o.name, o.def, "saved off, "+mcpview.PlaceWords(o.target, tab.names)+" when turned on", nil)
		if shown.Odd > 0 {
			body = append(body, plural(shown.Odd, "odd character is shown as an escape", "odd characters are shown as escapes")+".")
		}
		body = append(body, o.warn...)
		if o.shown {
			body = append(body, "The whole definition, as Claude gets it:")
			for _, l := range mcpview.Unmasked(o.def) {
				body = append(body, "  "+l)
			}
			return name, body, "Take over " + name + " into Arbor's list, saved off? y/n", ""
		}
		hidden := "Nothing is hidden above."
		if shown.Hidden > 0 {
			hidden = plural(shown.Hidden, "value is hidden above.", "values are hidden above.")
		}
		return name, body, "Take over " + name + " into Arbor's list, saved off? " + hidden + " y/n, or s to see everything first", ""
	case askAdd:
		body, question = s.mcpAddAskParts()
		return name, body, question, ""
	case askRestart:
		title, body, question := s.mcpRestartParts()
		return title, body, question, ""
	}
	return name, body, "", ""
}

// mcpOpenView draws the open pick or question so that its last line (the
// question, or the picker's keys) is always inside the pane: the body above
// it shows as many lines as fit, from the scroll position, with a mark for
// the lines above and below. When not even the question fits, the pane says
// to make the window taller, and no answer is taken (drawn stays false).
func (s *State) mcpOpenView(width, height int) string {
	tab := &s.page.mcp
	if tab.mode == mcpAdd {
		return ui.RenderSettingsDetail(s.mcpAddDetail(), width, height)
	}
	title, body, question, keys := s.mcpOpenParts()
	d := ui.SettingsDetail{Tabs: tabNames, Current: int(TabMCP), Title: title, Question: question, Keys: keys}
	// The body as the rows it takes on screen, so a line longer than the
	// pane scrolls like the rest.
	var rows []string
	rowOf := make([]int, len(body)) // the first row of each line
	for i, l := range body {
		rowOf[i] = len(rows)
		rows = append(rows, strings.Split(ansi.Wrap(ui.OneLine(l), max(1, width), ""), "\n")...)
	}
	body = rows
	// room is how many rows are left for the body, its marks included.
	d.Extra = []string{"x"}
	room := height - strings.Count(ui.RenderSettingsDetail(d, width, 1<<20), "\n")
	// most is how many body rows from from fit, with their marks; -1 when
	// not even the marks do.
	most := func(from int) int {
		if room < 1 {
			return -1
		}
		used := 0
		if from > 0 {
			used++ // "more above"
		}
		n := min(room-used, len(body)-from)
		if from+n < len(body) {
			n-- // "more below"
		}
		if n < 0 || (n == 0 && from < len(body)) {
			return -1
		}
		return n
	}
	from := min(max(tab.scroll, 0), max(len(body)-1, 0))
	n := most(from)
	if n < 0 {
		tab.drawn = false
		small := ui.SettingsDetail{Title: "Make the window taller", Explain: "The question does not fit here, so no answer is taken. Esc leaves it."}
		return ui.RenderSettingsDetail(small, width, height)
	}
	// No empty room under the last line while lines are hidden above.
	for from > 0 && from+n == len(body) && most(from-1) == len(body)-from+1 {
		from--
		n++
	}
	if tab.mode == mcpPick { // the highlighted choice is on screen
		at := rowOf[min(tab.open.pick+1, len(rowOf)-1)] // line 0 is "Where should … go?"
		if at < from {
			from = at
			n = most(from)
		}
		for at >= from+n && from < at {
			from++
			n = most(from)
		}
		n = max(n, 0)
	}
	tab.scroll = from
	if from > 0 {
		d.Extra = []string{"↑ " + plural(from, "line", "lines") + " more above (k)"}
	} else {
		d.Extra = nil
	}
	d.Extra = append(d.Extra, body[from:from+n]...)
	if rest := len(body) - from - n; rest > 0 {
		d.Extra = append(d.Extra, "↓ "+plural(rest, "line", "lines")+" more below (j)")
	}
	if tab.mode == mcpAsk && !tab.drawn {
		tab.shownAt = MCPNow()
	}
	tab.drawn = tab.mode == mcpAsk
	return ui.RenderSettingsDetail(d, width, height)
}

// plural is "1 thing" or "N things".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
