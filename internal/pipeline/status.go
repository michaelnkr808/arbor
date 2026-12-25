package pipeline

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

type TeamRole int

const (
	RoleLead TeamRole = iota
	RoleSpecialist
	RoleAgent
	RoleWorker
)

func (r TeamRole) Word() string {
	switch r {
	case RoleLead:
		return "lead"
	case RoleSpecialist:
		return "specialist"
	case RoleWorker:
		return "worker"
	case RoleAgent:
	}
	return ""
}

type LineSource int

const (
	LineNone LineSource = iota
	LineAsks
	LineTask
	LineMessage
	LineRecap
	LineLast
)

type TeamLine struct {
	Text string
	At   time.Time
}

type TeamAgent struct {
	Key, ProjectID, Name string
	Role                 TeamRole
	OwnerKey             string
	Word                 string
	Needs, Working       bool
	Running              bool
	Asks, Task, Message  TeamLine
	Recap, Last          TeamLine
}

func (a TeamAgent) Doing() (TeamLine, LineSource) {
	for _, c := range []struct {
		l   TeamLine
		src LineSource
	}{{a.Asks, LineAsks}, {a.Task, LineTask}, {a.Message, LineMessage}, {a.Recap, LineRecap}, {a.Last, LineLast}} {
		if strings.TrimSpace(c.l.Text) != "" {
			return c.l, c.src
		}
	}
	return TeamLine{}, LineNone
}

type StatusNeed struct {
	ProjectID, Project string
	Name, Line         string
	Asked              Ask
	When               time.Time
	Request            bool
	Key, RowKey        string
	RequestID          string
}

func NeedKey(key string) string { return "need:" + key }

type FinishedRun struct {
	ProjectID, Name, How string
	Ended                time.Time
}

type WorkerReport struct {
	ProjectID, Name, OwnerKey string
	Task, Branch              string
	At                        time.Time
}

type StatusFacts struct {
	Now        time.Time
	Projects   []Project
	Agents     []TeamAgent
	Needs      []StatusNeed
	Finished   []FinishedRun
	Reports    []WorkerReport
	Merged     []MergedPR
	Boards     []Board
	Looked     map[string]time.Time
	Oldest     time.Time
	MergedFull map[string]bool
	Folded     map[string]bool
	Open       map[string]bool
	Handed     []HandedResult
}

type HandedResult struct {
	ProjectID string
	From      string
	Text      string
	At        time.Time
}

var handedWords = map[string]bool{"clean": true, "findings": true, "passed": true, "failed": true, "pass": true, "fail": true, "ready": true}

func HandoffResult(text string) bool {
	f := strings.Fields(text)
	if len(f) == 0 {
		return false
	}
	w := strings.ToLower(strings.TrimRight(f[0], ".:,;!"))
	if handedWords[w] {
		return true
	}
	if w != "review" && w != "test" && w != "checks" {
		return false
	}
	end := strings.ToLower(strings.TrimRight(f[len(f)-1], ".!"))
	return len(f) >= 3 && strings.HasPrefix(f[1], "#") && handedWords[end]
}

type DoneKind int

const (
	DoneMerged DoneKind = iota
	DoneRun
	DoneReport
	DoneResult
)

type DoneItem struct {
	Kind      DoneKind
	ProjectID string
	Project   string
	Text      string
	At        time.Time
}

type RowKind int

const (
	RowProject RowKind = iota
	RowYou
	RowAgent
	RowWorkers
)

type TeamRow struct {
	Kind      RowKind
	Key       string
	ProjectID string
	Depth     int
	Project   Project
	Folded    bool
	Agents    int
	Needs     int
	Working   int
	Agent     TeamAgent
	Line      TeamLine
	Source    LineSource
	Chip      string
	Workers   int
	Open      bool
}

func (r TeamRow) Selectable() bool { return r.Kind != RowYou }

type Status struct {
	Now        time.Time
	Projects   int
	Needs      []StatusNeed
	Done       []DoneItem
	Merged     int
	Runs       int
	Reports    int
	Results    int
	Since      time.Time
	Capped     bool
	MergedMore bool
	Asks       int
	Working    int
	Idle       int
	Rows       []TeamRow
	sinceIn    map[string]time.Time
	moreIn     map[string]bool
	oldest     time.Time
}

func (s Status) ForProject(id string) Status {
	out := s
	out.Done, out.Merged, out.Runs, out.Reports, out.Results = nil, 0, 0, 0, 0
	for _, d := range s.Done {
		if d.ProjectID != id {
			continue
		}
		out.Done = append(out.Done, d)
		switch d.Kind {
		case DoneMerged:
			out.Merged++
		case DoneRun:
			out.Runs++
		case DoneReport:
			out.Reports++
		case DoneResult:
			out.Results++
		}
	}
	out.MergedMore = s.moreIn[id]
	if at, ok := s.sinceIn[id]; ok {
		out.Since = at
		out.Capped = !s.oldest.IsZero() && at.Before(s.oldest)
	}
	return out
}

func ProjectRowKey(id string) string    { return "project:" + id }
func WorkersRowKey(owner string) string { return "workers:" + owner }

const LookedDays = 14

func OldestCounted(now time.Time) time.Time {
	return StartOfDay(now).AddDate(0, 0, -(LookedDays - 1))
}

func StartOfDay(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
}

func BuildStatus(f StatusFacts) Status {
	s := Status{Now: f.Now, Projects: len(f.Projects)}
	names := map[string]string{}
	for _, p := range f.Projects {
		names[p.ID] = p.Name
	}
	s.Needs = append(s.Needs, f.Needs...)
	sort.SliceStable(s.Needs, func(i, j int) bool { return s.Needs[i].When.After(s.Needs[j].When) })

	from, earliest := doneFrom(f)
	s.Since = earliest
	rest := earliest
	if !earliest.IsZero() && !f.Oldest.IsZero() && earliest.Before(f.Oldest) {
		s.Capped, rest = true, f.Oldest
	}
	if rest.IsZero() {
		rest = StartOfDay(f.Now)
	}
	s.sinceIn, s.moreIn, s.oldest = map[string]time.Time{}, map[string]bool{}, f.Oldest
	for _, p := range f.Projects {
		if p.Repo != "" && f.MergedFull[strings.ToLower(p.Repo)] {
			s.MergedMore = true
			s.moreIn[p.ID] = true
		}
		if at, ok := f.Looked[p.ID]; ok && !at.IsZero() && !at.After(f.Now) {
			s.sinceIn[p.ID] = at
		}
	}
	inWindow := func(pid string, t time.Time) bool {
		start, ok := from[pid]
		if !ok {
			start = rest
		}
		return !t.IsZero() && !t.Before(start) && !t.After(f.Now.Add(time.Minute))
	}
	for _, m := range f.Merged {
		if _, ok := names[m.ProjectID]; !ok || !inWindow(m.ProjectID, m.MergedAt) {
			continue
		}
		text := "#" + strconv.Itoa(m.Number)
		if m.Title != "" {
			text += " " + m.Title
		}
		s.Done = append(s.Done, DoneItem{Kind: DoneMerged, ProjectID: m.ProjectID, Project: names[m.ProjectID], Text: text + " merged", At: m.MergedAt})
		s.Merged++
	}
	for _, r := range f.Finished {
		if _, ok := names[r.ProjectID]; !ok || !inWindow(r.ProjectID, r.Ended) {
			continue
		}
		how := r.How
		if how == "" {
			how = "ended"
		}
		s.Done = append(s.Done, DoneItem{Kind: DoneRun, ProjectID: r.ProjectID, Project: names[r.ProjectID], Text: r.Name + " " + how, At: r.Ended})
		s.Runs++
	}
	var results []doneResult
	for _, b := range f.Boards {
		pid := b.Project.ID
		if _, ok := names[pid]; !ok {
			continue
		}
		for _, it := range b.Items() {
			if it.PR == nil || it.Flow == nil {
				continue
			}
			for _, e := range it.Flow.History {
				text := resultText(e)
				if text == "" || !inWindow(pid, e.At) {
					continue
				}
				s.Done = append(s.Done, DoneItem{Kind: DoneResult, ProjectID: pid, Project: names[pid], Text: "#" + strconv.Itoa(it.PR.Number) + " " + text, At: e.At})
				s.Results++
				results = append(results, doneResult{pid: pid, number: it.PR.Number, branches: []string{it.Branch, it.PR.HeadRef}, at: e.At})
			}
		}
	}
	handed := map[string]bool{}
	for _, h := range f.Handed {
		if _, ok := names[h.ProjectID]; !ok || !inWindow(h.ProjectID, h.At) || !HandoffResult(h.Text) {
			continue
		}
		key := h.ProjectID + "\x00" + strings.ToLower(h.From) + "\x00" + h.Text
		if handed[key] {
			continue
		}
		handed[key] = true
		s.Done = append(s.Done, DoneItem{Kind: DoneResult, ProjectID: h.ProjectID, Project: names[h.ProjectID], Text: h.From + ": " + h.Text, At: h.At})
		s.Results++
	}
	for _, r := range f.Reports {
		if _, ok := names[r.ProjectID]; !ok || !inWindow(r.ProjectID, r.At) || sameAsResult(r, results) {
			continue
		}
		s.Done = append(s.Done, DoneItem{Kind: DoneReport, ProjectID: r.ProjectID, Project: names[r.ProjectID], Text: r.Name + " DONE", At: r.At})
		s.Reports++
	}
	sort.SliceStable(s.Done, func(i, j int) bool { return s.Done[i].At.After(s.Done[j].At) })

	for _, a := range f.Agents {
		if _, ok := names[a.ProjectID]; !ok {
			continue
		}
		switch {
		case a.Needs && a.Role != RoleWorker:
			s.Asks++
		case a.Working || a.Running:
			s.Working++
		default:
			s.Idle++
		}
	}

	chips := Chips(f.Boards)
	for _, p := range f.Projects {
		s.Rows = append(s.Rows, teamRows(f, p, chips)...)
	}
	return s
}

func doneFrom(f StatusFacts) (map[string]time.Time, time.Time) {
	out := map[string]time.Time{}
	var earliest time.Time
	for _, p := range f.Projects {
		at, ok := f.Looked[p.ID]
		if !ok || at.IsZero() || at.After(f.Now) {
			continue
		}
		if earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
		if !f.Oldest.IsZero() && at.Before(f.Oldest) {
			at = f.Oldest
		}
		out[p.ID] = at
	}
	return out, earliest
}

type doneResult struct {
	pid      string
	number   int
	branches []string
	at       time.Time
}

const sameWorkWithin = 30 * time.Minute

func sameAsResult(r WorkerReport, results []doneResult) bool {
	for _, res := range results {
		if res.pid != r.ProjectID {
			continue
		}
		if d := r.At.Sub(res.at); d < -sameWorkWithin || d > sameWorkWithin {
			continue
		}
		if namesPR(r.Task, res.number) {
			return true
		}
		for _, b := range res.branches {
			if b != "" && b == r.Branch {
				return true
			}
		}
	}
	return false
}

func namesPR(task string, number int) bool {
	want := "#" + strconv.Itoa(number)
	for i := 0; ; {
		j := strings.Index(task[i:], want)
		if j < 0 {
			return false
		}
		end := i + j + len(want)
		if end == len(task) || task[end] < '0' || task[end] > '9' {
			return true
		}
		i = end
	}
}

func resultText(e Evidence) string {
	if e.Known == Guessed || e.Use == CannotPlace {
		return ""
	}
	var kind string
	switch e.Kind {
	case EvidenceReview:
		kind = "review"
	case EvidenceTest:
		kind = "test"
	case EvidenceChecks:
		kind = "checks"
	default:
		return ""
	}
	switch e.Outcome {
	case OutcomeClean:
		return kind + " clean"
	case OutcomeFindings:
		return kind + " found problems"
	case OutcomePassed:
		return kind + " passed"
	case OutcomeFailed:
		return kind + " failed"
	case OutcomeNotSaid:
	}
	return ""
}

func Chips(boards []Board) map[string]string {
	out := map[string]string{}
	for _, b := range boards {
		for _, it := range b.Items() {
			if it.PR == nil {
				continue
			}
			step := it.Block
			if step == NeedsYou && it.From != "" {
				step = it.From
			}
			if step == Working && it.PR.Draft {
				step = Draft
			}
			chip := "#" + strconv.Itoa(it.PR.Number) + " " + string(step) + TrackMark(it)
			for _, a := range it.Agents {
				if _, ok := out[a.Key]; !ok {
					out[a.Key] = chip
				}
			}
		}
	}
	return out
}

func teamRows(f StatusFacts, p Project, chips map[string]string) []TeamRow {
	var mine []TeamAgent
	for _, a := range f.Agents {
		if a.ProjectID == p.ID {
			mine = append(mine, a)
		}
	}
	head := TeamRow{Kind: RowProject, Key: ProjectRowKey(p.ID), ProjectID: p.ID, Project: p, Folded: f.Folded[p.ID]}
	for _, a := range mine {
		head.Agents++
		if a.Needs && a.Role != RoleWorker {
			head.Needs++
		} else if a.Working || a.Running {
			head.Working++
		}
	}
	rows := []TeamRow{head}
	if head.Folded {
		return rows
	}
	rows = append(rows, TeamRow{Kind: RowYou, ProjectID: p.ID, Depth: 1, Needs: head.Needs})
	workers := map[string][]TeamAgent{}
	var top []TeamAgent
	known := map[string]bool{}
	for _, a := range mine {
		if a.Role != RoleWorker {
			known[a.Key] = true
		}
	}
	for _, a := range mine {
		if a.Role == RoleWorker && known[a.OwnerKey] {
			workers[a.OwnerKey] = append(workers[a.OwnerKey], a)
			continue
		}
		top = append(top, a)
	}
	sort.SliceStable(top, func(i, j int) bool {
		if top[i].Role != top[j].Role {
			return top[i].Role < top[j].Role
		}
		return strings.ToLower(top[i].Name) < strings.ToLower(top[j].Name)
	})
	lead := ""
	for _, a := range top {
		if a.Role == RoleLead {
			lead = a.Key
			break
		}
	}
	add := func(a TeamAgent, depth int) {
		line, src := a.Doing()
		rows = append(rows, TeamRow{Kind: RowAgent, Key: a.Key, ProjectID: p.ID, Depth: depth, Agent: a, Line: line, Source: src, Chip: chips[a.Key]})
		ws := workers[a.Key]
		if len(ws) == 0 {
			return
		}
		g := TeamRow{Kind: RowWorkers, Key: WorkersRowKey(a.Key), ProjectID: p.ID, Depth: depth + 1, Workers: len(ws), Open: f.Open[a.Key]}
		for _, w := range ws {
			if w.Needs {
				g.Needs++
			} else if w.Working || w.Running {
				g.Working++
			}
		}
		rows = append(rows, g)
		if !g.Open {
			return
		}
		sort.SliceStable(ws, func(i, j int) bool { return workerRank(ws[i]) < workerRank(ws[j]) })
		for _, w := range ws {
			line, src := w.Doing()
			rows = append(rows, TeamRow{Kind: RowAgent, Key: w.Key, ProjectID: p.ID, Depth: depth + 2, Agent: w, Line: line, Source: src, Chip: chips[w.Key]})
		}
	}
	for _, a := range top {
		depth := 2
		if a.Role == RoleSpecialist && lead != "" {
			depth = 3
		}
		add(a, depth)
	}
	return rows
}

func workerRank(a TeamAgent) int {
	switch {
	case a.Needs:
		return 0
	case a.Working || a.Running:
		return 1
	}
	return 2
}
