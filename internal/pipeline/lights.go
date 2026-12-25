package pipeline

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

type LightKind int

const (
	LightWork LightKind = iota
	LightPass
	LightNeed
)

type Light struct {
	Kind  LightKind
	Route []string
	At    float64
}

type Run struct {
	Kind  LightKind
	Route []string
	Start time.Time
	For   time.Duration
}

type Sight struct {
	Work   bool
	WorkAt time.Time
}

type Motion struct {
	opened  time.Time
	project string
	based   bool
	worked  bool
	passes  map[string]bool
	outs    []passed
	needs   map[string]bool
	places  map[string]workPlace
	runs    []Run
}

const (
	WorkLap    = 6 * time.Second
	passHop    = 900 * time.Millisecond
	passLeast  = 1400 * time.Millisecond
	needFor    = 2200 * time.Millisecond
	runGap     = 450 * time.Millisecond
	maxRuns    = 24
	FadeEvery  = 1400 * time.Millisecond
	fadeSteps  = 4
	taskWords  = "task"
	routeLimit = 16
	maxOuts    = 200
	passEarly  = 5 * time.Second
	passLate   = 30 * time.Minute
	cellSteps  = 8
	workReach  = 3.0
	paceShare  = 5
	PaceLeast  = 500 * time.Millisecond
)

func Head(at float64, cells int) float64 {
	if cells <= 0 {
		return 0
	}
	place := float64(int(min(1, max(0, at))*float64(cells)*cellSteps+0.5)) / cellSteps
	return place - 0.5
}

func HeadCell(at float64, cells int) int {
	return min(cells-1, max(0, int(at*float64(cells))))
}

func Glow(kind LightKind, head float64, cell, cells, tail int) float64 {
	behind := head - float64(cell)
	if kind == LightWork {
		away := max(behind, -behind)
		glow := 0.0
		switch {
		case away < 1:
			glow = 0.9 - 0.35*away
		case away < 2:
			glow = 0.55 - 0.3*(away-1)
		case away < workReach:
			glow = 0.25 * (workReach - away)
		}
		return glow * min(1, min(head+0.5, float64(cells)-0.5-head)/1.5)
	}
	if behind < 0 {
		return max(0, 1+behind)
	}
	return max(0, 1-behind/float64(tail+1))
}

func Pace(every, took time.Duration) time.Duration {
	return max(every, min(took*paceShare, PaceLeast))
}

func Usual(was, took time.Duration) time.Duration {
	return was + (min(took, PaceLeast/paceShare)-was)/4
}

func Fade(since time.Duration) float64 {
	at := float64(since%FadeEvery) / float64(FadeEvery) * 2
	if at > 1 {
		at = 2 - at
	}
	level := at * at * (3 - 2*at)
	return float64(int(level*fadeSteps+0.5)) / fadeSteps
}

func lapAt(now time.Time, lap time.Duration) float64 {
	return float64(now.UnixNano()%int64(lap)) / float64(lap)
}

func WatchFrom(projectID string, now time.Time) Motion {
	return Motion{opened: now, project: projectID}
}

func (mo Motion) Project() string { return mo.project }

func (mo Motion) Observe(t Team, s Sight, now time.Time) Motion {
	if mo.opened.IsZero() || mo.project != t.Project.ID {
		mo = WatchFrom(t.Project.ID, now)
	}
	var fresh []Run
	mo.passes, mo.outs, fresh = mo.newPasses(t)
	mo.needs, fresh = mo.newNeeds(t, fresh)
	if s.Work && (mo.worked || !s.WorkAt.Before(mo.opened)) {
		mo.places, fresh = mo.newPlaces(t, fresh)
		mo.worked = true
	}
	mo.based = true
	mo.runs = queueRuns(mo.runs, fresh, now)
	return mo
}

func queueRuns(old, fresh []Run, now time.Time) []Run {
	var out []Run
	next := now
	for _, r := range old {
		if !now.Before(r.Start.Add(r.For)) {
			continue
		}
		out = append(out, r)
		if at := r.Start.Add(runGap); at.After(next) {
			next = at
		}
	}
	for _, r := range fresh {
		if len(out) >= maxRuns {
			break
		}
		r.Start = next
		next = next.Add(runGap)
		out = append(out, r)
	}
	return out
}

type passed struct {
	key, from, to string
	at            time.Time
	heard         bool
}

func (t Team) nodeNamed(key, name string) string {
	if key != "" && t.Index(key) >= 0 {
		return key
	}
	for _, n := range t.Nodes {
		if n.Agent() && SameName(n.Name, name) {
			return n.ID
		}
	}
	return ""
}

func (t Team) passed() (sent, got []passed) {
	for _, n := range t.Nodes {
		if !n.Agent() {
			continue
		}
		for _, h := range append(append([]TeamHandoff(nil), n.Handoffs...), n.Passes...) {
			other := t.nodeNamed(h.OtherKey, h.Other)
			if other == "" || other == n.ID || h.At.IsZero() {
				continue
			}
			at := strconv.FormatInt(h.At.UnixNano(), 10)
			if h.Out {
				sent = append(sent, passed{key: "out\x00" + n.ID + "\x00" + other + "\x00" + at, from: n.ID, to: other, at: h.At})
				continue
			}
			got = append(got, passed{key: "in\x00" + other + "\x00" + n.ID + "\x00" + at, from: other, to: n.ID, at: h.At})
		}
	}
	for _, e := range t.Edges {
		if n, ok := t.Node(e.To); ok && e.Kind == EdgeTalk && e.Label == taskWords && n.Kind == NodeWorker && !e.At.IsZero() {
			sent = append(sent, passed{key: "task\x00" + e.To, from: e.From, to: e.To, at: e.At})
		}
	}
	older := func(ps []passed) {
		sort.SliceStable(ps, func(i, j int) bool { return ps[i].at.Before(ps[j].at) })
	}
	older(sent)
	older(got)
	return sent, got
}

func hears(outs []passed, g passed) int {
	best := -1
	for i, o := range outs {
		gap := g.at.Sub(o.at)
		if !o.heard && o.from == g.from && o.to == g.to && gap >= -passEarly && gap <= passLate {
			best = i
		}
	}
	return best
}

func (mo Motion) newPasses(t Team) (map[string]bool, []passed, []Run) {
	seen := map[string]bool{}
	for k := range mo.passes {
		seen[k] = true
	}
	outs := append([]passed(nil), mo.outs...)
	var fresh []Run
	light := func(p passed) {
		if !p.at.After(mo.opened) {
			return
		}
		if r, ok := passRun(t.Route(p.from, p.to)); ok {
			fresh = append(fresh, r)
		}
	}
	sent, got := t.passed()
	for _, p := range sent {
		if !seen[p.key] {
			seen[p.key] = true
			outs = append(outs, p)
			light(p)
		}
	}
	for _, p := range got {
		if seen[p.key] {
			continue
		}
		seen[p.key] = true
		if i := hears(outs, p); i >= 0 {
			outs[i].heard = true
			continue
		}
		light(p)
	}
	return seen, outs[max(0, len(outs)-maxOuts):], fresh
}

func passRun(route []string) (Run, bool) {
	if len(route) < 2 {
		return Run{}, false
	}
	return Run{Kind: LightPass, Route: route, For: max(passLeast, time.Duration(len(route)-1)*passHop)}, true
}

func (mo Motion) newNeeds(t Team, fresh []Run) (map[string]bool, []Run) {
	you, _ := t.Node(YouID)
	now := map[string]bool{}
	for _, n := range you.Needs {
		now[n.Key] = true
		if !mo.based || mo.needs[n.Key] {
			continue
		}
		from := ""
		if n.AgentKey != "" && t.Index(n.AgentKey) >= 0 {
			from = n.AgentKey
		} else if lead, ok := t.Lead(); ok {
			from = lead.ID
		}
		if from != "" {
			fresh = append(fresh, Run{Kind: LightNeed, Route: []string{from, YouID}, For: needFor})
		}
	}
	return now, fresh
}

type workPlace struct {
	key, at, owner string
	stage          BlockID
}

func stageOf(it Item) BlockID {
	if it.Flow == nil {
		if it.Block == NeedsYou {
			return it.From
		}
		return it.Block
	}
	blocks := it.Flow.Blocks
	if len(blocks) > 0 && blocks[0] == NeedsYou {
		blocks = it.Flow.From
	}
	if len(blocks) == 0 || it.Flow.Guessed && (blocks[0] == InTest || blocks[0] == YourWord) {
		return ""
	}
	return blocks[0]
}

func (t Team) placeOf(it Item) workPlace {
	p := workPlace{key: strings.ToLower(it.PR.Repo) + "#" + strconv.Itoa(it.PR.Number), stage: stageOf(it)}
	for _, a := range it.Agents {
		if t.Index(a.Key) >= 0 {
			p.owner = a.Key
			break
		}
	}
	switch p.stage {
	case Working, Draft, InFix:
		p.at = p.owner
		if p.at == "" {
			p.at = StepID(InReview)
		}
	case Ready:
		p.at = StepID(InReview)
	case InTest:
		p.at = StepID(InTest)
		for _, n := range t.Nodes {
			if n.Linked == it.PR.Number && n.ID != p.owner {
				p.at = n.ID
				break
			}
		}
	case InReview, InCheck, YourWord, MergedToday, NeedsYou:
		p.at = StepID(p.stage)
	}
	return p
}

func (t Team) workPlaces() []workPlace {
	var out []workPlace
	seen := map[string]bool{}
	add := func(it Item) {
		if it.PR == nil {
			return
		}
		if p := t.placeOf(it); !seen[p.key] {
			seen[p.key] = true
			out = append(out, p)
		}
	}
	for _, c := range t.Chips {
		add(c.Item)
	}
	for _, s := range t.Steps() {
		for _, it := range s.Items {
			add(it)
		}
	}
	return out
}

func (mo Motion) newPlaces(t Team, fresh []Run) (map[string]workPlace, []Run) {
	places := map[string]workPlace{}
	for k, v := range mo.places {
		places[k] = v
	}
	for _, p := range t.workPlaces() {
		was, known := places[p.key]
		if known && p.stage == "" {
			continue
		}
		places[p.key] = p
		if !mo.worked || p.stage == "" || !known && p.stage == MergedToday || known && (was.stage == "" || was.stage == p.stage) {
			continue
		}
		from := was.at
		if !known || t.Index(from) < 0 {
			from = p.owner
			if p.stage == InFix {
				from = StepID(InReview)
			}
		}
		if from == "" || from == p.at {
			continue
		}
		if r, ok := passRun(t.Route(from, p.at)); ok {
			fresh = append(fresh, r)
		}
	}
	return places, fresh
}

func isStep(id string) bool { return strings.HasPrefix(id, stepPrefix) }

func (t Team) upFrom(id string) []string {
	out := []string{id}
	for len(out) < routeLimit {
		n, ok := t.Node(out[len(out)-1])
		if !ok || n.Owner == "" || n.Owner == n.ID {
			break
		}
		out = append(out, n.Owner)
	}
	return out
}

func (t Team) Route(from, to string) []string {
	if from == to || t.Index(from) < 0 || t.Index(to) < 0 {
		return nil
	}
	if isStep(from) || isStep(to) {
		return []string{from, to}
	}
	up, down := t.upFrom(from), t.upFrom(to)
	for i, a := range up {
		for j, b := range down {
			if a != b {
				continue
			}
			out := append([]string(nil), up[:i+1]...)
			for k := j - 1; k >= 0; k-- {
				out = append(out, down[k])
			}
			return out
		}
	}
	return nil
}

func phaseOf(id string) time.Duration {
	h := uint32(2166136261)
	for i := 0; i < len(id); i++ {
		h = (h ^ uint32(id[i])) * 16777619
	}
	return WorkLap * time.Duration(h%1000) / 1000
}

func (mo Motion) Lights(t Team, now time.Time) []Light {
	var out []Light
	for _, n := range t.Nodes {
		if !n.Busy || !n.Running || n.Owner == "" {
			continue
		}
		out = append(out, Light{Kind: LightWork, Route: []string{n.Owner, n.ID}, At: lapAt(now.Add(phaseOf(n.ID)), WorkLap)})
	}
	for _, kind := range []LightKind{LightPass, LightNeed} {
		for _, r := range mo.runs {
			since := now.Sub(r.Start)
			if r.Kind != kind || since < 0 || since >= r.For {
				continue
			}
			out = append(out, Light{Kind: kind, Route: r.Route, At: float64(since) / float64(r.For)})
		}
	}
	return out
}

func (mo Motion) Running(now time.Time) bool {
	for _, r := range mo.runs {
		if now.Before(r.Start.Add(r.For)) {
			return true
		}
	}
	return false
}

func (t Team) Busy() bool {
	for _, n := range t.Nodes {
		if n.Busy && n.Running && n.Owner != "" {
			return true
		}
	}
	return false
}
