package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/convsearch"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type searchState struct {
	query                  []rune
	typing                 bool
	ran                    string
	gen                    int
	cancel                 context.CancelFunc
	running, done, stopped bool
	complete               bool
	failed                 string
	hits                   []convsearch.Hit
	sel                    string
	reached                time.Time
	agents                 map[string]searchAgent
	left                   []string
	said                   bool
	ctx                    context.Context
	ch                     <-chan searchEvent
}

type searchAgent struct {
	projectID, project, name, nodeID, liveKey string
	convs                                     []string
}

type searchEvent struct {
	hits []convsearch.Hit
	read time.Time
	done bool
	res  convsearch.Result
	err  error
}

type searchMsg struct {
	gen    int
	events []searchEvent
}

const (
	searchMaxHits      = 200
	searchBatch        = 256
	searchQueue        = 64
	searchAgentRunes   = 40
	searchProjectRunes = 40
)

var searchScan = convsearch.Scan

func (m *Model) searchOpen() tea.Cmd {
	m.searchStop()
	m.search = searchState{typing: true, gen: m.search.gen + 1}
	return nil
}

func (m *Model) searchClosed() {
	m.searchStop()
	m.search = searchState{gen: m.search.gen + 1}
}

func searchTyped(rs []rune) []rune {
	return []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ui.SafeText(string(rs))))
}

var searchReadKeys = map[string]bool{
	"j": true, "k": true, "up": true, "down": true, "g": true, "G": true, "enter": true, "esc": true, "/": true, "?": true,
	nextUpKey: true, flipKey: true,
}

func (m *Model) searchStop() {
	s := &m.search
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	if s.running {
		s.running, s.stopped = false, true
	}
}

func (m *Model) searchLeft() []string {
	on := map[string]bool{}
	for _, s := range m.usableStores() {
		for _, n := range s.tree.State().Nodes {
			if n != nil && n.Type == tree.NodeAgent {
				on[programs.ByRuntime(n.AgentRuntime).ID] = true
			}
		}
	}
	var left []string
	for _, k := range programs.All() {
		if on[k.ID] && !k.Has(programs.Search) {
			left = append(left, k.Name)
		}
	}
	return left
}

func searchLeftOut(left []string) string {
	if len(left) == 0 {
		return ""
	}
	return " · not searched: " + programs.JoinNames(left, "and") + " (not built yet)"
}

func (m *Model) searchOptions() (convsearch.Options, map[string]searchAgent) {
	claude, codex := convsearch.Dirs(m.userHome)
	o := convsearch.Options{ClaudeDir: claude, CodexDir: codex, Known: map[string]bool{}, OnlyKnown: true, MaxHits: searchMaxHits}
	o.ToolOutput, o.Thinking, o.Subagents = false, false, false
	agents := map[string]searchAgent{}
	seen := map[string]bool{}
	folder := func(d string) {
		if d != "" && !seen[d] {
			seen[d] = true
			o.Folders = append(o.Folders, d)
		}
	}
	for _, s := range m.usableStores() {
		folder(s.proj.Path)
		for _, n := range s.tree.State().Nodes {
			if n == nil || n.Type != tree.NodeAgent {
				continue
			}
			a := searchAgent{projectID: s.proj.ID, project: common.CleanLine(s.proj.Name, searchProjectRunes), name: searchNodeName(n), nodeID: n.ID, liveKey: n.LiveKey}
			for _, id := range append([]string{n.ResumeID, n.GivenID}, n.PrevResumeIDs...) {
				if id != "" {
					a.convs = append(a.convs, id)
				}
			}
			for _, id := range append([]string{n.ResumeID, n.GivenID, n.ClaudeID}, n.PrevResumeIDs...) {
				if id != "" && !o.Known[id] {
					o.Known[id] = true
					agents[id] = a
				}
			}
			folder(n.WorktreePath)
			folder(n.ClaudeCwd)
		}
	}
	return o, agents
}

func searchNodeName(n *tree.Node) string {
	for _, s := range []string{n.AgentName, n.ClaudeName, n.Title} {
		if s = common.CleanLine(s, searchAgentRunes); s != "" {
			return s
		}
	}
	return "agent"
}

func (m *Model) searchRun() tea.Cmd {
	m.searchStop()
	s := &m.search
	words := strings.TrimSpace(string(s.query))
	q, err := convsearch.ParseQuery(words)
	if err != nil {
		s.failed, s.done, s.hits, s.ran, s.typing = err.Error(), false, nil, "", true
		return nil
	}
	o, agents := m.searchOptions()
	s.gen++
	*s = searchState{query: s.query, gen: s.gen, ran: words, running: true, agents: agents, left: m.searchLeft()}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan searchEvent, searchQueue)
	s.cancel, s.ctx, s.ch = cancel, ctx, ch
	put := func(ev searchEvent) {
		select {
		case ch <- ev:
		case <-ctx.Done():
		}
	}
	o.OnHits = func(h []convsearch.Hit) { put(searchEvent{hits: h}) }
	o.OnRead = func(at time.Time) { put(searchEvent{read: at}) }
	go func() {
		res, err := searchScan(ctx, q, o)
		put(searchEvent{done: true, res: res, err: err})
	}()
	return searchWait(ctx, s.gen, ch)
}

func searchWait(ctx context.Context, gen int, ch <-chan searchEvent) tea.Cmd {
	return func() tea.Msg {
		msg := searchMsg{gen: gen}
		select {
		case ev := <-ch:
			msg.events = append(msg.events, ev)
		case <-ctx.Done():
			return msg
		}
		for len(msg.events) < searchBatch {
			select {
			case ev := <-ch:
				msg.events = append(msg.events, ev)
			default:
				return msg
			}
		}
		return msg
	}
}

func (m *Model) searchUpdate(msg tea.Msg) (tea.Cmd, bool) {
	sm, ok := msg.(searchMsg)
	if !ok {
		return nil, false
	}
	s := &m.search
	if sm.gen != s.gen || !s.running || m.one.overlay != ovSearch {
		return nil, true
	}
	for _, ev := range sm.events {
		switch {
		case ev.done:
			s.running, s.done = false, true
			if s.cancel != nil {
				s.cancel()
				s.cancel = nil
			}
			if ev.err != nil {
				if !errors.Is(ev.err, context.Canceled) {
					s.failed = common.CleanLine(ev.err.Error(), 120)
				}
				break
			}
			s.hits = s.ours(ev.res.Hits)
			s.complete = ev.res.Complete
		case len(ev.hits) > 0:
			s.hits = append(s.hits, s.ours(ev.hits)...)
			searchByNewest(s.hits)
			s.hits = s.hits[:min(len(s.hits), searchMaxHits)]
		default:
			if !ev.read.IsZero() && (s.reached.IsZero() || ev.read.Before(s.reached)) {
				s.reached = ev.read
			}
		}
	}
	if !s.running {
		return nil, true
	}
	return searchWait(s.ctx, s.gen, s.ch), true
}

func (s *searchState) ours(hits []convsearch.Hit) []convsearch.Hit {
	return slices.DeleteFunc(slices.Clone(hits), func(h convsearch.Hit) bool {
		_, ok := s.agents[h.ConversationID]
		return !ok
	})
}

func searchByNewest(h []convsearch.Hit) {
	slices.SortStableFunc(h, func(a, b convsearch.Hit) int { return b.At.Compare(a.At) })
}

func searchHitKey(h convsearch.Hit) string { return h.File + "\x00" + strconv.Itoa(h.Line) }

func (s *searchState) searchAt() int {
	for i, h := range s.hits {
		if searchHitKey(h) == s.sel {
			return i
		}
	}
	return 0
}

func (m *Model) searchText(width, height int) string {
	s := &m.search
	v := ui.SearchView{Query: string(s.query), Typing: s.typing, Status: m.searchStatus(), Selected: -1}
	now := m.oneNow()
	for _, h := range s.hits {
		a := s.agents[h.ConversationID]
		v.Rows = append(v.Rows, ui.SearchRow{Project: a.project, Agent: a.name, When: searchWhen(now, h.At), Who: searchWho(h.Role), Text: h.Text, Marks: searchMarks(h.Marks), Program: searchProgram(h)})
	}
	if len(v.Rows) > 0 && !s.typing {
		v.Selected = s.searchAt()
	}
	return strings.Join(ui.RenderSearch(v, width, height), "\n")
}

func searchProgram(h convsearch.Hit) ui.ProgramBadge {
	k := programs.ByProgram(h.Program)
	if !k.Known() {
		return ui.ProgramBadge{}
	}
	return ui.ProgramBadge{ID: k.ID, Mark: k.Mark, Letter: k.Letter, Name: k.Name}
}

func searchMarks(in []convsearch.Mark) []ui.SearchMark {
	out := make([]ui.SearchMark, 0, len(in))
	for _, mk := range in {
		out = append(out, ui.SearchMark{Start: mk.Start, End: mk.End})
	}
	return out
}

func searchWhen(now, at time.Time) string {
	if at.IsZero() {
		return "some time ago"
	}
	return common.HumanAgo(max(0, now.Sub(at)))
}

func searchWho(role string) string {
	switch role {
	case convsearch.RoleUser:
		return "you"
	case convsearch.RoleMessage:
		return "another agent"
	}
	return "the agent"
}

func (m *Model) searchStatus() string {
	s := &m.search
	now := m.oneNow()
	n := len(s.hits)
	switch {
	case s.failed != "":
		return s.failed
	case s.running && s.reached.IsZero():
		return "Looking…"
	case s.running:
		return "Looking… back to " + common.HumanAgo(max(0, now.Sub(s.reached))) + " · " + common.Plural(n, "place") + " so far"
	case s.stopped && s.ran != string(s.query):
		return "Stopped: ↵ looks for the new words"
	case s.stopped:
		return "Stopped · " + common.Plural(n, "place") + " found" + searchLeftOut(s.left)
	case s.done && n == 0 && len(s.left) > 0:
		return "Not found in the conversations of " + programs.With(programs.Search) + " agents" + searchLeftOut(s.left)
	case s.done && n == 0:
		return "Not found in the conversations of Arbor's agents"
	case s.done && !s.complete:
		return "The " + common.Plural(n, "newest place") + ", newest first" + searchLeftOut(s.left)
	case s.done:
		return common.Plural(n, "place") + ", newest first" + searchLeftOut(s.left)
	}
	return "Type a word or a few; \"words in quotes\" stay together. What you typed and what the agents answered count."
}

func (m *Model) searchKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	s := &m.search
	key := msg.String()
	if s.typing {
		if m.letterHold && (m.keyPasted || !m.gate.quiet) {
			defer m.searchLeftInBurst(key)
		}
		switch key {
		case "esc":
			m.closeOverlay()
		case "enter":
			s.typing = len(s.query) == 0
			return m.searchRun(), true
		case "backspace", "ctrl+h":
			if len(s.query) > 0 {
				m.searchEdit(s.query[:len(s.query)-1])
			}
		case "ctrl+u":
			m.searchEdit(nil)
		case "down", "tab":
			if len(s.hits) > 0 {
				s.typing = false
			}
		default:
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				m.searchEdit(append(slices.Clone(s.query), searchTyped(msg.Runes)...))
			}
		}
		return nil, true
	}
	at := s.searchAt()
	pick := func(i int) {
		if len(s.hits) > 0 {
			s.sel = searchHitKey(s.hits[max(0, min(len(s.hits)-1, i))])
		}
	}
	switch key {
	case "esc":
		m.closeOverlay()
	case "j", "down":
		pick(at + 1)
	case "k", "up":
		pick(at - 1)
	case "g", "home":
		pick(0)
	case "G", "end":
		pick(len(s.hits) - 1)
	case "/":
		s.typing = true
	case "enter":
		if len(s.hits) == 0 {
			m.notice = "Nothing to go to: / changes the words"
			return nil, true
		}
		return m.searchGo(s.hits[at]), true
	default:
		if !s.said {
			s.said = true
			m.notice = "Search only shows: ↵ goes to the agent, / changes the words"
		}
	}
	return nil, true
}

func (m *Model) searchLeftInBurst(key string) {
	if m.one.overlay == ovSearch && m.search.typing {
		return
	}
	m.burstGroup.refuseUntil = time.Now().Add(burstGap)
	m.burstGroup.leftBy = key
}

func searchLeftNote(key string) string {
	return "The keys after " + key + " were not taken: it left the search box. Type them again one key at a time"
}

func (m *Model) searchRecentRow(a searchAgent, conv string) string {
	if m.ws == nil || conv == "" {
		return ""
	}
	recs, err := m.ws.ReadHistory(m.agents.HistoryNow().Format(workspace.DayLayout))
	if err != nil {
		return ""
	}
	keys := agentsview.RecordKeys(recs)
	key := ""
	ours := func(r workspace.HistoryRecord, match func(string) bool) bool {
		return r.Conversation != "" && match(r.Conversation) && common.CleanLine(r.Name, searchAgentRunes) == a.name
	}
	for _, match := range []func(string) bool{
		func(c string) bool { return c == conv },
		func(c string) bool { return slices.Contains(a.convs, c) },
	} {
		for i, r := range recs {
			if key == "" && ours(r, match) {
				key = keys[i]
			}
		}
	}
	if key == "" {
		return ""
	}
	for _, r := range m.agents.InboxRows() {
		if !r.Head && r.ProjectID == agentsview.RecentKey && r.Key == key {
			return key
		}
	}
	return ""
}

func (m *Model) recentOpen() bool {
	for _, r := range m.agents.AgentRows() {
		if !r.Head && r.ProjectID == agentsview.RecentKey {
			return true
		}
	}
	return false
}

func (m *Model) searchGoRecent(key string) bool {
	was, _ := m.agents.CursorRow()
	open := m.recentOpen()
	head := "head:" + agentsview.RecentKey
	m.agents.PointAgentsAt(head)
	if row, ok := m.agents.CursorRow(); ok && row.Key == head {
		m.agents.Fold("o")
		m.agents.PointAgentsAt(key)
		if row, ok := m.agents.CursorRow(); ok && row.Key == key {
			return true
		}
		if !open {
			m.agents.PointAgentsAt(head)
			m.agents.Fold("c")
		}
	}
	m.agents.PointAgentsAt(was.Key)
	return false
}

func (m *Model) searchEdit(q []rune) {
	if len(q) > 1000 {
		q = q[:1000]
	}
	m.search.query = q
	m.search.failed = ""
	m.searchStop()
}

func (m *Model) searchGo(h convsearch.Hit) tea.Cmd {
	a, ok := m.search.agents[h.ConversationID]
	if !ok {
		return nil
	}
	var key string
	for _, k := range []string{a.liveKey, agentsview.NodeRowKey(a.projectID, a.nodeID)} {
		if k != "" && m.agents.PointAtPipelineAgent(k, "") {
			key = k
			break
		}
	}
	if key == "" {
		recent := m.searchRecentRow(a, h.ConversationID)
		if recent == "" || !m.searchGoRecent(recent) {
			m.notice = a.name + " in " + a.project + " has ended: Search goes only to an agent that is running or paused, or to its line under Recent when today has one for its conversation"
			return nil
		}
		m.closeOverlay()
		m.inboxClose()
		m.agents.PointAgentsAt(recent)
		m.one.onPinned = false
		m.notice = a.name + " in " + a.project + " has ended: the cursor is on its line under Recent"
		return nil
	}
	m.closeOverlay()
	m.inboxClose()
	m.agents.PointAtPipelineAgent(key, "")
	m.one.onPinned = false
	return nil
}
