package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the one screen: a new
// view composed over the Agents and Tree state, not a rewrite of them.
//
// The idea in plain words: one list of every project and its agents on the
// left, the live agent on the right. The list is the Agents view's own rows
// (the same cursor, the same letters, the same Enter, W, A and r), put in a
// nicer order: an agent that was branched from another sits under it, and a "needs you" section is pinned on top. The
// right side is never drawn here: while an agent is shown, that agent's own
// tmux pane stands beside Arbor's (the existing show-beside swap) and Arbor
// draws only the list; before anything is shown, Arbor draws a short welcome
// next to the list. Moving the cursor never swaps the pane.
//
// Layout of the code, top to bottom:
//
//	oneState / oneShowing   the setting, and when the one screen is what shows
//	oneLines                the Agents rows turned into display lines (pinned
//	                        section, projects, nesting, short state words)
//	oneNesting / oneOrder   which agent hangs under which, from the Tree's nodes
//	oneDraw / oneBottom     the frame, and the one bottom line
//	oneMove / oneMotions    the cursor over the display lines (see onescreen_keys.go
//	                        for the keys)
//

// oneState is the one screen's own memory. It is never saved.
type oneState struct {
	keysWatch keysWatchState
	// pct is the list's share of the window's width, in percent (the
	// list_width setting; 0 until read, see oneShare). "<" and ">" change it.
	pct int
	// chosen is whether the owner set the width (the list_width setting or
	// < and >): only the default width is capped on a wide window.
	chosen bool
	// sizedFor is the id of the shown pane Arbor's tmux pane was sized for ("" when
	// it was not): the pane is sized once per shown agent, not on every key.
	sizedFor string
	// size is the size Arbor's pane was just given and that Arbor trusts over
	// tmux's own signal for a moment (onescreen_panel.go).
	size oneSizeState
	// onPinned is true while the cursor stands on the pinned copy of an agent
	// in the "needs you" section rather than on its row under its project (the
	// two lines are the same agent, so the Agents cursor cannot tell them apart).
	onPinned bool
	usageAt  int
	// record is true while the record of a finished agent is open (Enter on a
	// Recent row); widened while Arbor's tmux pane is wider for a panel; seen
	// is what the last draw showed of the open panel (onescreen_panel.go).
	record bool
	seen   string
	// seenAt is when the open panel was first drawn and seenByKey whether the
	// user's own key brought it up: openedID is what the user last brought up,
	// keySeq counts the keys that arrived and keyHeld says the last one was
	// refused (onescreen_panel.go). cut is true while the last draw of a
	// confirm pane left some of its lines out; widenFor is the id of
	// the shown pane Arbor's tmux pane was widened for ("" when it was not);
	// now is the clock (nil is time.Now; tests move it).
	seenAt    time.Time
	seenByKey bool
	openedID  string

	openedRead   bool
	arrivals     int
	readArrivals int
	seenRead     bool
	keySeq       int
	keyHeld      bool
	// flowSeq is the key (keySeq) that opened the fold, ship, pause or
	// :restart pane now open, 0 when none is or something else opened it:
	// while no key has come since, a question the pane comes to ask (the
	// merge question once the summary is written) is the user's own.
	flowSeq int
	flowWas bool // a pane was open after the last message
	// shownWas is the shown agent's pane after the last message (oneSync).
	shownWas string
	cut      bool
	widenFor string
	// overlay is the panel opened from : (onescreen_overlay.go).
	overlay oneOverlayKind
	// briefProject is the project whose brief the :brief panel shows (and
	// whose team file the :team panel shows).
	briefProject string
	now          func() time.Time
}

// oneSeenFor is how long a panel that came up by itself (not from a key of
// the user's) must have been on screen before a confirming key counts, so a
// key meant for the screen before it is not a key given to it.
const oneSeenFor = 150 * time.Millisecond

func (m *Model) oneNow() time.Time {
	if m.one.now != nil {
		return m.one.now()
	}
	return time.Now()
}

// oneShowing reports whether the one screen is what the window shows now: the
// setting is on, a project is open, and the Agents view (which the one screen
// replaces) is the view on screen.
func (m *Model) oneShowing() bool {
	// The keyboard may be in an overlay panel: that is the panel.
	return m.view == common.ViewAgents
}

// oneLine is one line of the list with what the keys need to know about it.
type oneLine struct {
	row        ui.OneRow
	key        string // the Agents row key the line stands for ("" for none)
	selectable bool
	pinned     bool
}

// oneNeedsYou reports whether a row is an agent (or running node) that needs
// the user: the rows the pinned section collects.
func oneNeedsYou(r agentsview.Row) bool {
	if r.Remote != nil && r.Remote.CrewWorker { // another machine's worker: answered in its lead, as here
		return false
	}
	return r.NeedsYou() // the one test, in agentsview (headless_list.go): arbor list reads it too
}

// recordMarkOf is the faint word after a saved record's name: the program of
// a paused or stopped record Arbor does not know (agentsview.recordMark). Only
// a record's row carries it; an outside agent's mark ("outside") was never drawn
// here, and an outside Claude row stays as it always looked.
func recordMarkOf(r agentsview.Row) string {
	if r.NodeID == "" || programs.ByRuntime(r.RecordRuntime).Known() {
		return ""
	}
	return r.Mark
}

func oneProgramOf(r agentsview.Row) ui.ProgramBadge {
	var k programs.Kind
	switch {
	case r.Worker:
		return ui.ProgramBadge{}
	case r.ProjectID == agentsview.RecentKey:
		k = programs.ByRuntime(r.RecentRuntime)
	case r.Session != nil:
		k = programs.ByID(programs.IDClaudeCode)
	case r.NodeID != "":
		k = programs.ByRuntime(r.RecordRuntime)
	case r.Remote != nil:
		k, _, _ = programs.OfKey(r.Remote.ID)
	case strings.HasPrefix(r.Key, "tmux:"):
		if k = programs.ByProgram(r.StartProgram); !k.Known() {
			k = programs.ByID(programs.IDClaudeCode)
		}
	default:
		k, _, _ = programs.OfKey(r.Key)
	}
	if !k.Known() {
		return ui.ProgramBadge{}
	}
	return ui.ProgramBadge{ID: k.ID, Mark: k.Mark, Letter: k.Letter, Name: k.Name, Nick: programs.ModelNickname(r.ShownModel)}
}

func programLegend() string {
	var badges []ui.ProgramBadge
	for _, k := range programs.All() {
		badges = append(badges, ui.ProgramBadge{ID: k.ID, Mark: k.Mark, Letter: k.Letter, Name: k.Name})
	}
	return ui.ProgramLegend(badges)
}

// oneIsAgent reports whether a row is an agent rather than a heading or a note.
func oneIsAgent(r agentsview.Row) bool {
	return !r.Head && !r.Header && !r.WorkersGroup && !r.FinishedGroup && r.Key != ""
}

// oneLetter is a row's agent letter.
func (m *Model) oneLetter(r agentsview.Row) string {
	return m.agents.LabelOf(r.Key)
}

// oneState words: the short state word and colour class of a row. The words
// are the mockup's: asks, work, idle, done.
func oneStateOf(r agentsview.Row) (string, ui.OneClass) {
	switch {
	case r.ProjectID == agentsview.RecentKey && r.State == workspace.EndedFailed:
		return "failed", ui.OneIdle
	case r.ProjectID == agentsview.RecentKey:
		return "ended", ui.OneIdle
	case r.Warn && r.Rank == agentsview.RankNeedsYou:
		return "asks", ui.OneNeedsYou
	case r.InBackground():
		return "away", ui.OneIdle
	case r.State == "paused":
		return "paused", ui.OneIdle
	case r.State == agentsview.StoppedByRestartWords:
		return "stopped", ui.OneIdle
	case agentsview.IsLookingRow(r):
		return "checking", ui.OneIdle
	case r.State == agentsview.OpenCodeRunning && (programs.ByRuntime(r.Runtime).IsOpenCode() || programs.ByRuntime(r.Runtime).Limited()):
		return "live", ui.OneIdle
	case r.State == agentsview.UnseenWords:
		return "unseen", ui.OneIdle
	case r.State == agentsview.OpenCodeUnknown && (programs.ByRuntime(r.Runtime).IsOpenCode() || programs.ByRuntime(r.Runtime).IsMuse()):
		return "live", ui.OneIdle
	case r.Dim && r.Session != nil && r.TmuxName == "":
		if r.Session.State == claudecode.StateNeedsYou {
			return "asks", ui.OneNeedsYou
		}
		return oneWordOf(string(r.Session.State))
	case r.Dim:
	case r.NodeID != "":
		return "work", ui.OneWorking
	}
	return oneWordOf(r.State)
}

const oneEndedUnfinished = "ended without finishing"

func oneTrueState(r agentsview.Row, row ui.OneRow) ui.OneRow {
	first, _, _ := strings.Cut(r.State, " ")
	switch {
	case row.State == "work" && first == "quiet":
		row.State, row.Warn, row.KeepState = common.CleanLine(r.State, 14), true, true
	case row.State == "idle" && r.State == "asked?":
		row.State, row.KeepState = r.State, true
	case row.State == "done" && r.State == oneEndedUnfinished:
		row.State, row.Ended = "ended", true
	}
	return row
}

func oneWordOf(state string) (string, ui.OneClass) {
	word := ""
	if f := strings.Fields(state); len(f) > 0 {
		word = f[0]
	}
	switch word {
	case "working", "quiet", "starting":
		return "work", ui.OneWorking
	case "idle", "asked?":
		return "idle", ui.OneIdle
	case "failed":
		return "failed", ui.OneIdle // Claude Code says its session ended with an error
	case "done", "stopped", "finished", "ended", "gone":
		return "done", ui.OneIdle
	}
	return "", ui.OneIdle
}

const (
	stoppedHint = "a restart stopped it; R or w brings it back"
	liveHint    = "running; Arbor can't tell whether it is busy"
)

// oneNesting reads the Tree's nodes for what hangs under what, as row keys.
// An agent hangs under the agent it was branched from (its nearest agent
// ancestor). Only the open project has nodes.
func (m *Model) oneNesting() map[string]string {
	parent := map[string]string{}
	nodes := m.tree.State().Nodes
	above := func(n *tree.Node) string {
		for id := n.ParentID; id != ""; {
			p := nodes[id]
			if p == nil {
				return ""
			}
			if key := agentops.NodeAgentKey(p); key != "" {
				return key
			}
			id = p.ParentID
		}
		return ""
	}
	for _, n := range ui.AllNodes(m.tree) {
		if n.Status == tree.StatusFolded || n.Status == tree.StatusKilled {
			continue // a folded branch is only a record; no row is matched to it
		}
		if n.Type == tree.NodeAgent {
			if key, up := agentops.NodeAgentKey(n), above(n); key != "" && up != "" && up != key {
				parent[key] = up
			}
		}
	}
	return parent
}

// oneOrder puts the rows of one project in display order: top-level agents in
// the Agents view's order (the order they were started in), each followed by its workers
// line and workers, then the agents branched from it (and theirs), indented one
// level more. depth is the nesting of every row it returns. A row whose parent
// is not in this project's block stays top level.
func oneOrder(items []agentsview.Row, parent map[string]string) (out []agentsview.Row, depth map[string]int) {
	depth = map[string]int{}
	index := map[string]int{}
	for i, r := range items {
		if r.Key != "" {
			index[r.Key] = i
		}
	}
	taken := make([]bool, len(items))
	var emit func(i, d int)
	emit = func(i, d int) {
		taken[i] = true
		it := items[i]
		out = append(out, it)
		depth[it.Key] = d
		// the lead's workers line and workers follow it directly
		for j := i + 1; j < len(items) && !taken[j]; j++ {
			w := items[j]
			if !(w.Worker || w.WorkersGroup || w.FinishedGroup) || w.LeadKey != it.Key {
				break
			}
			taken[j] = true
			out = append(out, w)
			if w.WorkersGroup || w.FinishedGroup {
				depth[w.Key] = d
			} else {
				depth[w.Key] = d + 1
			}
		}
		for j, c := range items {
			if !taken[j] && c.Key != "" && parent[c.Key] == it.Key {
				emit(j, d+1)
			}
		}
	}
	for i, r := range items {
		if taken[i] {
			continue
		}
		if up, ok := parent[r.Key]; ok && r.Key != "" {
			if _, inBlock := index[up]; inBlock {
				continue // placed under its parent
			}
		}
		emit(i, 0)
	}
	return out, depth
}

// oneSpecialistsUnderLead is parent with each specialist of the block hung
// under the project's lead, so oneOrder draws it one level in, with its own
// workers one more. Without the lead's row in the block nothing is added, and
// a specialist already nested under another agent stays where it is.
func (m *Model) oneSpecialistsUnderLead(block []agentsview.Row, parent map[string]string) map[string]string {
	lead := ""
	for _, r := range block {
		if m.agents.IsLead(r) {
			lead = r.Key
			break
		}
	}
	if lead == "" {
		return parent
	}
	out := make(map[string]string, len(parent)+2)
	for k, v := range parent {
		out[k] = v
	}
	for _, r := range block {
		if _, has := out[r.Key]; !has && m.agents.IsSpecialist(r) {
			out[r.Key] = lead
		}
	}
	return out
}

// projectLabel is the name a project heading is drawn with: its own name. An
// older Arbor on another machine still sends "This project: " in front of
// one heading; that is dropped.
func projectLabel(r agentsview.Row) string {
	switch {
	case r.ProjectID == "":
		return "other"
	case r.ProjectID == agentsview.RecentKey:
		return "recent"
	case r.ShortName != "":
		return r.ShortName
	}
	return strings.TrimPrefix(r.Name, "This project: ")
}

// oneWorkersText says a workers line the way the mockup does: "3 workers ·
// none need you", "3 workers · 1 needs you". The Agents view's own text is
// "▸ 3 workers" or "▸ 3 workers · 1 needs you"; the marker is drawn separately.
func oneWorkersText(name string) (fold, text string) {
	fold, text, _ = strings.Cut(strings.TrimSpace(name), " ")
	if fold != "▸" && fold != "▾" && fold != "▼" {
		return "", strings.TrimSpace(name)
	}
	if fold == "▼" {
		fold = "▾"
	}
	if (strings.Contains(text, "finished") || strings.HasSuffix(text, " ended")) && !strings.Contains(text, "worker") {
		return fold, text
	}
	switch {
	case !strings.Contains(text, " · "):
		text += " · none need you"
	case strings.HasSuffix(text, " needs you"):
		if !strings.HasSuffix(text, " 1 needs you") {
			text = strings.TrimSuffix(text, " needs you") + " need you"
		}
	}
	return fold, text
}

// oneLines builds the display lines of the list.
func (m *Model) oneLines() []oneLine {
	rows := m.agents.AgentRows()
	m.agents.SyncLabels()
	parent := m.oneNesting()
	cursor, haveCursor := m.agents.CursorRow()

	where := map[string]string{} // project id to its label, for the pinned rows
	for _, r := range rows {
		if r.Head {
			where[r.ProjectID] = projectLabel(r)
		}
	}
	under := func(r agentsview.Row) string {
		if !oneIsAgent(r) {
			return ""
		}
		if r.Remote != nil { // what the other machine sent; nothing of this one is read
			return r.Remote.Last
		}
		if held := m.agents.HeldShort(r); held != "" { // a message held for it says so first (agentsview/held.go)
			return held
		}
		if r.ProjectID == agentsview.RecentKey {
			return agentsview.HowItEndedWords(r.State)
		}
		last := firstLine(m.agents.LastOf(r.Key))
		hint := ""
		switch word, _ := oneStateOf(r); word {
		case "stopped":
			hint = stoppedHint
		case "live":
			hint = liveHint
		}
		if s := r.Session; s != nil && s.AlsoRuns != "" {
			hint = "also in the background: claude stop " + s.AlsoRuns
		}
		if hint != "" {
			if last == "" {
				return hint
			}
			return hint + " · " + last
		}
		if w := m.agents.WorksIn(r); w != "" { // filed under a project it does not work in (the m key)
			if last == "" {
				return w
			}
			return w + " · " + last
		}
		return last
	}
	catch := func(r agentsview.Row) (text, age string) {
		if r.Remote != nil && oneIsAgent(r) {
			return r.Remote.Catch, r.Remote.CatchAge
		}
		if !oneIsAgent(r) || !programs.IsClaudeKey(r.Key) {
			return "", ""
		}
		if c, ok := m.agents.CatchUpOf(r.Key); ok {
			return c.Text, c.Age
		}
		return "", ""
	}
	var lines []oneLine
	add := func(l oneLine) { lines = append(lines, l) }

	// The pinned section: every agent that needs you, in every project.
	var pinned []agentsview.Row
	for _, r := range rows {
		if oneNeedsYou(r) {
			pinned = append(pinned, r)
		}
	}
	if len(pinned) > 0 {
		add(oneLine{row: ui.OneRow{Kind: ui.OneNeedsHead, Name: "needs you · " + strconv.Itoa(len(pinned)), Fade: m.lightsFade(), Drawn: &m.pipe.lights.head}})
		for _, r := range pinned {
			c1, c2 := catch(r)
			word, class := oneStateOf(r)
			add(oneLine{key: r.Key, selectable: true, pinned: true, row: ui.OneRow{
				Kind: ui.OneAgent, Letter: m.oneLetter(r), Name: r.Name, Where: where[r.ProjectID],
				State: word, Class: class, Under: under(r),
				Context: r.Context, ContextTone: m.contextTone(r.Key),
				Catch: c1, CatchAge: c2, Lead: r.Remote == nil && m.agents.IsLead(r),
				Program: oneProgramOf(r),
			}})
			lines[len(lines)-1].row = oneTrueState(r, lines[len(lines)-1].row)
			lines[len(lines)-1].row.Held, lines[len(lines)-1].row.HeldDraft = m.agents.HeldOf(r)
			lines[len(lines)-1].row.OldMCP = m.agents.MCPOutOfDate(r) // an old list of MCP servers (agentsview/mcp_old.go)
		}
	}

	// The projects, each with a blank line before it.
	for i := 0; i < len(rows); {
		head := rows[i]
		j := i + 1
		for j < len(rows) && !rows[j].Head {
			j++
		}
		block := rows[i+1 : j]
		if !head.Head { // rows before any heading (none in practice): show them as they are
			block, j = rows[i:j], max(j, i+1)
			head = agentsview.Row{}
		}
		if len(lines) > 0 && head.Level == 0 { // a child project follows its parent with no gap, so a group reads as one
			add(oneLine{row: ui.OneRow{Kind: ui.OneBlank}})
		}
		if head.Remote != nil { // another machine's block, as it was sent (oneMachineLines)
			for _, l := range m.oneMachineLines(head, block, under, catch) {
				add(l)
			}
			i = j
			continue
		}
		if head.Head {
			h := m.oneHeading(head)
			h.row.Level = head.Level // a child project sits one step in under its parent
			add(h)
		}
		items, depth := oneOrder(block, m.oneSpecialistsUnderLead(block, parent))
		blockStart := len(lines)
		for _, r := range items {
			d := depth[r.Key]
			switch {
			case r.Header: // "nothing running", the note under an empty heading
				add(oneLine{row: ui.OneRow{Kind: ui.OneNote, Name: strings.TrimSpace(r.Name), Depth: 1}})
			case r.WorkersGroup || r.FinishedGroup:
				fold, text := oneWorkersText(r.Name)
				add(oneLine{key: r.Key, selectable: true, row: ui.OneRow{Kind: ui.OneNote, Fold: fold, Name: text, Depth: d + 1}})
			default:
				word, class := oneStateOf(r)
				c1, c2 := catch(r)
				add(oneLine{key: r.Key, selectable: r.Key != "", row: ui.OneRow{
					Kind: ui.OneAgent, Letter: m.oneLetter(r), Name: r.Name, Where: r.RecentProject,
					State: word, Class: class, Depth: d, Under: under(r),
					Context: r.Context, ContextTone: m.contextTone(r.Key),
					Catch: c1, CatchAge: c2, Lost: tracking.LostMarks(r.Lost), Lead: m.agents.IsLead(r),
					Mark:    recordMarkOf(r), // a record of a program Arbor does not know (agentsview.recordMark)
					Program: oneProgramOf(r),
				}})
				lines[len(lines)-1].row.Held, lines[len(lines)-1].row.HeldDraft = m.agents.HeldOf(r)
				lines[len(lines)-1].row.OldMCP = m.agents.MCPOutOfDate(r) // an old list of MCP servers (agentsview/mcp_old.go)
				lines[len(lines)-1].row = oneTrueState(r, lines[len(lines)-1].row)
			}
		}
		for k := blockStart; k < len(lines); k++ {
			lines[k].row.Level = head.Level
		}
		oneMarkMiddles(lines[blockStart:])
		i = j
	}

	// Mark the selected line: the pinned copy only while the cursor is on it.
	if haveCursor {
		at := -1
		for i, l := range lines {
			if !l.selectable || l.key != cursor.Key {
				continue
			}
			if at < 0 {
				at = i
			}
			if l.pinned == m.one.onPinned {
				at = i
				break
			}
		}
		if at >= 0 {
			lines[at].row.Selected = true
		}
	}
	for i := range lines { // the summary shows only under the selected row
		if !lines[i].row.Selected {
			lines[i].row.Under = ""
			if lines[i].pinned { // the agent's line is under its project row, not twice
				lines[i].row.Catch, lines[i].row.CatchAge = "", ""
			}
		}
	}
	return lines
}

// oneMarkMiddles marks the nested agent rows of one project's block that have a
// later sibling, so they are drawn with a tee and only the last child of a
// parent gets the corner. A row's parent is the nearest shallower row above
// it, so its later siblings are the agent rows at its depth before the next
// row that is shallower.
func oneMarkMiddles(block []oneLine) {
	for i := range block {
		d := block[i].row.Depth
		if block[i].row.Kind != ui.OneAgent || d == 0 {
			continue
		}
		for _, next := range block[i+1:] {
			if next.row.Depth < d {
				break
			}
			if next.row.Kind == ui.OneAgent && next.row.Depth == d {
				block[i].row.Mid = true
				break
			}
		}
	}
}

// oneHeading is a project's heading line.
func (m *Model) oneHeading(r agentsview.Row) oneLine {
	row := ui.OneRow{Kind: ui.OneProject, Name: projectLabel(r)}
	folded := r.Fold == agentsview.MarkFolded
	if folded {
		row.Fold, row.Summary = "▸", r.ShortSummary
		if r.ProjectID == "" || r.ProjectID == agentsview.RecentKey {
			row.Summary = r.Summary
		}
	}
	if r.ProjectID == "" || r.ProjectID == agentsview.RecentKey {
		// Other and Recent are quiet lines, not projects: dim, with their count.
		row.Kind, row.Fold = ui.OneNote, "▾"
		if folded {
			row.Fold = "▸"
		}
		if r.Summary != "" && folded {
			summary := r.Summary
			if r.ProjectID == "" { // "4 agents · working" reads "4 agents" here
				summary, _, _ = strings.Cut(summary, " · ")
			}
			row.Name += " · " + summary
		}
		row.Summary = ""
	}
	return oneLine{row: row, key: r.Key, selectable: true}
}

// oneMachineLines is another machine's block: its heading (name, and its
// agents and who needs you, or what is wrong), the note that says what is
// wrong, then the rows in the order that machine sent them (a lead's workers
// behind the workers line agentsview folds them into), one level
// in: its project headings and notes as dim lines, its agents as agent rows
// (faint while the machine is not connected), its workers one more level in.
// An agent Enter can open carries its label from this computer's pool (the
// far side's own letter is not used), like a local agent.
func (m *Model) oneMachineLines(head agentsview.Row, block []agentsview.Row, under func(agentsview.Row) string, catch func(agentsview.Row) (string, string)) []oneLine {
	h := ui.OneRow{Kind: ui.OneProject, Name: head.Name, Summary: head.Summary, ShortSummary: head.ShortSummary}
	if head.Fold == agentsview.MarkFolded {
		h.Fold = "▸"
	}
	lines := []oneLine{{row: h, key: head.Key, selectable: true}}
	for _, r := range block {
		ref := r.Remote
		switch {
		case ref == nil:
			continue // not a row of this machine (never happens)
		case ref.ID == "": // the note under the heading: what is wrong, in words
			lines = append(lines, oneLine{row: ui.OneRow{Kind: ui.OneNote, Name: strings.TrimSpace(r.Name), Depth: 1}})
		case ref.Heading: // a project of that machine
			name := projectLabel(r)
			if r.Summary != "" {
				name += " · " + r.Summary
			}
			lines = append(lines, oneLine{row: ui.OneRow{Kind: ui.OneNote, Name: name, Depth: 1}})
		case r.Header: // "nothing running" under an empty project there
			lines = append(lines, oneLine{row: ui.OneRow{Kind: ui.OneNote, Name: strings.TrimSpace(r.Name), Depth: 2}})
		case ref.CrewWorker && oneIsFoldLine(r.Name): // a lead's workers or finished line
			fold, text := oneWorkersText(r.Name)
			lines = append(lines, oneLine{key: r.Key, selectable: true, row: ui.OneRow{Kind: ui.OneNote, Fold: fold, Name: text, Depth: 2}})
		default:
			depth := 1
			if r.Indent != "" || ref.CrewWorker {
				depth = 2
			}
			look := r
			look.Dim = ref.Terminal // faint for staleness is drawn by Faint, not by the state word
			word, class := oneStateOf(look)
			c1, c2 := catch(r)
			lines = append(lines, oneLine{key: r.Key, selectable: true, row: ui.OneRow{
				Kind: ui.OneAgent, Letter: m.oneLetter(r), Name: r.Name, State: word, Class: class, Depth: depth,
				Under: under(r), Context: r.Context, Catch: c1, CatchAge: c2, Faint: r.Dim,
			}})
			if !ref.CrewWorker {
				lines[len(lines)-1].row.Program = oneProgramOf(r)
			}
			lines[len(lines)-1].row = oneTrueState(r, lines[len(lines)-1].row)
		}
	}
	oneMarkMiddles(lines[1:])
	return lines
}

// oneIsFoldLine reports whether a name starts with a fold marker (a lead's
// "▸ 3 workers" line).
func oneIsFoldLine(name string) bool {
	for _, mark := range []string{"▸ ", "▾ ", "▼ "} {
		if strings.HasPrefix(strings.TrimSpace(name), mark) {
			return true
		}
	}
	return false
}

// firstLine is the first non-empty line of a message, cleaned for one line.
func firstLine(text string) string {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(ui.OneLine(l)); l != "" {
			return l
		}
	}
	return ""
}

// ---- the cursor over the display lines ----

// oneSelectable lists the lines the cursor can rest on, in display order.
func oneSelectable(lines []oneLine) []oneLine {
	var out []oneLine
	for _, l := range lines {
		if l.selectable {
			out = append(out, l)
		}
	}
	return out
}

// oneCursorIndex is the index (among the selectable lines) of the line the
// cursor is on, or -1 when it is on none.
func (m *Model) oneCursorIndex(sel []oneLine) int {
	row, ok := m.agents.CursorRow()
	if !ok {
		return -1
	}
	first := -1
	for i, l := range sel {
		if l.key != row.Key {
			continue
		}
		if l.pinned == m.one.onPinned {
			return i
		}
		if first < 0 {
			first = i
		}
	}
	return first
}

// oneGo puts the cursor on a line.
func (m *Model) oneGo(l oneLine) {
	m.one.record = false
	m.agents.SetCursorKey(l.key)
	m.one.onPinned = l.pinned
}

// oneMove moves the cursor by delta lines (up or down) over the display order.
func (m *Model) oneMove(delta int) {
	sel := oneSelectable(m.oneLines())
	if len(sel) == 0 {
		return
	}
	at := m.oneCursorIndex(sel)
	if at < 0 {
		m.oneGo(sel[0])
		return
	}
	m.oneGo(sel[min(max(at+delta, 0), len(sel)-1)])
}

func (m *Model) oneListTop() *int {
	if m.inbox.Open {
		return nil
	}
	return m.motion.oneTop
}

// oneMotions is the list for the vim motions (gg, G, Ctrl-d, / and j k with
// counts), over the display order the screen shows.
func (m *Model) oneMotions() motionList {
	sel := oneSelectable(m.oneLines())
	return motionList{
		size:   len(sel),
		cursor: m.oneCursorIndex(sel),
		jump:   func(n int) { m.oneGo(sel[n]) },
		step:   m.stepRepeatedly(m.oneMove),
		label:  func(n int) string { return sel[n].row.Name + " " + sel[n].row.Where },
		page:   m.halfPage(),
		head:   func(n int) bool { return sel[n].row.Kind == ui.OneProject && !sel[n].pinned },
		place: func(where string) {
			if m.motion.oneTop == nil {
				m.motion.oneTop = new(int)
			}
			m.motion.onePlace = where
		},
	}
}

// ---- drawing ----

// oneShare is the list's share of the window's width in percent: the
// list_width setting (35 unless set), moved by < and >.
func (m *Model) oneShare() int {
	pct := keys.DefaultListWidth
	if m.one.pct > 0 {
		pct = m.one.pct
	}
	if !m.one.chosen && pct == keys.DefaultListWidth && m.width > 0 {
		pct = min(pct, (oneListMostCols*100+m.width-1)/m.width)
	}
	return pct
}

// oneListMostCols is the widest the list grows by the default share: on a
// wider window the rest goes to the right pane, so a row's name and its state
// stay close together. A share the owner chose is kept.
const oneListMostCols = 60

// oneListOuter is the list box's outer width while nothing is shown: oneShare
// of the screen, at least ui.OneMinListWidth. 0 means "the whole width": an
// agent is shown beside Arbor (its tmux pane is the right-hand side, so Arbor's
// pane is only the list), or the terminal is too narrow for a welcome next to
// a 30 column list. While an agent is shown, tmux is told the same share
// (oneSync), so the list is the same width in both states.
func (m *Model) oneListOuter() int {
	if m.agents.IsShown() {
		return 0
	}
	most := m.width - 24
	if most < ui.OneMinListWidth {
		return 0
	}
	outer := min(max(ui.OneMinListWidth, m.width*m.oneShare()/100), most)
	if m.inbox.Open { // the inbox's lines say what waits on you: it gets more of the room beside the welcome
		outer = max(outer, min(m.width*inboxShare/100, most))
	}
	return outer
}

// inboxShare is the inbox's least share of the window's width, in percent,
// while no agent is shown beside Arbor (then Arbor's pane is the list's, as
// on the list).
const inboxShare = 60

// oneDraw is the whole screen of the one screen.
func (m *Model) oneDraw() string {
	lines := m.oneLines()
	rows := make([]ui.OneRow, len(lines))
	projects, agents, needs := 0, 0, len(m.inbox.Requests)
	for i, l := range lines {
		rows[i] = l.row
		if l.pinned {
			needs++
		}
	}
	for _, r := range m.agents.AgentRows() {
		switch {
		case r.Remote != nil: // the title counts this computer's projects and agents
		case r.Head && r.ProjectID != "" && r.ProjectID != agentsview.RecentKey:
			projects++
		case oneIsAgent(r) && !r.Worker && r.ProjectID != agentsview.RecentKey && (r.NodeID == "" && !r.Dim || r.InBackground() || r.State == agentsview.StoppedByRestartWords || r.State == agentsview.LookingWords):
			agents++
		}
	}
	agentWords := common.Plural(agents, "agent")
	if agents == 0 && !m.agents.Polled() {
		agentWords = "looking for your agents"
		if m.agents.NoPrograms() {
			agentWords = "no agent program here"
		}
	}
	// The inbox count is in the title in both views (inbox.go).
	items := m.inboxItems()
	count := " · " + inboxview.CountText(inboxview.Count(items))
	title := "arbor · " + common.Plural(projects, "project") + " · " + agentWords + count
	short, tiny := "arbor · "+agentWords+count, "arbor"+count
	detail := m.oneDetail()
	brief := m.oneBrief()
	waiting := m.oneWaiting()
	hide := m.keys.Settings.HideSummaries
	if m.inbox.Open { // the inbox fills the left side in the list's place
		inner := m.width - 2
		if outer := m.oneListOuter(); outer > 0 {
			inner = outer - 2
		}
		rows = m.inbox.Rows(items, m.oneNow(), inner)
		needs = inboxNeedsCount(items)
		title, short = tiny, tiny
		brief, hide = nil, false // the line under each item is what the inbox is for
		if it, ok := m.inbox.Selected(items); !ok || it.Kind != inboxview.KindNeeds {
			detail = nil // the catch-up is the list cursor's agent, which only a needs-you item points at
			waiting = nil
		}
	}
	bottom := m.oneBottom(needs)
	panel, panelTitle := m.oneDrawPanel()
	usageForms, usageWarn := m.oneUsageFigure()
	drawn := false
	said := m.agents.AnswerNotice(m.notice)
	parts := ui.OneScreen{
		Rows: rows, Title: title, ShortTitle: short, TinyTitle: tiny, ListWidth: m.oneListOuter(),
		Width: m.width, Height: m.height, Bottom: bottom, Float: m.floatRows,
		Panel: panel, PanelTitle: panelTitle, PanelDrawn: &drawn,
		PanelWide: m.oneOverlayWide(), Usage: usageForms, UsageWarn: usageWarn, Detail: detail, Brief: brief,
		Waiting: waiting, WaitingTitle: m.oneWaitingTitle(),
		HideSummaries: hide, Inbox: m.inbox.Open,
		ListTop: m.oneListTop(), ListPlace: m.motion.onePlace,
	}
	screen := ui.RenderOneScreen(parts)
	if m.agents.AnswerNotice(m.notice) != said { // this draw found, or lost, the room for the question
		parts.Bottom = m.oneBottom(needs)
		parts.Float = m.floatRows
		screen = ui.RenderOneScreen(parts)
	}
	if !m.inbox.Open {
		m.motion.onePlace = ""
	}
	// What was just drawn is what a confirming key may answer (onescreen_panel.go).
	if panel == nil || drawn {
		if id := m.onePanelID(); id != m.one.seen {
			m.oneRecordSeen(id)
		}
		// Was the whole confirm pane on screen? (paneMax is set by that draw.)
		m.one.cut = drawn && m.tv.ConfirmOpen() && !m.tv.PaneAtEnd()
	}
	return screen
}

// oneBottom is the one bottom line. A typed prompt or a question takes it over,
// then a notice; otherwise it is the count of who needs you and the keys of the
// row under the cursor, from the key table (ui.KeyTable, Bar).
func (m *Model) oneBottom(needs int) string {
	m.floatRows = 0
	prompt := m.statusPrompt()
	if p := m.agentsPromptView(); p != "" && !m.line.open() {
		prompt = p
	}
	if prompt != "" {
		// A question too long for one row goes on more rows, so its y/n is never
		// cut off. A refusal of the typed answer (a name already taken, ...)
		// stays readable above the question, which is still open; a notice that
		// only repeats the question (the fold pane sets both) is not shown twice.
		notice := m.notice
		if ui.OneLine(notice) == ui.OneLine(prompt) {
			notice = ""
		}
		if notice != "" {
			if m.height < 8 {
				return ui.RenderOneNote(notice+"  "+prompt, m.width)
			}
			out := m.noteLines(notice, 2) + "\n" + m.promptLines(prompt, m.questionRows(2))
			m.floatRows = strings.Count(out, "\n")
			return out
		}
		out := m.promptLines(prompt, m.questionRows(max(3, m.quitRows())))
		m.floatRows = strings.Count(out, "\n")
		return out
	}
	if line := m.closeLine(); line != "" && m.notice == "" && !m.oneOverlayOpen() {
		out := m.amberLines(line, 3) // a :close waits (close.go); a fresh notice still comes first
		m.floatRows = strings.Count(out, "\n")
		return out
	}
	if msg := m.agents.AnswerNotice(m.statusMessage()); msg != "" {
		// A notice too long for one row (Arbor's pane is only the list while
		// another pane is shown) goes on a second row instead of being cut off.
		note := m.noteLines(msg, m.noteRows())
		if msg == m.home.closeSaid.line && !m.closeEndShows() {
			note = strings.Join(append([]string{note}, m.closeLeftRows()...), "\n")
		}
		m.floatRows = strings.Count(note, "\n")
		return note
	}
	if pending := m.pendingKeys(); pending != "" {
		return ui.RenderOneNote(pending, m.width)
	}
	if note := m.agents.StatusNote(); note != "" && !m.oneOverlayOpen() {
		return m.withCloseLeft(ui.RenderOneAmber(note, m.width)) // claude missing, or the last poll failed (agentsview)
	}
	if m.one.overlay == ovPipeline && m.pipe.pick != "" {
		var keys []string
		for _, h := range m.oneOverlayParts() {
			keys = append(keys, h.Text())
		}
		return ui.RenderOneNote(strings.Join(keys, "   "), m.width)
	}
	return m.withCloseLeft(ui.RenderOneBar(m.oneBar(needs)))
}

func (m *Model) questionRows(usual int) int {
	if !m.tv.StopPending() {
		return usual
	}
	return max(usual, m.height-8)
}

// promptLines draws a question on the bottom line, wrapped onto up to maxLines
// rows (fewer on a short window) with its y/n kept. A typed answer (it carries
// colour codes for the cursor) is only split in two, as before.
func (m *Model) promptLines(prompt string, maxLines int) string {
	switch {
	case m.height < 8:
		maxLines = 1
	case m.height < 12:
		maxLines = min(maxLines, 2)
	}
	if strings.Contains(prompt, "\x1b") {
		first, rest := ui.SplitPrompt(prompt, m.width)
		if rest != "" && m.height >= 8 {
			return ui.RenderOneNote(first, m.width) + "\n" + ui.RenderOneNote(rest, m.width)
		}
		return ui.RenderOneNote(strings.TrimSpace(first+" "+rest), m.width)
	}
	var out []string
	for _, l := range ui.WrapPrompt(prompt, m.width, maxLines) {
		out = append(out, ui.RenderOneNote(l, m.width))
	}
	return strings.Join(out, "\n")
}

// noteLines draws a notice on the bottom line: wrapped onto up to maxLines rows
// (fewer on a short window), the last one cut at a word with "…" only when the
// notice is longer than that. Long folder paths are written short.
func (m *Model) noteLines(msg string, maxLines int) string {
	switch {
	case m.height < 8:
		maxLines = 1
	case m.height < 12:
		maxLines = min(maxLines, 2)
	}
	msg = m.withRemoteHint(msg, maxLines) // a refused reply to another computer (remote_act.go)
	var out []string
	for _, l := range ui.WrapNote(msg, m.width, maxLines) {
		out = append(out, ui.RenderOneNote(l, m.width))
	}
	return strings.Join(out, "\n")
}

func (m *Model) noteRows() int {
	const cells = 320
	return max(3, min((cells+m.width-1)/max(1, m.width), m.height/4))
}

// amberLines is noteLines in the amber of a wait: every word stays readable.
func (m *Model) amberLines(msg string, maxLines int) string {
	switch {
	case m.height < 8:
		maxLines = 1
	case m.height < 12:
		maxLines = min(maxLines, 2)
	}
	lines := ui.WrapNote(msg, max(1, m.width-12), maxLines)
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ui.ThemeOn(ui.ThemeAccent).Render(ui.RenderOneNote(l, m.width))
		if i == len(lines)-1 {
			out[i] = ui.RenderOneAmber(l, m.width)
		}
	}
	return strings.Join(out, "\n")
}

// oneBar is what the bottom line is made from.
func (m *Model) oneBar(needs int) ui.OneBar {
	bar := ui.OneBar{Ctx: m.agents.HintContext(), Needs: needs, Shown: m.agents.ShownHint(), Width: m.width}
	if m.oneOverlayOpen() {
		bar.Parts = m.oneOverlayParts()
		bar.NoMore = m.one.overlay == ovSettings && m.keys != nil && m.keys.State != nil && (m.keys.SearchOpen() || m.keys.MCPAddOpen()) || m.requestTyping() // ":" is a letter in the box
		if m.one.overlay == ovPipeline {
			bar.MaxKeys = pipelineBarKeys
		}
		if m.one.overlay == ovSettings {
			bar.MaxKeys = settingsBarKeys
			bar.MoreFirst = true
		}
		return bar
	}
	if m.inboxShowing() { // the inbox's keys for the item under its cursor (inbox.go)
		bar.Parts = m.inboxBarParts()
		bar.Findable = true // ? and ~ work in the inbox as on the list
		return bar
	}
	// An agent of another project shows the same keys as one of the open
	// project: b, u, P, w and d act in the agent's own project (oneOnAgent).
	return bar
}

// contextTone is the colour of an agent's context size on its row: dim, amber
// past the "wrap up" setting, orange past the "close" setting (ui.ContextTone).
// An agent with no known size gets dim.
func (m *Model) contextTone(key string) lipgloss.Color {
	wrap, closeAt := m.keys.settings.ContextWrapAt(), m.keys.settings.ContextCloseAt()
	return ui.ContextTone(m.agents.Inner().Tokens[key].Tokens, wrap, closeAt)
}
