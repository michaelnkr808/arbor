package pipeline

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

type NodeKind int

const (
	NodeYou NodeKind = iota
	NodeLead
	NodeSpecialist
	NodeAgent
	NodeWorker
	NodeStep
)

type Tone int

const (
	ToneIdle Tone = iota
	ToneWorking
	ToneNeeds
	ToneDone
	ToneFindings
	ToneOff
)

const (
	YouID       = "\x00you"
	stepPrefix  = "\x00step:"
	sleepPrefix = "\x00spec:"
	leadPrefix  = "\x00lead:"
)

func StepID(b BlockID) string { return stepPrefix + string(b) }

type TeamHandoff struct {
	Out      bool
	Other    string
	OtherKey string
	Text     string
	At       time.Time
}

type TeamMember struct {
	Agent      Agent
	Specialist bool
	StartedBy  string
	Since      time.Time
	Asks       string
	AsksAt     time.Time
	Asked      Ask
	Task       string
	Line       string
	LineAt     time.Time
	Recap      TeamLine
	Last       TeamLine
	LastSeen   time.Time
	Got        TeamLine
	Given      string
	Unread     string
	Handoffs   []TeamHandoff
	Passes     []TeamHandoff
}

type TeamFacts struct {
	Board       Board
	Members     []TeamMember
	Specialists []string
	Needs       []Need
	Looked      time.Time
	Now         time.Time
}

func (f TeamFacts) WithoutPasses() TeamFacts {
	f.Members = append([]TeamMember(nil), f.Members...)
	for i := range f.Members {
		f.Members[i].Passes = nil
	}
	return f
}

type TeamNode struct {
	ID       string
	Kind     NodeKind
	Name     string
	Key      string
	LeadKey  string
	Owner    string
	Tone     Tone
	Words    string
	Since    time.Time
	Line     string
	LineAt   time.Time
	Said     Said
	Got      TeamLine
	Program  string
	Model    string
	Running  bool
	Busy     bool
	Step     BlockID
	Items    []Item
	Linked   int
	Needs    []Need
	Handoffs []TeamHandoff
	Passes   []TeamHandoff
}

func (n TeamNode) Agent() bool {
	return n.Kind != NodeYou && n.Kind != NodeStep
}

type TeamEdgeKind int

const (
	EdgeTalk TeamEdgeKind = iota
	EdgeYou
	EdgeAsk
	EdgeWork
)

type TeamEdge struct {
	From, To string
	Kind     TeamEdgeKind
	Label    string
	At       time.Time
	Old      bool
	Passed   bool
}

func (e TeamEdge) Talked() bool { return e.Label != "" || e.Passed }

type TeamChip struct {
	ItemID  string
	Text    string
	From    string
	To      string
	Step    BlockID
	Tone    Tone
	Guess   bool
	Pending bool
	Back    bool
	Item    Item
}

type Team struct {
	Project Project
	Nodes   []TeamNode
	Edges   []TeamEdge
	Chips   []TeamChip
	Needs   int
	Word    int
	Working int
	Live    int
	Idle    int
	Header  string
	Stale   bool
	Notes   []string
}

func (t Team) Node(id string) (TeamNode, bool) {
	for _, n := range t.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return TeamNode{}, false
}

func (t Team) Name(id string) string {
	if n, ok := t.Node(id); ok {
		return n.Name
	}
	return ""
}

func (t Team) Index(id string) int {
	for i, n := range t.Nodes {
		if n.ID == id {
			return i
		}
	}
	return -1
}

func (t Team) Children(id string) []TeamNode {
	var out []TeamNode
	for _, n := range t.Nodes {
		if n.Owner == id && n.Kind != NodeStep && n.ID != id {
			out = append(out, n)
		}
	}
	return out
}

func (t Team) Steps() []TeamNode {
	var out []TeamNode
	for _, n := range t.Nodes {
		if n.Kind == NodeStep {
			out = append(out, n)
		}
	}
	return out
}

func (t Team) ChipsFrom(id string) []TeamChip {
	var out []TeamChip
	for _, c := range t.Chips {
		if c.From == id || c.To == id && !strings.HasPrefix(c.To, stepPrefix) {
			out = append(out, c)
		}
	}
	return out
}

func (t Team) Lead() (TeamNode, bool) {
	for _, n := range t.Nodes {
		if n.Kind == NodeLead {
			return n, true
		}
	}
	return TeamNode{}, false
}

func (t Team) Arrows(id string) []string {
	var out, in []string
	seen := map[string]bool{id: true}
	for _, e := range t.Edges {
		switch {
		case e.From == id && !seen[e.To]:
			seen[e.To] = true
			out = append(out, e.To)
		case e.To == id && !seen[e.From]:
			seen[e.From] = true
			in = append(in, e.From)
		}
	}
	return append(out, in...)
}

func (t Team) PRGuessed(id string) bool {
	n, ok := t.Node(id)
	if !ok || n.Kind == NodeStep {
		return false
	}
	for _, c := range t.Chips {
		if c.From == id && c.Item.PR != nil {
			return false
		}
	}
	for _, c := range t.Chips {
		if c.To == id && c.Item.PR != nil {
			return c.Guess
		}
	}
	return n.Linked > 0
}

func (t Team) Riding(itemID string) bool {
	for _, c := range t.Chips {
		if c.ItemID == itemID && c.From != "" && c.To != "" && !c.Back && !strings.HasPrefix(c.From, "\x00") {
			return true
		}
	}
	return false
}

func (t Team) PRFor(id string) (Item, bool) {
	n, ok := t.Node(id)
	if !ok {
		return Item{}, false
	}
	if n.Kind == NodeStep {
		for _, it := range n.Items {
			if it.PR != nil {
				return it, true
			}
		}
		return Item{}, false
	}
	for _, c := range t.Chips {
		if c.From == id && c.Item.PR != nil {
			return c.Item, true
		}
	}
	for _, c := range t.Chips {
		if c.To == id && c.Item.PR != nil {
			return c.Item, true
		}
	}
	if n.Linked > 0 {
		for _, bl := range t.boardItems() {
			if bl.PR != nil && bl.PR.Number == n.Linked {
				return bl, true
			}
		}
	}
	return Item{}, false
}

func (t Team) boardItems() []Item {
	var out []Item
	for _, n := range t.Nodes {
		out = append(out, n.Items...)
	}
	for _, c := range t.Chips {
		out = append(out, c.Item)
	}
	return out
}

func toneOf(a Agent) Tone {
	switch a.State {
	case StateNeedsYou:
		return ToneNeeds
	case StateWorking:
		return ToneWorking
	case StateIdle:
	}
	return ToneIdle
}

const liveWord = "live"

func (n TeamNode) Live() bool {
	return n.Agent() && n.Running && n.Tone != ToneNeeds && n.Words == liveWord
}

func (n TeamNode) SaysHowLong() bool {
	return n.Agent() && strings.HasPrefix(n.Words, "quiet ")
}

func wordsOf(a Agent) string {
	switch a.State {
	case StateNeedsYou:
		return "asks you"
	case StateWorking:
		if strings.HasPrefix(a.Words, "quiet") {
			return a.Words
		}
		return "working"
	case StateIdle:
		if a.Words == "asked?" || a.Words == liveWord {
			return a.Words
		}
	}
	return "idle"
}

func SameName(a, b string) bool {
	return a != "" && NameKey(a) == NameKey(b)
}

func NameKey(s string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r == '.' || r == ':' || r == ' ' {
			return '-'
		}
		return r
	}, strings.TrimSpace(s)))
}

func BuildTeam(f TeamFacts) Team {
	b := f.Board
	t := Team{Project: b.Project}
	if b.Flow != nil {
		t.Header, t.Stale = b.Flow.Header, b.Flow.Stale
	}
	t.Notes = append(t.Notes, b.Notes...)
	byKey := map[string]TeamMember{}
	for _, m := range f.Members {
		byKey[m.Agent.Key] = m
	}
	var needs []Need
	for _, n := range f.Needs {
		if n.ProjectID == b.Project.ID {
			needs = append(needs, n)
		}
	}
	sort.SliceStable(needs, func(i, j int) bool { return needs[i].When.After(needs[j].When) })
	extra := map[string]TeamMember{}
	for _, bl := range b.Blocks {
		if bl.Block.ID != NeedsYou {
			continue
		}
		for _, it := range bl.Items {
			for _, a := range it.Agents {
				if _, ok := byKey[a.Key]; !ok {
					m := TeamMember{Agent: a}
					if it.Need != nil {
						m.Asks, m.AsksAt, m.Asked = it.Need.Line, it.Need.When, it.Need.Asked
					}
					extra[a.Key] = m
				}
			}
		}
	}
	members := append([]TeamMember(nil), f.Members...)
	var extraKeys []string
	for k := range extra {
		extraKeys = append(extraKeys, k)
	}
	sort.Strings(extraKeys)
	for _, k := range extraKeys {
		members = append(members, extra[k])
	}

	you := TeamNode{ID: YouID, Kind: NodeYou, Name: "you", Tone: ToneIdle, Words: "nothing waits on you", Needs: needs}
	if len(needs) > 0 {
		you.Tone, you.Words = ToneNeeds, plural(len(needs), "question")+" for you"
		you.Line, you.LineAt = needs[0].Name+": "+needs[0].Line, needs[0].When
	} else if t.Word = atWord(b); t.Word > 0 {
		you.Words = WordWaits(t.Word)
	}
	t.Nodes = append(t.Nodes, you)

	var lead *TeamMember
	for i := range members {
		if members[i].Agent.Role == "lead" {
			lead = &members[i]
			break
		}
	}
	top := YouID
	if lead != nil {
		n := memberNode(*lead, NodeLead, YouID)
		t.Nodes = append(t.Nodes, n)
		top = n.ID
	} else if name := strings.TrimSpace(b.Project.Lead); name != "" {
		n := TeamNode{ID: leadPrefix + name, Kind: NodeLead, Name: name, Owner: YouID, Tone: ToneOff, Words: "not running"}
		t.Nodes = append(t.Nodes, n)
		top = n.ID
	}
	workersOf := map[string][]TeamMember{}
	isKey := map[string]bool{}
	for _, m := range members {
		isKey[m.Agent.Key] = true
	}
	hasOwn := map[string]bool{}
	for _, m := range members {
		if m.Agent.Role == "worker" {
			hasOwn[m.Agent.LeadKey] = true
		}
	}
	var rest []TeamMember
	for _, m := range members {
		if lead != nil && m.Agent.Key == lead.Agent.Key {
			continue
		}
		if m.Agent.Role == "worker" && m.Agent.LeadKey != "" && isKey[m.Agent.LeadKey] {
			workersOf[m.Agent.LeadKey] = append(workersOf[m.Agent.LeadKey], m)
			continue
		}
		s, ok := byKey[m.StartedBy]
		if ok && m.StartedBy != m.Agent.Key && !m.Specialist && !hasOwn[m.Agent.Key] && s.StartedBy == "" && (lead == nil || m.StartedBy != lead.Agent.Key) {
			workersOf[m.StartedBy] = append(workersOf[m.StartedBy], m)
			continue
		}
		rest = append(rest, m)
	}
	for k := range workersOf {
		ws := workersOf[k]
		sort.SliceStable(ws, func(i, j int) bool { return memberRank(ws[i]) < memberRank(ws[j]) })
	}
	addWorkers := func(owner string) {
		for _, w := range workersOf[owner] {
			t.Nodes = append(t.Nodes, memberNode(w, NodeWorker, owner))
		}
	}
	if lead != nil {
		addWorkers(lead.Agent.Key)
	}
	specRank := func(name string) int {
		for i, s := range f.Specialists {
			if SameName(s, name) {
				return i
			}
		}
		return len(f.Specialists)
	}
	sort.SliceStable(rest, func(i, j int) bool {
		si, sj := rest[i].Specialist, rest[j].Specialist
		if si != sj {
			return si
		}
		if si {
			return specRank(rest[i].Agent.Name) < specRank(rest[j].Agent.Name)
		}
		return strings.ToLower(rest[i].Agent.Name) < strings.ToLower(rest[j].Agent.Name)
	})
	placed := map[string]bool{}
	for _, s := range f.Specialists {
		found := false
		for _, m := range rest {
			if m.Specialist && SameName(s, m.Agent.Name) && !placed[m.Agent.Key] {
				placed[m.Agent.Key], found = true, true
				t.Nodes = append(t.Nodes, memberNode(m, NodeSpecialist, top))
				addWorkers(m.Agent.Key)
				break
			}
		}
		if !found && top != YouID {
			t.Nodes = append(t.Nodes, TeamNode{ID: sleepPrefix + s, Kind: NodeSpecialist, Name: s, Owner: top, Tone: ToneOff, Words: "not running"})
		}
	}
	for _, m := range rest {
		if placed[m.Agent.Key] {
			continue
		}
		kind := NodeAgent
		if m.Specialist {
			kind = NodeSpecialist
		}
		if m.Agent.Role == "worker" {
			kind = NodeWorker
		}
		t.Nodes = append(t.Nodes, memberNode(m, kind, top))
		addWorkers(m.Agent.Key)
	}

	for i := range t.Nodes {
		n := &t.Nodes[i]
		if n.Kind != NodeSpecialist || !n.Running {
			continue
		}
		if h, ok := newestWith(byKey, n.Key, top, t.nameOf(top)); ok {
			if prs := NamedPRs(h.Text); len(prs) > 0 {
				n.Linked = prs[0]
			}
		}
	}

	for i := range t.Nodes {
		n := &t.Nodes[i]
		if n.Kind == NodeYou || n.Tone != ToneNeeds || n.Said.Kind == SaidAsks {
			continue
		}
		for _, nd := range needs {
			if nd.AgentKey != "" && nd.AgentKey == n.Key && nd.RequestID == "" && has(nd.Line) {
				n.Said, n.Got = Said{Kind: SaidAsks, Text: nd.Line, At: nd.When}, TeamLine{}
				if has(nd.Asked.Text) {
					n.Said = nd.Asked.said(nd.When)
				}
				break
			}
		}
	}

	t.talkEdges(f, byKey, top)
	t.workChips(f, byKey)
	t.countTones()
	return t
}

func (t Team) nameOf(id string) string {
	if n, ok := t.Node(id); ok {
		return n.Name
	}
	return ""
}

func memberRank(m TeamMember) int {
	switch m.Agent.State {
	case StateNeedsYou:
		return 0
	case StateWorking:
		return 1
	case StateIdle:
	}
	return 2
}

func memberNode(m TeamMember, kind NodeKind, owner string) TeamNode {
	a := m.Agent
	n := TeamNode{ID: a.Key, Kind: kind, Name: a.Name, Key: a.Key, LeadKey: a.LeadKey, Owner: owner, Tone: toneOf(a),
		Words: wordsOf(a), Since: m.Since, Program: a.Program, Model: a.Model, Running: true, Busy: a.State == StateWorking, Handoffs: m.Handoffs, Passes: m.Passes, Said: SaidBy(m), Got: GotBy(m)}
	if kind == NodeWorker && a.LeadKey != "" {
		n.Owner = a.LeadKey
	}
	switch {
	case a.State == StateNeedsYou && strings.TrimSpace(m.Asks) != "":
		n.Line, n.LineAt = m.Asks, m.AsksAt
	case strings.TrimSpace(m.Line) != "":
		n.Line, n.LineAt = m.Line, m.LineAt
	case strings.TrimSpace(m.Task) != "":
		n.Line, n.LineAt = m.Task, m.Since
	}
	return n
}

func handoffsOf(m TeamMember) []TeamHandoff { return m.Handoffs }

func passesOf(m TeamMember) []TeamHandoff { return m.Passes }

func newestWith(byKey map[string]TeamMember, a, b, bName string) (TeamHandoff, bool) {
	return newestIn(handoffsOf, byKey, a, b, bName)
}

func newestIn(of func(TeamMember) []TeamHandoff, byKey map[string]TeamMember, a, b, bName string) (TeamHandoff, bool) {
	var best TeamHandoff
	found := false
	consider := func(h TeamHandoff, out bool) {
		h.Out = out
		if !found || h.At.After(best.At) {
			best, found = h, true
		}
	}
	for _, h := range of(byKey[a]) {
		if h.OtherKey == b || h.OtherKey == "" && SameName(h.Other, bName) {
			consider(h, h.Out)
		}
	}
	aName := byKey[a].Agent.Name
	for _, h := range of(byKey[b]) {
		if h.OtherKey == a || h.OtherKey == "" && SameName(h.Other, aName) {
			consider(h, !h.Out)
		}
	}
	return best, found
}

func (t *Team) talkEdges(f TeamFacts, byKey map[string]TeamMember, top string) {
	if top != YouID {
		t.Edges = append(t.Edges, TeamEdge{From: YouID, To: top, Kind: EdgeYou})
		lead, _ := t.Node(top)
		var request *Need
		for i, n := range f.Needs {
			if n.RequestID != "" && n.ProjectID == t.Project.ID && (request == nil || n.When.After(request.When)) {
				request = &f.Needs[i]
			}
		}
		switch {
		case lead.Tone == ToneNeeds:
			t.Edges = append(t.Edges, TeamEdge{From: top, To: YouID, Kind: EdgeAsk, Label: lead.Line, At: lead.LineAt})
		case request != nil:
			t.Edges = append(t.Edges, TeamEdge{From: top, To: YouID, Kind: EdgeAsk, Label: request.Name, At: request.When})
		}
	}
	for _, n := range t.Nodes {
		if n.Kind == NodeYou || n.Kind == NodeStep || n.ID == top {
			continue
		}
		owner := n.Owner
		if owner == "" {
			owner = top
		}
		e := TeamEdge{From: owner, To: n.ID, Kind: EdgeTalk, Old: true}
		if n.Running {
			if h, ok := newestWith(byKey, n.ID, owner, t.nameOf(owner)); ok {
				e.Label, e.At, e.Old = h.Text, h.At, f.Looked.IsZero() == false && h.At.Before(f.Looked)
				if h.Out {
					e.From, e.To = n.ID, owner
				}
			} else if m := byKey[n.ID]; n.Kind == NodeWorker && strings.TrimSpace(m.Task) != "" {
				e.Label, e.At, e.Old = "task", m.Since, false
			} else if p, ok := newestIn(passesOf, byKey, n.ID, owner, t.nameOf(owner)); ok {
				e.Passed, e.At, e.Old = true, p.At, !f.Looked.IsZero() && p.At.Before(f.Looked)
				if p.Out {
					e.From, e.To = n.ID, owner
				}
			}
		}
		if owner == YouID {
			e.Kind = EdgeYou
		}
		t.Edges = append(t.Edges, e)
		if n.Tone == ToneNeeds {
			e := TeamEdge{From: n.ID, To: YouID, Kind: EdgeAsk, Label: n.Line, At: n.LineAt}
			for _, nd := range f.Needs {
				if nd.AgentKey == n.Key && n.Key != "" {
					if !nd.When.IsZero() {
						e.At = nd.When
					}
					if strings.TrimSpace(e.Label) == "" {
						e.Label = nd.Line
					}
				}
			}
			t.Edges = append(t.Edges, e)
		}
	}
}

var stepOrder = []BlockID{InReview, InTest, InCheck, YourWord, MergedToday}

func (t *Team) workChips(f TeamFacts, byKey map[string]TeamMember) {
	isNode := map[string]bool{}
	for _, n := range t.Nodes {
		isNode[n.ID] = true
	}
	linked := map[int]string{}
	for _, n := range t.Nodes {
		if n.Linked > 0 {
			if _, ok := linked[n.Linked]; !ok {
				linked[n.Linked] = n.ID
			}
		}
	}
	stepItems := map[BlockID][]Item{}
	needStep := map[BlockID]bool{InReview: true, InCheck: true, YourWord: true, MergedToday: true}
	var chips []TeamChip
	for _, bl := range f.Board.Blocks {
		for _, it := range bl.Items {
			owner := ""
			for _, a := range it.Agents {
				if isNode[a.Key] {
					owner = a.Key
					break
				}
			}
			number := ""
			if it.PR != nil {
				number = "#" + strconv.Itoa(it.PR.Number)
			}
			c := TeamChip{ItemID: it.ID, From: owner, Step: bl.Block.ID, Item: it, Text: number}
			if owner != "" {
				if n, ok := t.Node(owner); ok {
					c.Tone = n.Tone
					if c.Tone == ToneNeeds {
						c.Tone = ToneWorking
					}
				}
			}
			switch bl.Block.ID {
			case Working:
				if it.PR == nil {
					c.Text, c.Pending, c.To = it.Label()+" · no PR", true, StepID(InReview)
					n, ok := t.Node(owner)
					own := ok && (SameName(n.Name, it.Label()) || SameName(n.Name, it.Branch))
					switch {
					case it.PRUnsure && own:
						continue
					case it.PRUnsure:
						c.Text = it.Label()
					case own:
						c.Text = "no PR yet"
					}
				} else {
					c.Text += " draft"
					c.To = StepID(InReview)
					c.Pending = true
				}
				if owner == "" {
					if it.PR != nil {
						stepItems[InReview] = append(stepItems[InReview], it)
					}
					continue
				}
			case Draft:
				c.Text += " draft"
				c.To, c.Pending = StepID(InReview), true
				if owner == "" {
					stepItems[InReview] = append(stepItems[InReview], it)
					continue
				}
			case Ready:
				c.Text += " open"
				c.To = StepID(InReview)
				stepItems[InReview] = append(stepItems[InReview], it)
			case InReview, InCheck:
				c.To = StepID(bl.Block.ID)
				c.Text += " " + string(bl.Block.ID)
				stepItems[bl.Block.ID] = append(stepItems[bl.Block.ID], it)
			case InTest:
				c.Text += " in test"
				if it.PR != nil && linked[it.PR.Number] != "" && linked[it.PR.Number] != owner {
					c.To, c.Guess = linked[it.PR.Number], true
				} else {
					c.To = StepID(InTest)
					needStep[InTest] = true
					stepItems[InTest] = append(stepItems[InTest], it)
				}
			case InFix:
				if owner == "" {
					stepItems[InReview] = append([]Item{it}, stepItems[InReview]...)
					continue
				}
				c.Text += " fix"
				c.Tone, c.Back = ToneFindings, true
				c.From, c.To = StepID(InReview), owner
			case YourWord:
				c.To, c.Tone = StepID(YourWord), ToneNeeds
				c.Text += " your word"
				stepItems[YourWord] = append(stepItems[YourWord], it)
			case MergedToday:
				c.To, c.Tone = StepID(MergedToday), ToneDone
				stepItems[MergedToday] = append(stepItems[MergedToday], it)
				continue
			case NeedsYou:
				if it.PR == nil {
					continue
				}
				c.Tone = ToneNeeds
				step := it.From
				if step == "" || step == Working || step == Draft || step == Ready {
					step = InReview
				}
				c.To = StepID(step)
				c.Text += " needs you"
				if step == InTest {
					needStep[InTest] = true
				}
				if owner == "" {
					stepItems[step] = append(stepItems[step], it)
					continue
				}
			default:
				continue
			}
			if owner == "" && !c.Back {
				continue
			}
			chips = append(chips, c)
		}
	}
	for _, s := range stepOrder {
		if !needStep[s] {
			continue
		}
		n := TeamNode{ID: StepID(s), Kind: NodeStep, Name: stepName(s), Step: s, Items: stepItems[s], Tone: ToneIdle}
		switch {
		case s == YourWord && len(n.Items) > 0:
			n.Tone = ToneNeeds
		case s == MergedToday:
			for _, it := range n.Items {
				if it.PR != nil && it.PR.Pull != nil && (f.Looked.IsZero() || !it.PR.Pull.MergedAt.Before(f.Looked)) {
					n.Tone = ToneDone
				}
			}
		case len(n.Items) > 0:
			n.Tone = ToneWorking
		}
		for _, it := range n.Items {
			if it.Flow != nil && (bad(it.Flow.Review.Outcome) || bad(it.Flow.Test.Outcome) || bad(it.Flow.Checks.Outcome)) && s != MergedToday {
				n.Tone = ToneFindings
			}
		}
		t.Nodes = append(t.Nodes, n)
	}
	var prev string
	for _, s := range stepOrder {
		if !needStep[s] {
			continue
		}
		id := StepID(s)
		if prev != "" {
			t.Edges = append(t.Edges, TeamEdge{From: prev, To: id, Kind: EdgeWork})
		}
		prev = id
	}
	seen := map[[2]string]bool{}
	for _, c := range chips {
		if c.From == "" || c.To == "" {
			continue
		}
		k := [2]string{c.From, c.To}
		if !seen[k] {
			seen[k] = true
			t.Edges = append(t.Edges, TeamEdge{From: c.From, To: c.To, Kind: EdgeWork, Label: c.Text})
		}
		if c.Tone == ToneFindings {
			for i := range t.Nodes {
				if t.Nodes[i].ID == c.To && t.Nodes[i].Tone != ToneNeeds {
					t.Nodes[i].Tone = ToneFindings
				}
			}
		}
	}
	t.Chips = chips
}

func stepName(s BlockID) string {
	if s == MergedToday {
		return "merged"
	}
	return string(s)
}

func (t *Team) countTones() {
	if you, ok := t.Node(YouID); ok {
		t.Needs = len(you.Needs)
	}
	for _, n := range t.Nodes {
		if !n.Agent() || !n.Running {
			continue
		}
		if n.Live() {
			t.Live++
			continue
		}
		switch n.Tone {
		case ToneNeeds:
		case ToneWorking, ToneFindings:
			t.Working++
		default:
			t.Idle++
		}
	}
}

func atWord(b Board) int {
	seen := map[string]bool{}
	for _, bl := range b.Blocks {
		if bl.Block.ID != YourWord {
			continue
		}
		for _, it := range bl.Items {
			if it.PR != nil {
				seen[it.ID] = true
			}
		}
	}
	return len(seen)
}

func WordWaits(n int) string {
	if n == 1 {
		return "1 pull request waits for your word"
	}
	return plural(n, "pull request") + " wait for your word"
}

func WordWaitsShort(n int) string {
	if n == 1 {
		return "1 waits for your word"
	}
	return strconv.Itoa(n) + " wait for your word"
}

func plural(n int, word string) string {
	s := strconv.Itoa(n) + " " + word
	if n != 1 {
		s += "s"
	}
	return s
}
