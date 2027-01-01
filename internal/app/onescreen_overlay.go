package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the overlays of the one screen.
//
// The idea in plain words: the one screen has no numbered views. Settings,
// Identities, the projects and the usage details all open from
// ":" as a panel and close with Esc. Nothing is rewritten:
// an overlay is the old view, kept as the view that is showing (so its keys,
// its prompts and its "?" list are the old view's own) and drawn inside the
// same panel the reply box and the diff use (onescreen_panel.go), so the same
// hard rule holds: a key does nothing until the panel has been drawn.
//
// Which overlay is open is oneState.overlay. Settings and
// Identities are views (m.view is the old view while they are open); usage
// is a text panel. The
// project switcher already covers the window by itself (switcher.go) and is
// only given the same wait before a key counts.

// oneOverlayKind says which overlay is open.
type oneOverlayKind int

const (
	ovNone       oneOverlayKind = iota
	ovSettings                  // the Settings page
	ovIdentities                // the Identities page (who does which job)
	ovUsage                     // the usage details
	ovBrief                     // a project's brief
	ovTeam                      // a project's team file (onescreen_team.go)
	ovSweep                     // empty tmux sessions (sweep.go)
	ovAutopilot                 // the autopilot's confirm and status (autopilot.go)
	ovRequest                   // a lead's request, from the inbox (inbox_requests.go)
	ovHome                      // Home: what Arbor is, where to start, every place (home.go)
	ovGuide                     // the Guide, docs/guide.md (home.go)
	ovMachines                  // the other computers and how each is doing (host_machines.go)
	ovCloseAll                  // :close on a project's heading: who will be closed (close_project.go)
	ovPauseAll                  // w on a project's heading: who will be paused (pause_project.go)
	ovPipeline                  // the Pipeline page: each project's work in flight (pipeline.go)
	ovSearch
)

// name is the overlay's title and the word the palette opens it with.
func (o oneOverlayKind) name() string {
	switch o {
	case ovSettings:
		return "settings"
	case ovIdentities:
		return "identities"
	case ovUsage:
		return "usage"
	case ovBrief:
		return "brief"
	case ovTeam:
		return "team"
	case ovSweep:
		return "sweep"
	case ovAutopilot:
		return "autopilot"
	case ovRequest:
		return "request"
	case ovHome:
		return "home"
	case ovGuide:
		return "guide"
	case ovMachines:
		return "machines"
	case ovCloseAll:
		return "close"
	case ovPauseAll:
		return "pause"
	case ovPipeline:
		return "pipeline"
	case ovSearch:
		return "search"
	case ovNone:
		// no overlay, no name
	}
	return ""
}

// oneOverlayOpen reports whether an overlay is open on the one screen.
func (m *Model) oneOverlayOpen() bool {
	return m.one.overlay != ovNone && !m.pipelineYields()
}

func (m *Model) pipelineYields() bool {
	return m.one.overlay == ovPipeline && m.pipe.over && (m.listSideOpen() || m.agents.AnswerWaiting() || m.remote.busy)
}

var onListSide = ofRemote.plus(ofReview).plus(ofPicker).plus(ofFlow).plus(ofPrompt).plus(keysOfKind(kindShown)).
	with(holdReply, holdChoices, holdAnswerAll, holdProjectAsk, holdCloseAsk, holdNoteBox)

func (m *Model) listSideOpen() bool { return m.anyHolds(onListSide) }

// oneOverlayView reports whether the open overlay is an old view drawn in the
// panel (Settings, Identities): m.view is that view.
func (m *Model) oneOverlayView() bool {
	switch m.one.overlay {
	case ovSettings, ovIdentities:
		return true
	case ovUsage, ovBrief, ovTeam, ovSweep, ovAutopilot, ovRequest, ovHome, ovGuide, ovMachines, ovCloseAll, ovPauseAll, ovPipeline, ovSearch, ovNone:
		// not views
	}
	return false
}

// openOverlay opens an overlay, closing the one that was open. A page
// (page.go) first puts back the agent shown beside Arbor.
func (m *Model) openOverlay(ov oneOverlayKind) tea.Cmd {
	cmd := m.openOverlayKind(ov)
	if m.one.overlay == ov && pageOverlay(ov) {
		cmd = tea.Batch(cmd, m.pageMakeRoom(m.pageName()))
	}
	return cmd
}

// openOverlayKind is openOverlay once the window is Arbor's.
func (m *Model) openOverlayKind(ov oneOverlayKind) tea.Cmd {
	m.closeOverlay()
	m.one.record = false
	m.agents.CancelLabelWait() // a panel takes the keys: no label's second letter is coming
	var cmd tea.Cmd
	switch ov {
	case ovSettings:
		m.showViewRaw(common.ViewSettings)
		m.keys.ShowSettings(m.settingsHost()) // never on the Identities page's slot
	case ovIdentities:
		m.showViewRaw(common.ViewSettings) // the page shares Settings' state, not its tab strip
		m.keys.ShowIdentities(m.settingsHost())
	case ovUsage:
		m.showViewRaw(common.ViewAgents)
		m.mergeSavedUsage() // read what the agents saved once, here, never in the draw
	case ovBrief:
		id, why := m.briefProjectID("brief")
		if id == "" {
			m.notice = why
			return nil
		}
		m.showViewRaw(common.ViewAgents)
		m.one.briefProject = id
	case ovTeam:
		id, why := m.briefProjectID("team file")
		if id == "" {
			m.notice = why
			return nil
		}
		m.showViewRaw(common.ViewAgents)
		m.one.briefProject = id
	case ovMachines:
		if why := m.machinesRefusal(); why != "" {
			m.notice = why
			return nil
		}
		m.showViewRaw(common.ViewAgents)
	case ovPipeline:
		m.showViewRaw(common.ViewAgents)
		cmd = m.pipelineOpen()
	case ovSearch:
		m.showViewRaw(common.ViewAgents)
		cmd = m.searchOpen()
	case ovSweep, ovAutopilot, ovRequest, ovHome, ovGuide, ovCloseAll, ovPauseAll:
		m.showViewRaw(common.ViewAgents)
	case ovNone:
		return nil
	}
	m.one.overlay = ov
	return cmd
}

// closeOverlay closes the open overlay and goes back to the list. It does
// nothing when none is open.
func (m *Model) closeOverlay() {
	ov := m.one.overlay
	if ov == ovNone {
		return
	}
	m.one.overlay = ovNone
	switch ov {
	case ovSettings, ovIdentities:
		m.showViewRaw(common.ViewAgents)
	case ovSweep:
		m.sweepClosePanel()
	case ovAutopilot:
		m.autopilotClosePanel()
	case ovRequest:
		m.reqPanel = requestPanel{}
	case ovCloseAll:
		m.closeAllPanelClosed()
	case ovPauseAll:
		m.pauseAllPanelClosed()
	case ovPipeline:
		m.pipelineClosed()
	case ovSearch:
		m.searchClosed()
	case ovUsage, ovBrief, ovTeam, ovMachines, ovHome, ovGuide, ovNone:
		// nothing else was changed
	}
}

// oneOverlayKey is the keys of the overlays that are not an old view: Esc
// closes them, and the usage panel takes j k p besides the ones that open the
// palette and the key list. The bool is true when it used the key.
func (m *Model) oneOverlayKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if m.listPicked() {
		m.listPickKey(msg)
		return nil, true
	}
	if !m.oneOverlayOpen() || m.line.open() {
		return nil, false
	}
	key := msg.String()
	switch m.one.overlay {
	case ovUsage, ovMachines:
		if m.one.overlay == ovUsage && m.usagePageKey(key) {
			return nil, true
		}
		switch key {
		case "esc":
			m.closeOverlay()
		case ":", "?", ",":
			return nil, false
		case nextUpKey, flipKey: // as on every page: close it, then the list's W (page.go)
			m.closeOverlay()
			return nil, false
		}
		return nil, true // nothing in the usage page acts on the list behind it
	case ovBrief:
		switch key {
		case "esc":
			m.closeOverlay()
		case "e":
			return m.editBrief(m.one.briefProject), true
		case ":", "?", ",":
			return nil, false
		case nextUpKey, flipKey:
			m.closeOverlay()
			return nil, false
		}
		return nil, true // nothing else in the brief acts on the list behind it
	case ovTeam:
		switch key {
		case "esc":
			m.closeOverlay()
		case "e":
			return m.editTeam(m.one.briefProject), true
		case ":", "?", ",":
			return nil, false
		case nextUpKey, flipKey:
			m.closeOverlay()
			return nil, false
		}
		return nil, true // nothing else in the team panel acts on the list behind it
	case ovPipeline:
		if m.pipe.pick != "" {
			return m.pipelineKey(msg)
		}
		switch key {
		case ":":
			m.pipelineSyncAgents()
			return nil, false
		case "?", ",":
			return nil, false
		case nextUpKey, flipKey:
			m.closeOverlay()
			return nil, false
		}
		return m.pipelineKey(msg)
	case ovSearch:
		if m.search.typing {
			return m.searchKey(msg)
		}
		switch key {
		case ":", "?", ",":
			return nil, false
		case nextUpKey, flipKey:
			m.closeOverlay()
			return nil, false
		}
		return m.searchKey(msg)
	case ovSweep:
		return m.sweepKey(msg)
	case ovAutopilot:
		return m.autopilotKey(msg)
	case ovRequest:
		return m.requestKey(msg)
	case ovHome:
		return m.homePanelKey(msg)
	case ovGuide:
		return m.guidePanelKey(msg)
	case ovCloseAll:
		return m.closeAllKey(msg)
	case ovPauseAll:
		return m.pauseAllKey(msg)
	case ovSettings, ovIdentities, ovNone:
		// the old views take their own keys; Esc is handled in handleLeftPaneKey
	}
	return nil, false
}

// ---- the panel ----

// oneOverlayText draws the open overlay inside the panel.
func (m *Model) oneOverlayText(width, height int) string {
	switch m.one.overlay {
	case ovUsage:
		return m.oneUsageDetails(width)
	case ovBrief:
		b := m.briefOf(m.one.briefProject, true)
		if b == nil {
			return ""
		}
		return strings.Join(ui.RenderOneBrief(*b, width, height), "\n")
	case ovTeam:
		t := m.teamOf(m.one.briefProject)
		if t == nil {
			return ""
		}
		return strings.Join(ui.RenderOneTeam(*t, width, height), "\n")
	case ovSweep:
		return m.sweepText(width, height)
	case ovAutopilot:
		return m.autopilotText(width, height)
	case ovRequest:
		return m.requestText(width, height)
	case ovHome:
		return strings.Join(ui.RenderHomePage(m.homeView(), width, height), "\n")
	case ovMachines:
		return m.machinesText(width)
	case ovGuide:
		return strings.Join(m.guideText(width, height), "\n")
	case ovCloseAll:
		return m.closeAllText(width, height)
	case ovPauseAll:
		return m.pauseAllText(width, height)
	case ovPipeline:
		return m.pipelineText(width, height)
	case ovSearch:
		return m.searchText(width, height)
	case ovSettings:
		m.keys.SetWindowWidth(m.width)
		return m.oneClassicPanes(width, height, m.keys.PageListWidth())
	case ovIdentities:
		return m.oneClassicPanes(width, height, m.keys.ListWidth())
	case ovNone:
		// nothing open
	}
	return ""
}

// oneClassicPanes draws the old two panes of the view that is showing (the list
// on the left, the detail on the right) inside the panel, with no border of
// their own and without the old title row, tab strip and status bar. The panel
// has the one border; the two halves are told apart by one dim rule.
func (m *Model) oneClassicPanes(width, height, wantLeft int) string {
	was := m.width
	m.width = width
	treeOuter := m.treeOuterWidth()
	m.width = was
	// A narrow panel (Arbor's pane beside an agent on a small terminal) still
	// gives the list about two fifths, so its lines don't wrap into slivers.
	leftW := max(1, min(max(treeOuter-2, min(width*2/5, 24)), width-12))
	if wantLeft > 0 { // the Identities page: room for the names and their models, but the summary keeps more than half
		leftW = max(1, min(max(wantLeft, 22), width*7/20))
	}
	rightW := max(1, width-leftW-5) // a margin, the rule with a space each side
	left := strings.Split(ui.PaintPane(m.leftBody(leftW, height), leftW, height), "\n")
	right := strings.Split(ui.PaintPane(m.rightPane(rightW, height), rightW, height), "\n")
	margin := ui.PanelText(" ")
	rule := ui.PanelText(" ") + lipgloss.NewStyle().Foreground(ui.ThemeBorder).Background(ui.ThemeBG).Render("│") + ui.PanelText(" ")
	out := make([]string, height)
	for i := range out {
		out[i] = margin + left[i] + rule + right[i]
	}
	return strings.Join(out, "\n")
}

// oneOverlayWide reports whether the open overlay needs the whole width (the
// ones that are two panes themselves).
func (m *Model) oneOverlayWide() bool {
	return m.oneOverlayView()
}

const settingsBarKeys = 6

// oneOverlayParts is the keys of the bottom line while an overlay is open. Esc
// comes first so a narrow screen never drops it.
func (m *Model) oneOverlayParts() []ui.Hint {
	parts := ui.Hints("Esc closes")
	if m.homeBack() {
		parts = ui.Hints("Esc back") // opened from Home: Esc goes back there (home.go)
	}
	switch m.one.overlay {
	case ovSettings:
		if m.keys != nil && m.keys.State != nil && m.keys.SearchOpen() {
			parts = append(parts[:0], ui.Hints("Esc closes search", "↵ go to it", "↑ ↓ move")...)
			break
		}
		if m.keys != nil && m.keys.State != nil && m.keys.MCPAddOpen() {
			parts = append(parts[:0], ui.Hints("Esc cancels", "↵ checks it", "paste the JSON")...)
			if m.keys.MCPAddNaming() {
				parts = append(parts[:0], ui.Hints("Esc cancels", "↵ checks it", "type a name")...)
			}
			if m.keys.MCPAddValues() {
				parts = append(parts[:0], ui.Hints("Esc cancels", "↵ keeps it", "type the value")...)
			}
			break
		}
		if m.keys != nil && m.keys.State != nil && m.keys.OnMCPList() {
			parts = append(parts, ui.Hints("␣ change", "[ ] tabs", "a add")...)
		} else {
			parts = append(parts, ui.Hints("↵ edit", "␣ change", "[ ] tabs")...)
		}
		if m.keys != nil && m.keys.State != nil && m.keys.CanSearch() {
			parts = append(parts, ui.Hints("/ search")...)
		}
		if m.keys != nil && m.keys.State != nil && !m.keys.OnMCPList() && m.keys.HasSections() {
			parts = append(parts, ui.Hints("{ } sections")...)
		}
	case ovIdentities:
		parts = append(parts, ui.Hints("↵ edit", "e prompt", "n new")...)
	case ovBrief, ovTeam:
		parts = append(parts, ui.Hints("e edit")...)
	case ovUsage:
		parts = append(parts, ui.Hints("p pin", "j k move")...)
	case ovSweep:
		parts = append(parts, ui.Hints("y closes all", "n keeps")...)
	case ovAutopilot:
		parts = append(parts, m.autopilotHints()...)
	case ovRequest:
		if m.reqPanel.pick != nil {
			parts = m.requestPickHints()
			break
		}
		parts = append(parts, ui.Hints("y approve", "n decline", "j k scroll")...)
	case ovCloseAll:
		parts = append(parts, ui.Hints("y closes all", "n cancels")...)
	case ovPauseAll:
		if b := m.pauseAll; b != nil && !b.seen {
			parts = append(parts, ui.Hints("⇧↓ see all first", "n cancels")...)
			break
		}
		if b := m.pauseAll; b != nil && b.resume {
			parts = append(parts, ui.Hints("y brings all back", "n cancels")...)
			break
		}
		parts = append(parts, ui.Hints("y pauses all", "n cancels")...)
	case ovHome:
		parts = append(ui.Hints("Esc list"), ui.Hints("↵ open", "j k move", "? keys")...)
		if m.inbox.Open {
			parts[0] = ui.NewHint("Esc inbox") // opened from the inbox: Esc goes back there
		}
	case ovGuide:
		if m.home.fromHome {
			parts = ui.Hints("Esc back", "~ home")
		}
		parts = append(parts, ui.Hints("j k scroll", "␣ page", "n section")...)
	case ovPipeline:
		if m.pipe.pick != "" {
			parts = ui.Hints("Esc put it back")
		}
		if m.pipe.whole.id != "" {
			parts = ui.Hints("Esc back")
		}
		parts = append(parts, m.pipelineHints()...)
	case ovSearch:
		if m.search.typing {
			parts = append(parts, ui.Hints("↵ search", "↓ results")...)
			break
		}
		parts = append(parts, ui.Hints("↵ agent", "j k move", "/ words")...)
	case ovMachines, ovNone:
		// Esc only
	}
	return parts
}

// ---- the usage figure ----

// usagePick is the window of one product that the border figure shows: the
// fullest one that has not rolled over, since that is the one that runs out
// first.
type usagePick struct {
	label string
	used  int // percent used
	ok    bool
	seen  time.Time
}

func (p usagePick) text(withLabel, withUsed bool) string {
	s := fmt.Sprintf("%d%%", p.used)
	if withLabel {
		s = p.label + " " + s
	}
	if withUsed {
		s += " used"
	}
	return s
}

// shortWindow is a window's name as short as the border needs.
func shortWindow(label string) string {
	switch label {
	case "5 hours", "5h":
		return "5h"
	case "week":
		return "wk"
	case "":
		return "usage"
	}
	return label
}

// claudePick reads the Claude figures Arbor already holds in memory.
func (m *Model) claudePick(now time.Time) usagePick {
	var best usagePick
	for _, w := range m.usageWindows() {
		if w.SeenAt.IsZero() || !w.ResetsAt.IsZero() && w.ResetsAt.Before(now) {
			continue // never seen, or the window has rolled over since
		}
		if used := int(w.Used*100 + 0.5); !best.ok || used > best.used {
			best = usagePick{label: shortWindow(w.Label), used: used, ok: true, seen: w.SeenAt}
		}
	}
	return best
}

// usageWin is one Codex window as the figure needs it.
type usageWin struct {
	short string
	used  int
	reset time.Time
}

// codexWindow turns a Codex window into one, nil for a window Codex left out.
func codexWindow(w *codexcli.Window) *usageWin {
	if w == nil {
		return nil
	}
	return &usageWin{short: w.Short(), used: w.UsedPercent, reset: w.ResetsAt}
}

// codexPick reads the Codex figures the background read last kept.
func (m *Model) codexPick(now time.Time) usagePick {
	var best usagePick
	if m.codexUse.Limits == nil {
		return best
	}
	for _, w := range []*usageWin{codexWindow(m.codexUse.Limits.Primary), codexWindow(m.codexUse.Limits.Secondary)} {
		if w == nil || !w.reset.IsZero() && w.reset.Before(now) {
			continue
		}
		if !best.ok || w.used > best.used {
			best = usagePick{label: shortWindow(w.short), used: w.used, ok: true}
		}
	}
	return best
}

// oneUsageFigure is the figure for the list's top border, longest form first
// ("Claude wk 42% used · Codex 5h 3% used", then "Claude 42% used · Codex 3% used",
// then the same without "used", and "42% · 3%" last),
// and whether any window is over the warning line. It reads only what is
// already in memory: no file and no process, because it runs in every draw.
func (m *Model) oneUsageFigure() (forms []string, warn bool) {
	now := m.oneNow()
	pinned := m.pinnedProviders()
	if len(pinned) == 0 {
		return nil, false
	}
	parts := make([][]string, 5)
	tag := false
	for _, k := range pinned {
		_, _, counts := m.providerForms(k, now)
		tag = tag || counts
	}
	for _, k := range pinned {
		f, w, _ := m.providerForms(k, now)
		if tag {
			f[4] = k.Letter + " " + f[4]
		}
		for i := range f {
			parts[i] = append(parts[i], f[i])
		}
		warn = warn || w
	}
	for _, f := range parts {
		forms = append(forms, strings.Join(f, " · "))
	}
	return forms, warn
}

// oneUsageDetails is the text of the :usage panel: every window of each
// product, how full it is, when it resets and how old the figure is.
func (m *Model) oneUsageDetails(width int) string {
	now := m.oneNow()
	var out []string
	add := func(style func(string) string, text string) { out = append(out, style(text)) }
	blank := func() { out = append(out, "") }
	dim, head := ui.PanelDim, ui.PanelHead
	add(dim, " How much of each usage window is used.")
	if len(m.pinnedProviders()) == 0 {
		for _, l := range strings.Split(ansi.Wrap("Nothing is pinned, so the top of the list shows no usage: p pins the program under the cursor, or :usage pin NAME.", max(1, width-2), ""), "\n") {
			add(dim, " "+l)
		}
	}
	blank()
	all := usageProviders()
	at := min(max(m.one.usageAt, 0), max(0, len(all)-1))
	for i, k := range all {
		if i > 0 {
			blank()
		}
		mark := "   "
		if i == at {
			mark = " > "
		}
		line := head(mark + k.Name)
		if m.usagePinned(k) {
			line += dim("  pinned")
		}
		out = append(out, line)
		switch {
		case k.IsClaudeCode():
			out = append(out, m.claudeUsageLines(now)...)
		case k.IsCodex():
			out = append(out, m.codexUsageLines(now)...)
		default:
			out = append(out, m.spentUsageLines(k)...)
		}
	}
	for _, k := range m.unreadUsagePrograms() {
		blank()
		add(head, "   "+k.Name)
		for _, l := range strings.Split(ansi.Wrap("not shown: "+k.Rule(programs.Usage).Reason, max(1, width-4), ""), "\n") {
			add(dim, "   "+l)
		}
	}
	blank()
	for _, s := range []string{"p pins or unpins the program under the cursor: only pinned programs show their usage at the top of the list.", ":usage refresh asks Claude for a fresh figure (one tiny Haiku turn)."} {
		for _, l := range strings.Split(ansi.Wrap(s, max(1, width-2), ""), "\n") {
			add(dim, " "+l)
		}
	}
	add(dim, " j k move · p pin or unpin · Esc closes.")
	return strings.Join(out, "\n")
}

func (m *Model) claudeUsageLines(now time.Time) []string {
	var out []string
	text, dim := ui.PanelText, ui.PanelDim
	add := func(style func(string) string, s string) { out = append(out, style(s)) }
	windows := m.usageWindows()
	if len(windows) == 0 {
		add(dim, "   no figure yet")
	}
	for _, w := range windows {
		label := w.Label
		if label == "" {
			label = "usage"
		}
		line := fmt.Sprintf("%d%% used", int(w.Used*100+0.5))
		var rest string
		if !w.ResetsAt.IsZero() {
			if w.ResetsAt.Before(now) {
				rest += " · has reset since"
			} else {
				rest += " · resets " + w.ResetsAt.Format("Mon 15:04")
			}
		}
		if !w.SeenAt.IsZero() {
			rest += " · seen " + common.HumanAgo(now.Sub(w.SeenAt))
			if now.Sub(w.SeenAt) >= usageOldAfter {
				rest += " · old"
			}
		}
		out = append(out, dim(fmt.Sprintf("   %-9s ", label))+text(line)+dim(rest))
	}
	return out
}

func (m *Model) codexUsageLines(now time.Time) []string {
	var out []string
	text, dim := ui.PanelText, ui.PanelDim
	add := func(style func(string) string, s string) { out = append(out, style(s)) }
	switch lim := m.codexUse.Limits; {
	case lim == nil && m.codexUse.Why != "":
		add(dim, "   not available: "+common.Shorten(m.codexUse.Why, 60))
	case lim == nil:
		add(dim, "   no figure yet")
	default:
		for _, cw := range []*usageWin{codexWindow(lim.Primary), codexWindow(lim.Secondary)} {
			if cw == nil {
				continue
			}
			rest := ""
			if !cw.reset.IsZero() {
				rest = " · resets " + cw.reset.Format("Mon 15:04")
			}
			out = append(out, dim(fmt.Sprintf("   %-9s ", cw.short))+text(fmt.Sprintf("%d%% used", cw.used))+dim(rest))
		}
		if at := m.codexUse.ReadAt; !at.IsZero() {
			add(dim, "   read "+common.HumanAgo(now.Sub(at)))
		}
	}
	return out
}

func (m *Model) spentUsageLines(k programs.Kind) []string {
	spent, n := m.usageSpent(k)
	if n == 0 {
		return []string{ui.PanelDim("   no figure yet: none of its agents on the list has reported what it used")}
	}
	agents := "agents"
	if n == 1 {
		agents = "agent"
	}
	return []string{
		ui.PanelDim(fmt.Sprintf("   %d %s on the list now used ", n, agents)) + ui.PanelText(tokens.Count(spentTotal(spent))+" tokens"),
		ui.PanelDim("   " + spentBreakdown(spent)),
		ui.PanelDim("   in, out and reasoning of the agents on the list now, and it changes as agents come and go"),
		ui.PanelDim("   " + k.Lacks(programs.PlanLimits)),
	}
}

// ---- applying the layout setting ----

func (o *oneState) QuestionOpen() bool {
	switch o.overlay {
	case ovSweep, ovAutopilot, ovRequest, ovCloseAll, ovPauseAll:
		return true
	case ovNone, ovSettings, ovIdentities, ovUsage, ovBrief, ovTeam, ovHome, ovGuide, ovMachines, ovPipeline, ovSearch:
	}
	return false
}

func (m *Model) unreadUsagePrograms() []programs.Kind {
	var out []programs.Kind
	for _, r := range m.agents.AgentRows() {
		k := programs.ByRuntime(r.Runtime)
		if k.IsMuse() && !k.Allows(programs.Usage) && !slices.ContainsFunc(out, func(o programs.Kind) bool { return o.ID == k.ID }) {
			out = append(out, k)
		}
	}
	return out
}
