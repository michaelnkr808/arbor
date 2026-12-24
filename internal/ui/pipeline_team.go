package ui

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

type TeamView struct {
	Team     pipeline.Team
	Selected string
	Picked   string
	Now      time.Time
	Status   pipeline.Status
	Keys     string
	Lights   []pipeline.Light
	Fade     float64
	Lit      *bool
}

type fcls int

const (
	fcText fcls = iota
	fcDim
	fcBorder
	fcSel
	fcNeeds
	fcWorking
	fcDone
	fcFind
	fcHead
)

func fcStyle(c fcls) lipgloss.Style {
	switch c {
	case fcDim:
		return ThemeOn(ThemeDim)
	case fcBorder:
		return ThemeOn(ThemeBorder)
	case fcSel:
		return ThemeOn(ThemeAccent).Bold(true)
	case fcNeeds:
		return ThemeOn(ThemeNeeds)
	case fcWorking:
		return ThemeOn(ThemeWorking)
	case fcDone:
		return ThemeOn(ThemeDone)
	case fcFind:
		return ThemeOn(ThemeKilled)
	case fcHead:
		return ThemeOn(ThemeText).Bold(true)
	case fcText:
	}
	return ThemeOn(ThemeText)
}

const (
	dUp = 1 << iota
	dDown
	dLeft
	dRight
)

type lineStyle int

const (
	lsSingle lineStyle = iota
	lsDouble
	lsDashed
)

type fcell struct {
	r      rune
	cont   bool
	cls    fcls
	dirs   int
	hs, vs lineStyle
	text   bool
	paint  paint
}

type flowCanvas struct {
	w, h  int
	cells [][]fcell
}

func newFlowCanvas(w, h int) *flowCanvas {
	c := &flowCanvas{w: max(0, w), h: max(0, h), cells: make([][]fcell, max(0, h))}
	for i := range c.cells {
		row := make([]fcell, c.w)
		for j := range row {
			row[j] = fcell{r: ' ', cls: fcText}
		}
		c.cells[i] = row
	}
	return c
}

func (c *flowCanvas) put(row, col int, s string, cls fcls) int {
	if row < 0 || row >= c.h {
		return col
	}
	for _, r := range s {
		rw := ansi.StringWidth(string(r))
		if rw <= 0 {
			continue
		}
		if col < 0 {
			col += rw
			continue
		}
		if col+rw > c.w {
			break
		}
		c.cells[row][col] = fcell{r: r, cls: cls, text: true}
		for k := 1; k < rw; k++ {
			c.cells[row][col+k] = fcell{cont: true, cls: cls, text: true}
		}
		col += rw
	}
	return col
}

func (c *flowCanvas) free(row, col int) bool {
	if row < 0 || row >= c.h || col < 0 || col >= c.w {
		return false
	}
	cell := c.cells[row][col]
	return !cell.text || cell.r == ' ' && !cell.cont
}

func (c *flowCanvas) link(row, col, dirs int, st lineStyle, cls fcls) {
	if row < 0 || row >= c.h || col < 0 || col >= c.w {
		return
	}
	cell := c.cells[row][col]
	if cell.text && (cell.r != ' ' || cell.cont) {
		return
	}
	if cell.text {
		cell = fcell{r: ' '}
	}
	if dirs&(dLeft|dRight) != 0 {
		cell.hs = st
	}
	if dirs&(dUp|dDown) != 0 {
		cell.vs = st
	}
	cell.dirs |= dirs
	cell.cls = cls
	cell.r = glyph(cell.dirs, cell.hs, cell.vs)
	c.cells[row][col] = cell
}

func (c *flowCanvas) hline(row, from, to int, st lineStyle, cls fcls) {
	if from > to {
		from, to = to, from
	}
	for x := from; x <= to; x++ {
		d := 0
		if x > from {
			d |= dLeft
		}
		if x < to {
			d |= dRight
		}
		if from == to {
			d = dLeft | dRight
		}
		c.link(row, x, d, st, cls)
	}
}

func (c *flowCanvas) vline(col, from, to int, st lineStyle, cls fcls) {
	if from > to {
		from, to = to, from
	}
	for y := from; y <= to; y++ {
		d := 0
		if y > from {
			d |= dUp
		}
		if y < to {
			d |= dDown
		}
		if from == to {
			d = dUp | dDown
		}
		c.link(y, col, d, st, cls)
	}
}

func glyph(dirs int, hs, vs lineStyle) rune {
	h := dirs&(dLeft|dRight) != 0
	v := dirs&(dUp|dDown) != 0
	if h && !v {
		switch hs {
		case lsDouble:
			return '═'
		case lsDashed:
			return '┄'
		case lsSingle:
		}
		return '─'
	}
	if v && !h {
		switch vs {
		case lsDouble:
			return '║'
		case lsDashed:
			return '┆'
		case lsSingle:
		}
		return '│'
	}
	if hs == lsDouble && vs == lsDouble {
		switch dirs {
		case dDown | dRight:
			return '╔'
		case dDown | dLeft:
			return '╗'
		case dUp | dRight:
			return '╚'
		case dUp | dLeft:
			return '╝'
		case dUp | dDown | dRight:
			return '╠'
		case dUp | dDown | dLeft:
			return '╣'
		case dDown | dLeft | dRight:
			return '╦'
		case dUp | dLeft | dRight:
			return '╩'
		}
		return '╬'
	}
	if dirs == dUp|dDown|dLeft|dRight {
		switch {
		case hs == lsDouble:
			return '╪'
		case vs == lsDouble:
			return '╫'
		}
		return '┼'
	}
	switch dirs {
	case dDown | dRight:
		return '╭'
	case dDown | dLeft:
		return '╮'
	case dUp | dRight:
		return '╰'
	case dUp | dLeft:
		return '╯'
	case dUp | dDown | dRight:
		if vs == lsDouble {
			return '╟'
		}
		return '├'
	case dUp | dDown | dLeft:
		if vs == lsDouble {
			if hs == lsDouble {
				return '╣'
			}
			return '╢'
		}
		return '┤'
	case dDown | dLeft | dRight:
		return '┬'
	case dUp | dLeft | dRight:
		return '┴'
	}
	return '┼'
}

func (c *flowCanvas) box(row, col, w, h int, title string, titleCls fcls, dashed bool, cls fcls) {
	if w < 2 || h < 2 {
		return
	}
	hz, vt := "─", "│"
	if dashed {
		hz, vt = "┄", "┆"
	}
	c.put(row, col, "╭", cls)
	next := col + 1
	if title != "" && w > 5 {
		next = c.put(row, c.put(row, next, hz, cls), " "+ansi.Truncate(title, w-5, "…")+" ", titleCls)
	}
	c.put(row, next, strings.Repeat(hz, max(0, col+w-1-next)), cls)
	c.put(row, col+w-1, "╮", cls)
	for r := row + 1; r < row+h-1; r++ {
		c.put(r, col, vt, cls)
		c.put(r, col+w-1, vt, cls)
		c.put(r, col+1, strings.Repeat(" ", w-2), fcText)
	}
	c.put(row+h-1, col, "╰"+strings.Repeat(hz, w-2)+"╯", cls)
}

func (c *flowCanvas) lines() []string {
	out := make([]string, c.h)
	for i, row := range c.cells {
		var b, run strings.Builder
		cur, painted := fcText, paint{}
		flush := func() {
			if run.Len() > 0 {
				b.WriteString(painted.style(cur).Render(run.String()))
				run.Reset()
			}
		}
		for _, cell := range row {
			if cell.cont {
				continue
			}
			if cell.cls != cur || cell.paint != painted {
				flush()
				cur, painted = cell.cls, cell.paint
			}
			run.WriteRune(cell.r)
		}
		flush()
		out[i] = b.String()
	}
	return out
}

func (c *flowCanvas) plain() []string {
	out := make([]string, c.h)
	for i, row := range c.cells {
		var b strings.Builder
		for _, cell := range row {
			if !cell.cont {
				b.WriteRune(cell.r)
			}
		}
		out[i] = strings.TrimRight(b.String(), " ")
	}
	return out
}

func toneCls(t pipeline.Tone) fcls {
	switch t {
	case pipeline.ToneNeeds:
		return fcNeeds
	case pipeline.ToneWorking:
		return fcWorking
	case pipeline.ToneDone:
		return fcDone
	case pipeline.ToneFindings:
		return fcFind
	case pipeline.ToneOff:
		return fcDim
	case pipeline.ToneIdle:
	}
	return fcDim
}

func toneMark(t pipeline.Tone) string {
	switch t {
	case pipeline.ToneNeeds:
		return "◆"
	case pipeline.ToneWorking:
		return "●"
	case pipeline.ToneDone:
		return "✓"
	case pipeline.ToneFindings:
		return "✗"
	case pipeline.ToneOff:
		return "◌"
	case pipeline.ToneIdle:
	}
	return "○"
}

func nodeTitle(n pipeline.TeamNode) string {
	return nodeTitleFit(n, 0)
}

func nodeTitleFit(n pipeline.TeamNode, room int) string {
	switch n.Kind {
	case pipeline.NodeYou:
		if n.Tone == pipeline.ToneNeeds {
			return "◆ you"
		}
		return "◇ you"
	case pipeline.NodeStep:
		return n.Name
	case pipeline.NodeLead, pipeline.NodeSpecialist, pipeline.NodeAgent, pipeline.NodeWorker:
	}
	name, tail := n.Name, ""
	if n.Running {
		full := pipeAgentName(pipeline.Agent{Name: n.Name, Program: n.Program, Model: n.Model})
		tail = strings.TrimPrefix(full, n.Name)
	}
	badge := tail != ""
	if n.Kind == pipeline.NodeLead {
		tail += " · lead"
	}
	head := toneMark(n.Tone) + " "
	if over := ansi.StringWidth(head+name+tail) - room; badge && room > 0 && over > 0 {
		if keep := ansi.StringWidth(name) - over - 1; keep >= 1 {
			name = ansi.Truncate(name, keep, "") + "…"
		}
	}
	return head + name + tail
}

func shortAge(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return pipeline.Age(now, t)
}

func labelAge(label string, now, at time.Time) string {
	label = OneLine(label)
	if a := shortAge(now, at); a != "" {
		if label == "" {
			return a
		}
		return label + " · " + a
	}
	return label
}

func fitText(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(OneLine(s), w, "…")
}

func wrapTo(s string, w, n int) []string {
	if w <= 0 || n <= 0 {
		return nil
	}
	words := strings.Fields(OneLine(s))
	var out []string
	cur := ""
	for _, wd := range words {
		switch {
		case cur == "":
			cur = wd
		case ansi.StringWidth(cur)+1+ansi.StringWidth(wd) <= w:
			cur += " " + wd
		default:
			out = append(out, cur)
			cur = wd
		}
		if len(out) == n {
			break
		}
	}
	if cur != "" && len(out) < n {
		out = append(out, cur)
	}
	if len(out) == n && len(strings.Join(out, " ")) < len(strings.Join(words, " ")) {
		out[n-1] = ansi.Truncate(out[n-1]+" …", w, "…")
		if !strings.HasSuffix(out[n-1], "…") {
			out[n-1] = ansi.Truncate(out[n-1], max(1, w-1), "") + "…"
		}
	}
	for i := range out {
		out[i] = ansi.Truncate(out[i], w, "…")
	}
	return out
}

type nodeBox struct {
	x, y, w, h int
}

func (b nodeBox) mid() int   { return b.y + b.h/2 }
func (b nodeBox) right() int { return b.x + b.w - 1 }

type teamLayout struct {
	v      TeamView
	c      *flowCanvas
	boxes  map[string]nodeBox
	now    time.Time
	top    string
	lanes  []lane
	steps  []pipeline.TeamNode
	askers []pipeline.TeamNode
	wires  wires
}

type lane struct {
	head     pipeline.TeamNode
	kids     []pipeline.TeamNode
	ownChips bool
}

func (l lane) rows() int {
	n := len(l.kids)
	if l.ownChips || n == 0 {
		n++
	}
	return n
}

func teamParts(t pipeline.Team) (top pipeline.TeamNode, lanes []lane, steps []pipeline.TeamNode) {
	topID := pipeline.YouID
	if lead, ok := t.Lead(); ok {
		topID, top = lead.ID, lead
	} else {
		top, _ = t.Node(pipeline.YouID)
	}
	for _, n := range t.Nodes {
		switch {
		case n.Kind == pipeline.NodeStep:
			steps = append(steps, n)
		case n.Owner == topID && n.ID != topID && n.Kind != pipeline.NodeYou:
			l := lane{head: n, kids: t.Children(n.ID)}
			for _, c := range t.Chips {
				if c.From == n.ID || c.To == n.ID {
					l.ownChips = true
				}
			}
			lanes = append(lanes, l)
		}
	}
	return top, lanes, steps
}

func edgeBetween(t pipeline.Team, a, b string, kind pipeline.TeamEdgeKind) (pipeline.TeamEdge, bool) {
	for _, e := range t.Edges {
		if e.Kind == kind && (e.From == a && e.To == b || e.From == b && e.To == a) {
			return e, true
		}
	}
	return pipeline.TeamEdge{}, false
}

func talkBetween(t pipeline.Team, a, b string) (pipeline.TeamEdge, bool) {
	if e, ok := edgeBetween(t, a, b, pipeline.EdgeTalk); ok {
		return e, true
	}
	return edgeBetween(t, a, b, pipeline.EdgeYou)
}

const (
	teamWideLeast = 100
	teamBottom    = 8
)

func RenderTeam(v TeamView, width, height int) []string {
	width, height = max(1, width), max(1, height)
	var out []string
	if height > teamBottom+6 {
		if lines, ok := renderTeamWide(v, width, height-teamBottom); ok {
			out = append(lines, teamBottomLines(v, width, teamBottom, true)...)
		}
	}
	if out == nil {
		out = renderTeamOutline(v, width, height)
	}
	for i := range out {
		out[i] = ThemePad(ansi.Truncate(out[i], width, ""), width, "")
	}
	for len(out) < height {
		out = append(out, ThemePad(ThemeOn(ThemeText).Render(""), width, ""))
	}
	return out[:height]
}

func TeamPicture(v TeamView, width int) []string {
	v.Lights, v.Fade, v.Lit = nil, 0, nil
	for h := 30; h <= 400; h += 6 {
		c, ok := drawTeamWide(v, width, h, true)
		if ok {
			return c.plain()
		}
	}
	c := newFlowCanvas(width, 0)
	_ = c
	return stripAll(renderTeamOutline(v, width, 400))
}

func stripAll(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, strings.TrimRight(ansi.Strip(l), " "))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func renderTeamWide(v TeamView, width, height int) ([]string, bool) {
	if width < teamWideLeast {
		return nil, false
	}
	c, ok := drawTeamWide(v, width, height, false)
	if !ok {
		return nil, false
	}
	return c.lines(), true
}

type widths struct {
	you, g0, lead, g1, c2, g2, c3, work, step int
}

func teamWidths(width int, hasC3, hasLead bool) (widths, bool) {
	least := widths{you: 12, g0: 6, lead: 14, g1: 10, c2: 15, work: 10, step: 14}
	want := widths{you: 22, g0: 8, lead: 26, g1: 24, c2: 26, work: 22, step: 24}
	if !hasLead {
		least.g0, least.lead, want.g0, want.lead = 0, 0, 0, 0
	}
	if hasC3 {
		least.g2, least.c3 = 6, 14
		want.g2, want.c3 = 12, 24
	}
	sum := func(w widths) int {
		return 1 + w.you + w.g0 + w.lead + w.g1 + w.c2 + w.g2 + w.c3 + w.work + 3 + w.step + 1
	}
	if sum(least) > width {
		return widths{}, false
	}
	w := least
	grow := []*int{&w.g1, &w.c2, &w.lead, &w.step, &w.work, &w.you, &w.c3, &w.g2}
	caps := []int{want.g1, want.c2, want.lead, want.step, want.work, want.you, want.c3, want.g2}
	for sum(w) < width {
		moved := false
		for i, p := range grow {
			if *p < caps[i] && sum(w) < width {
				*p++
				moved = true
			}
		}
		if !moved {
			w.work += width - sum(w)
		}
	}
	return w, true
}

func drawTeamWide(v TeamView, width, height int, picture bool) (*flowCanvas, bool) {
	t := v.Team
	top, lanes, steps := teamParts(t)
	hasC3 := false
	for _, l := range lanes {
		if len(l.kids) > 0 {
			hasC3 = true
		}
	}
	w, ok := teamWidths(width, hasC3, top.Kind == pipeline.NodeLead)
	if !ok {
		return nil, false
	}
	var askers []pipeline.TeamNode
	for _, e := range t.Edges {
		if e.Kind == pipeline.EdgeAsk && e.From != top.ID {
			if n, ok := t.Node(e.From); ok {
				askers = append(askers, n)
			}
		}
	}
	bus := min(2, len(askers))
	diag := height - 2
	subrows := 0
	for _, l := range lanes {
		subrows += l.rows()
	}
	busRows := 0
	if bus > 0 {
		busRows = bus + 1
	}
	stepH := 4
	stepsNeed := func(h int) int { return len(steps)*(h+1) - 1 }
	if stepsNeed(stepH) > diag {
		stepH = 3
	}
	if stepsNeed(stepH) > diag {
		return nil, false
	}
	bh, gap := 0, 1
	for _, h := range []int{5, 4, 3} {
		if max(1, subrows)*(h+1)-1+busRows <= diag && h+busRows <= diag {
			bh = h
			break
		}
	}
	hidden := 0
	if bh == 0 && picture {
		return nil, false
	}
	if bh == 0 {
		bh, gap = 3, 0
		room := diag - busRows - 1
		for len(lanes) > 1 && subrows*bh > room {
			subrows -= lanes[len(lanes)-1].rows()
			lanes = lanes[:len(lanes)-1]
			hidden++
		}
		if subrows*bh+busRows > diag {
			return nil, false
		}
	}
	if top.Kind == pipeline.NodeLead && max(1, subrows)*(bh+1)-1 < 5 && diag < 5+busRows {
		return nil, false
	}
	if spare := diag - busRows - (max(1, subrows)*(bh+1) - 1); spare > 0 && !picture {
		gap += min(2, spare/max(1, subrows))
	}
	stepHs := make([]int, len(steps))
	for i := range stepHs {
		stepHs[i] = stepH
	}
	grown := stepsNeed(stepH)
	for more := true; more && grown < diag; {
		more = false
		for i, s := range steps {
			if grown < diag && stepHs[i]-2 < len(s.Items) && stepHs[i] < 8 {
				stepHs[i]++
				grown++
				more = true
			}
		}
	}
	stepGap := 1
	if spare := max(1, subrows)*(bh+gap) - gap - grown; spare > 0 && len(steps) > 1 {
		stepGap += min(2, spare/(len(steps)-1))
	}
	c := newFlowCanvas(width, height)
	L := &teamLayout{v: v, c: c, boxes: map[string]nodeBox{}, wires: wires{}, now: v.Now, top: top.ID, lanes: lanes, steps: steps, askers: askers[:bus]}
	L.summary(width)
	y0 := 2
	x := 1
	youX := x
	leadX := youX + w.you + w.g0
	trunkX := leadX + w.lead + 1
	c2X := leadX + w.lead + w.g1
	c3X := c2X + w.c2 + w.g2
	stepX := width - 1 - w.step
	workTrunk := stepX - 3

	lanesSpan := max(1, subrows)*(bh+gap) - gap
	leadH := min(max(bh, 7), max(lanesSpan, bh))
	if top.Kind != pipeline.NodeLead {
		leadH = min(max(bh, 6), max(lanesSpan, bh))
	}
	leadY := y0 + max(0, (lanesSpan-leadH)/2)
	youH := min(leadH, 6)
	if top.Kind == pipeline.NodeLead {
		L.boxes[top.ID] = nodeBox{leadX, leadY, w.lead, leadH}
		L.boxes[pipeline.YouID] = nodeBox{youX, leadY, w.you, youH}
	} else {
		L.boxes[pipeline.YouID] = nodeBox{youX, leadY, w.you, leadH}
		trunkX = youX + w.you + 1
	}
	row := y0
	type sub struct {
		id     string
		y      int
		inC3   bool
		parent string
	}
	var subs []sub
	for _, l := range lanes {
		L.boxes[l.head.ID] = nodeBox{c2X, row, w.c2, bh}
		subs = append(subs, sub{id: l.head.ID, y: row})
		r := row
		if l.ownChips {
			r += bh + gap
		}
		for _, k := range l.kids {
			L.boxes[k.ID] = nodeBox{c3X, r, w.c3, bh}
			subs = append(subs, sub{id: k.ID, y: r, inC3: true, parent: l.head.ID})
			r += bh + gap
		}
		row += l.rows() * (bh + gap)
	}
	lanesEnd := y0 + lanesSpan
	sy := y0
	for i, s := range steps {
		L.boxes[s.ID] = nodeBox{stepX, sy, w.step, stepHs[i]}
		sy += stepHs[i] + stepGap
	}

	var shown []pipeline.TeamNode
	for _, a := range L.askers {
		if _, ok := L.boxes[a.ID]; ok {
			shown = append(shown, a)
		}
	}
	L.askers = shown
	if hidden > 0 {
		c.put(lanesEnd, c2X, "+"+strconv.Itoa(hidden)+" more agents, a taller window shows them", fcDim)
	}
	L.drawYouAndLead(top, w)
	riserBase := c2X - 2
	labelEnd := c2X - 2
	if len(L.askers) > 0 {
		labelEnd = c2X - 3 - len(L.askers)
	}
	for _, l := range lanes {
		b := L.boxes[l.head.ID]
		e, _ := talkBetween(t, top.ID, l.head.ID)
		st, cls := lsSingle, fcBorder
		if e.Old || !e.Talked() {
			st, cls = lsDashed, fcDim
		}
		c.hline(b.mid(), trunkX, c2X-1, st, cls)
		tm := L.boxes[top.ID]
		L.wires.add(top.ID, l.head.ID, spot{tm.mid(), tm.right() + 1}, spot{tm.mid(), trunkX}, spot{b.mid(), trunkX}, spot{b.mid(), c2X - 1})
		if e.From == l.head.ID {
			c.put(b.mid(), trunkX+1, "◀", fcText)
		} else {
			c.put(b.mid(), c2X-1, "▶", fcText)
		}
		if e.Talked() {
			c.put(b.mid()-1, trunkX+2, fitText(labelAge(e.Label, v.Now, e.At), labelEnd-trunkX-2), fcDim)
		}
	}
	if len(lanes) > 0 {
		first, last := L.boxes[lanes[0].head.ID].mid(), L.boxes[lanes[len(lanes)-1].head.ID].mid()
		tb := L.boxes[top.ID]
		st, cls := lsDashed, fcDim
		for _, l := range lanes {
			if e, _ := talkBetween(t, top.ID, l.head.ID); !e.Old && e.Talked() {
				st, cls = lsSingle, fcBorder
			}
		}
		if lo, hi := min(first, tb.mid()), max(last, tb.mid()); lo < hi {
			c.vline(trunkX, lo, hi, lsSingle, fcBorder)
		}
		c.hline(tb.mid(), tb.right()+1, trunkX, st, cls)
	}
	for _, s := range subs {
		if !s.inC3 {
			continue
		}
		pb, kb := L.boxes[s.parent], L.boxes[s.id]
		e, _ := talkBetween(t, s.parent, s.id)
		st, cls := lsSingle, fcBorder
		if e.Old || !e.Talked() {
			st, cls = lsDashed, fcDim
		}
		gx := pb.right() + 2
		L.wires.add(s.parent, s.id, spot{pb.mid(), pb.right() + 1}, spot{pb.mid(), gx}, spot{kb.mid(), gx}, spot{kb.mid(), c3X - 1})
		if kb.mid() == pb.mid() {
			c.hline(kb.mid(), pb.right()+1, c3X-1, st, cls)
		} else {
			c.hline(pb.mid(), pb.right()+1, gx, st, cls)
			c.vline(gx, pb.mid(), kb.mid(), st, cls)
			c.hline(kb.mid(), gx, c3X-1, st, cls)
		}
		if e.From == s.id {
			c.put(kb.mid(), gx+1, "◀", fcText)
		} else {
			c.put(kb.mid(), c3X-1, "▶", fcText)
		}
		if e.Talked() {
			c.put(kb.mid()-1, gx+2, fitText(labelAge(e.Label, v.Now, e.At), c3X-gx-3), fcDim)
		}
	}

	trunkRows := []int{}
	for _, s := range subs {
		b := L.boxes[s.id]
		var chips []pipeline.TeamChip
		for _, ch := range t.Chips {
			if ch.From == s.id || ch.To == s.id {
				chips = append(chips, ch)
			}
		}
		if len(chips) == 0 {
			continue
		}
		if !s.inC3 {
			has := false
			for _, l := range lanes {
				if l.head.ID == s.id && (l.ownChips || len(l.kids) == 0) {
					has = true
				}
			}
			if !has {
				continue
			}
		}
		y := b.mid()
		start := b.right() + 1
		out, in, pending := false, false, true
		for _, ch := range chips {
			if ch.From == s.id {
				out = true
			} else {
				in = true
			}
			if !ch.Pending {
				pending = false
			}
		}
		st := lsDouble
		cls := fcBorder
		if pending {
			st, cls = lsDashed, fcDim
		}
		if pending {
			c.hline(y, start, workTrunk-2, st, cls)
		} else {
			c.hline(y, start, workTrunk, st, cls)
			trunkRows = append(trunkRows, y)
		}
		if in {
			c.put(y, start, "◀", fcText)
		}
		if out && !pending {
			c.put(y, workTrunk-1, "▶", fcText)
		}
		drawChips(c, y, start+2, workTrunk-2, chips)
		for _, st := range steps {
			sb := L.boxes[st.ID]
			L.wires.add(s.id, st.ID, spot{y, start}, spot{y, workTrunk}, spot{sb.mid(), workTrunk}, spot{sb.mid(), stepX - 1})
		}
	}
	stepRows := []int{}
	for _, s := range steps {
		targeted := false
		for _, ch := range t.Chips {
			if ch.To == s.ID || ch.From == s.ID {
				targeted = true
			}
		}
		if targeted {
			b := L.boxes[s.ID]
			c.hline(b.mid(), workTrunk, stepX-1, lsDouble, fcBorder)
			c.put(b.mid(), stepX-1, "▶", fcText)
			stepRows = append(stepRows, b.mid())
		}
	}
	if all := append(append([]int(nil), trunkRows...), stepRows...); len(all) > 1 || len(trunkRows) > 0 && len(stepRows) > 0 {
		lo, hi := all[0], all[0]
		for _, r := range all {
			lo, hi = min(lo, r), max(hi, r)
		}
		c.vline(workTrunk, lo, hi, lsDouble, fcBorder)
	}
	for i, s := range steps {
		if i > 0 {
			b := L.boxes[s.ID]
			cx := b.x + b.w/2
			c.put(b.y-1, cx, "▼", fcDim)
			L.wires.add(steps[i-1].ID, s.ID, spot{b.y - 1, cx})
		}
	}

	for i, a := range L.askers {
		b := L.boxes[a.ID]
		busY := lanesEnd + 1 + i
		if busY >= y0+diag {
			break
		}
		rx := riserBase - i
		if b.x > c3X-1 && hasC3 {
			rx = c3X - 2 - i
		}
		yb := L.boxes[pipeline.YouID]
		ux := yb.x + 3 + i*2
		ry := min(b.y+b.h-2, b.mid()+1)
		c.hline(ry, rx, b.x-1, lsSingle, fcNeeds)
		c.vline(rx, ry, busY, lsSingle, fcNeeds)
		c.hline(busY, ux, rx, lsSingle, fcNeeds)
		c.vline(ux, yb.y+yb.h, busY, lsSingle, fcNeeds)
		c.put(yb.y+yb.h, ux, "▲", fcNeeds)
		L.wires.add(a.ID, askWire, spot{ry, b.x - 1}, spot{ry, rx}, spot{busY, rx}, spot{busY, ux}, spot{yb.y + yb.h, ux})
		e, _ := edgeBetween(t, a.ID, pipeline.YouID, pipeline.EdgeAsk)
		label := " asks"
		if ag := shortAge(v.Now, e.At); ag != "" {
			label += " · " + ag
		}
		label += ": " + OneLine(e.Label) + " "
		c.put(busY, ux+3, fitText(label, max(0, rx-ux-5)), fcNeeds)
	}

	for _, n := range t.Nodes {
		if b, ok := L.boxes[n.ID]; ok {
			L.drawNode(n, b)
		}
	}
	L.light(t)
	return c, true
}

func chipText(ch pipeline.TeamChip, short bool) string {
	text := ch.Text
	if short {
		switch {
		case ch.Item.PR != nil:
			text = "#" + strconv.Itoa(ch.Item.PR.Number)
		case ch.Pending:
			text = "no PR"
		}
	}
	if ch.Guess {
		text += " ≈"
	}
	return " " + text + " "
}

func drawChips(c *flowCanvas, y, x0, room int, chips []pipeline.TeamChip) {
	fits := func(short bool) bool {
		w := x0
		for _, ch := range chips {
			w += ansi.StringWidth(chipText(ch, short)) + 1
		}
		return w-1 <= room
	}
	short := !fits(false)
	if !short || fits(true) {
		cx := x0
		for _, ch := range chips {
			cx = c.put(y, cx, chipText(ch, short), chipCls(ch)) + 1
		}
		return
	}
	cx := x0
	for i, ch := range chips {
		text := chipText(ch, true)
		left := len(chips) - i - 1
		more := " +" + strconv.Itoa(left) + " "
		need := ansi.StringWidth(text)
		if left > 0 {
			need += 1 + ansi.StringWidth(more)
		}
		if cx+need-1 > room && i > 0 {
			c.put(y, cx, " +"+strconv.Itoa(left+1)+" ", fcDim)
			return
		}
		if cx+ansi.StringWidth(text)-1 > room {
			text = strings.TrimSpace(text)
		}
		cx = c.put(y, cx, fitText(text, max(1, room-cx+1)), chipCls(ch)) + 1
	}
}

func stepItemMark(it pipeline.Item) (string, fcls) {
	switch it.Block {
	case pipeline.InFix:
		return "✗ ", fcFind
	case pipeline.Working, pipeline.Draft:
		return "┄ ", fcDim
	case pipeline.NeedsYou:
		return "◆ ", fcNeeds
	case pipeline.InReview, pipeline.InTest, pipeline.InCheck, pipeline.YourWord, pipeline.MergedToday, pipeline.Ready:
	}
	return "", fcText
}

func chipCls(ch pipeline.TeamChip) fcls {
	switch ch.Tone {
	case pipeline.ToneIdle:
		return fcText
	case pipeline.ToneOff:
		return fcDim
	case pipeline.ToneWorking, pipeline.ToneNeeds, pipeline.ToneDone, pipeline.ToneFindings:
	}
	return toneCls(ch.Tone)
}

func teamHeadSegs(v TeamView, width int) segs {
	t := v.Team
	s := v.Status
	var g segs
	g.add(OneLine(t.Project.Name), fcHead)
	if lead, ok := t.Lead(); ok && width >= 120 {
		g.add("  lead "+OneLine(lead.Name), fcDim)
	}
	g.add("   ", fcText)
	if t.Needs > 0 {
		g.add("◆ "+strconv.Itoa(t.Needs)+" needs you", fcNeeds)
	} else {
		g.add("◇ nothing waits on you", fcDim)
	}
	g.add("   ", fcText).add("● "+strconv.Itoa(t.Working)+" working", fcWorking)
	if t.Live > 0 {
		g.add("   ", fcText).add("○ "+strconv.Itoa(t.Live)+" live", fcDim)
	}
	g.add("   ", fcText).add("○ "+strconv.Itoa(t.Idle)+" idle", fcDim)
	since := "today"
	if !s.Since.IsZero() {
		since = "since you looked " + TeamWhen(s.Now, s.Since)
	}
	g.add("   ", fcText)
	if len(s.Done) > 0 {
		g.add("✓ "+strconv.Itoa(len(s.Done))+" done "+since, fcDone)
	} else {
		g.add("✓ nothing done "+since, fcDim)
	}
	return g
}

func (L *teamLayout) summary(width int) {
	t := L.v.Team
	c := L.c
	x := 1
	for _, p := range teamHeadSegs(L.v, width) {
		x = c.put(0, x, p.s, p.cls)
	}
	if h := OneLine(t.Header); h != "" {
		hw := ansi.StringWidth(h)
		if hx := width - 2 - hw; hx > 0 && c.free(0, hx-1) && c.free(0, hx) {
			c.put(0, hx, h, fcDim)
		}
	}
}

func (L *teamLayout) drawYouAndLead(top pipeline.TeamNode, w widths) {
	if top.Kind != pipeline.NodeLead {
		return
	}
	c := L.c
	yb, lb := L.boxes[pipeline.YouID], L.boxes[top.ID]
	ra, rb := yb.y+2, yb.y+3
	if yb.h < 5 {
		ra, rb = yb.y+1, yb.y+2
	}
	c.hline(ra, yb.right()+1, lb.x-1, lsSingle, fcBorder)
	c.put(ra, lb.x-1, "▶", fcText)
	L.wires.add(pipeline.YouID, top.ID, spot{ra, yb.right() + 1}, spot{ra, lb.x - 1})
	c.put(ra-1, yb.right()+2, fitText("work", w.g0-2), fcDim)
	if e, ok := edgeBetween(L.v.Team, top.ID, pipeline.YouID, pipeline.EdgeAsk); ok {
		c.hline(rb, yb.right()+1, lb.x-1, lsSingle, fcNeeds)
		c.put(rb, yb.right()+1, "◀", fcNeeds)
		L.wires.add(top.ID, askWire, spot{rb, lb.x - 1}, spot{rb, yb.right() + 1})
		c.put(rb+1, yb.right()+2, fitText("asks", w.g0-2), fcNeeds)
		_ = e
	}
}

func (L *teamLayout) drawNode(n pipeline.TeamNode, b nodeBox) {
	c := L.c
	sel := n.ID == L.v.Selected
	cls := toneCls(n.Tone)
	if n.Tone == pipeline.ToneIdle {
		cls = fcBorder
	}
	titleCls := fcHead
	if sel {
		cls, titleCls = fcSel, fcSel
	}
	dashed := n.Kind == pipeline.NodeStep || n.Tone == pipeline.ToneOff
	room := b.w - 5
	if n.ID == L.v.Picked || sel && L.v.Picked != "" {
		room -= 2
	}
	title := nodeTitleFit(n, room)
	if n.ID == L.v.Picked {
		title, cls, titleCls = TeamPickedMark+title, fcSel, fcSel
	} else if sel && L.v.Picked != "" {
		title = TeamTargetMark + title
	}
	c.box(b.y, b.x, b.w, b.h, title, titleCls, dashed, cls)
	inner := b.w - 4
	rows := b.h - 2
	if rows <= 0 || inner <= 0 {
		return
	}
	var lines []struct {
		s   string
		cls fcls
	}
	add := func(s string, cls fcls) {
		lines = append(lines, struct {
			s   string
			cls fcls
		}{s, cls})
	}
	switch n.Kind {
	case pipeline.NodeYou:
		if len(n.Needs) == 0 {
			for _, l := range wrapTo("nothing waits on you", inner, max(1, rows)) {
				add(l, fcDim)
			}
			break
		}
		add(plural(len(n.Needs), "question")+" for you", fcNeeds)
		for _, nd := range n.Needs {
			add("◆ "+OneLine(nd.Name), fcText)
		}
	case pipeline.NodeStep:
		var items []pipeline.Item
		for _, it := range n.Items {
			if !L.v.Team.Riding(it.ID) {
				items = append(items, it)
			}
		}
		if len(items) == 0 {
			switch riding := len(n.Items); {
			case riding == 1:
				add("1 on its arrow", fcDim)
			case riding > 1:
				add(strconv.Itoa(riding)+" on their arrows", fcDim)
			default:
				add("none", fcDim)
			}
			break
		}
		for _, it := range items {
			mark, cl := stepItemMark(it)
			if n.Step == pipeline.MergedToday {
				mark, cl = "✓ ", fcDim
				if n.Tone == pipeline.ToneDone {
					cl = fcDone
				}
			}
			add(mark+it.Name(), cl)
		}
	default:
		age := shortAge(L.now, n.Since)
		if n.SaysHowLong() {
			age = ""
		}
		words := n.Words
		pad := inner - ansi.StringWidth(words) - ansi.StringWidth(age)
		if pad < 1 {
			add(words, toneCls(n.Tone))
		} else {
			add(words+strings.Repeat(" ", pad)+age, toneCls(n.Tone))
		}
		left := rows - 1
		if n.Kind == pipeline.NodeLead && left >= 2 {
			left--
		}
		for _, l := range wrapTo(n.Line, inner, left) {
			add(l, fcText)
		}
		if n.Kind == pipeline.NodeLead && rows >= 3 {
			for len(lines) < rows-1 {
				add("", fcText)
			}
			add(L.inFlight(), fcDim)
		}
	}
	for i := 0; i < rows && i < len(lines); i++ {
		s := lines[i].s
		if i == rows-1 && i < len(lines)-1 {
			s = ansi.Truncate(s, max(0, inner-3), "") + " +" + strconv.Itoa(len(lines)-i)
		}
		c.put(b.y+1+i, b.x+2, fitText(s, inner), lines[i].cls)
	}
}

func (L *teamLayout) inFlight() string {
	var names []string
	seen := map[string]bool{}
	for _, ch := range L.v.Team.Chips {
		name := ch.Text
		if ch.Item.PR != nil {
			name = "#" + strconv.Itoa(ch.Item.PR.Number)
		} else {
			name = ch.Item.Label()
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "nothing in flight"
	}
	return "in flight: " + strings.Join(names, ", ")
}

func teamLegend() string {
	parts := []struct {
		s   string
		cls fcls
	}{{"◆ needs you", fcNeeds}, {"● working", fcWorking}, {"○ idle or live", fcDim}, {"✓ done since you looked", fcDone}, {"✗ findings", fcFind},
		{"═══ work path, chips are pieces of work", fcText}, {"┄┄ older or not yet", fcDim}, {"≈ guess", fcDim}}
	var b strings.Builder
	b.WriteString(fcStyle(fcText).Render(" "))
	for i, p := range parts {
		if i > 0 {
			b.WriteString(fcStyle(fcText).Render("   "))
		}
		b.WriteString(fcStyle(p.cls).Render(p.s))
	}
	return b.String()
}

func teamBottomLines(v TeamView, width, n int, roomy bool) []string {
	var out []string
	done := teamDonePanel(v, width, roomy)
	detail := teamDetail(v, width, roomy)
	if roomy {
		out = append(out, done...)
		out = append(out, detail...)
		out = append(out, teamLegend())
	} else {
		out = append(out, done...)
		out = append(out, detail...)
	}
	for len(out) < n {
		out = append(out, "")
	}
	return out[:n]
}

func teamDonePanel(v TeamView, width int, roomy bool) []string {
	s := v.Status
	done := s.Done
	since := TeamDoneTitle(s)
	if s.Capped {
		since += " · " + TeamCappedWords
	}
	if c := doneCounts(s); c != "" {
		since += " · " + c
	}
	var items []string
	for _, d := range done {
		text := "✓ " + OneLine(d.Text)
		if d.ProjectID != v.Team.Project.ID && d.Project != "" {
			text += " (" + OneLine(d.Project) + ")"
		}
		items = append(items, text+"  "+TeamWhen(s.Now, d.At))
	}
	if !roomy {
		text := " ✓ " + since + ": "
		if len(items) == 0 {
			text += "nothing yet"
		} else {
			var names []string
			for _, d := range done {
				names = append(names, OneLine(d.Text))
			}
			text += strings.Join(names, " · ")
		}
		tail := "  d"
		return []string{fcStyle(fcDone).Render(ansi.Truncate(text, max(1, width-3), "…")) + fcStyle(fcDim).Render(tail)}
	}
	inner := max(4, width-4)
	head := "╭─ " + since + " "
	right := " " + TeamDoneAllWords + " ─╮"
	fill := max(0, width-1-ansi.StringWidth(head)-ansi.StringWidth(right))
	top := fcStyle(fcBorder).Render(" "+ansi.Truncate(head, width-2, "…")) + fcStyle(fcBorder).Render(strings.Repeat("─", fill)) + fcStyle(fcDim).Render(right)
	if fill == 0 {
		top = fcStyle(fcBorder).Render(" " + ansi.Truncate(head+strings.Repeat("─", width), width-2, "╮"))
	}
	body := ""
	if len(items) == 0 {
		body = fcStyle(fcDim).Render("nothing yet")
	} else {
		col := max(20, inner/3)
		var parts []string
		used := 0
		for i, it := range items {
			cell := ansi.Truncate(it, col-2, "…")
			cell += strings.Repeat(" ", max(0, col-ansi.StringWidth(cell)))
			if used+col > inner {
				if left := len(items) - i; left > 0 && len(parts) > 0 {
					parts[len(parts)-1] = ansi.Truncate(parts[len(parts)-1], max(0, col-8), "") + fcStyle(fcDim).Render(" +"+strconv.Itoa(left)+" more")
				}
				break
			}
			parts = append(parts, fcStyle(fcDone).Render(cell))
			used += col
		}
		body = strings.Join(parts, "")
	}
	mid := fcStyle(fcBorder).Render(" │ ") + body
	if pad := width - 1 - ansi.StringWidth(mid); pad >= 0 {
		mid += strings.Repeat(" ", pad) + fcStyle(fcBorder).Render("│")
	}
	bot := fcStyle(fcBorder).Render(" ╰" + strings.Repeat("─", max(0, width-3)) + "╯")
	return []string{top, mid, bot}
}

func teamOther(t pipeline.Team, h pipeline.TeamHandoff) string {
	if h.OtherKey != "" {
		if n, ok := t.Node(h.OtherKey); ok {
			return n.Name
		}
	}
	return OneLine(h.Other)
}

func newestHandoff(hs []pipeline.TeamHandoff, out bool) (pipeline.TeamHandoff, bool) {
	var best pipeline.TeamHandoff
	found := false
	for _, h := range hs {
		if h.Out == out && (!found || h.At.After(best.At)) {
			best, found = h, true
		}
	}
	return best, found
}

func TeamDetail(v TeamView, width int) []string { return stripAll(teamDetail(v, width, true)) }

func teamDetail(v TeamView, width int, roomy bool) []string {
	t := v.Team
	n, ok := t.Node(v.Selected)
	if !ok {
		return []string{fcStyle(fcDim).Render(" nothing selected")}
	}
	rule := fcStyle(fcBorder).Render(" " + strings.Repeat("─", max(0, width-2)))
	var out []string
	line := func(s string, cls fcls) {
		out = append(out, fcStyle(cls).Render(ansi.Truncate(s, max(1, width-1), "…")))
	}
	role := ""
	switch n.Kind {
	case pipeline.NodeLead:
		role = "lead"
	case pipeline.NodeSpecialist:
		role = "specialist"
	case pipeline.NodeWorker:
		role = "worker"
	case pipeline.NodeAgent:
		role = "agent"
	case pipeline.NodeStep:
		role = "step"
	case pipeline.NodeYou:
	}
	head := " ▸ " + n.Name
	switch n.Kind {
	case pipeline.NodeYou:
		if len(n.Needs) == 0 {
			head += "  nothing waits on you"
		} else {
			head += "  " + plural(len(n.Needs), "question") + " waiting"
		}
	case pipeline.NodeStep:
		head += "  step · " + plural(len(n.Items), "piece") + " of work"
	default:
		head += "  " + role + " · " + n.Words
		if n.Linked > 0 {
			head += " · #" + strconv.Itoa(n.Linked) + " ≈"
		}
		if n.Line != "" {
			head += " · " + OneLine(n.Line)
		}
		if a := shortAge(v.Now, n.Since); a != "" {
			head += " · " + a + " since its last move"
		}
	}
	if roomy {
		out = append(out, rule)
	}
	line(head, fcHead)
	switch n.Kind {
	case pipeline.NodeYou:
		for i, nd := range n.Needs {
			if i == 2 {
				break
			}
			what := "   ◆ " + OneLine(nd.Name)
			if nd.RequestID != "" {
				what += " · a lead's request"
			}
			line(what+": "+labelAge(nd.Line, v.Now, nd.When), fcNeeds)
		}
	case pipeline.NodeStep:
		for i, it := range n.Items {
			if i == 2 {
				break
			}
			line("   "+it.Name(), fcText)
		}
	default:
		if h, ok := newestHandoff(n.Handoffs, false); ok {
			line("   in   "+teamOther(t, h)+" ──▶ "+n.Name+"   "+labelAge(h.Text, v.Now, h.At), fcText)
		} else if e, ok := talkBetween(t, n.Owner, n.ID); ok && e.Talked() && e.To == n.ID {
			line("   in   "+t.Name(n.Owner)+" ──▶ "+n.Name+"   "+labelAge(e.Label, v.Now, e.At), fcText)
		} else if h, ok := newestHandoff(n.Passes, false); ok {
			line("   in   "+teamOther(t, h)+" ──▶ "+n.Name+"   "+labelAge("", v.Now, h.At), fcText)
		} else if roomy {
			line("   in   nothing seen", fcDim)
		}
		if h, ok := newestHandoff(n.Handoffs, true); ok {
			line("   out  "+n.Name+" ──▶ "+teamOther(t, h)+"   "+labelAge(h.Text, v.Now, h.At), fcText)
		} else if h, ok := newestHandoff(n.Passes, true); ok {
			line("   out  "+n.Name+" ──▶ "+teamOther(t, h)+"   "+labelAge("", v.Now, h.At), fcText)
		} else if roomy {
			line("   out  nothing seen", fcDim)
		}
	}
	if v.Keys != "" {
		line("   "+v.Keys, fcDim)
	}
	return out
}

type segs []struct {
	s   string
	cls fcls
}

func (g *segs) add(s string, cls fcls) *segs {
	*g = append(*g, struct {
		s   string
		cls fcls
	}{s, cls})
	return g
}

func (g segs) width() int {
	n := 0
	for _, p := range g {
		n += ansi.StringWidth(p.s)
	}
	return n
}

func (g segs) dropFirst() segs {
	out := append(segs(nil), g...)
	for i := range out {
		if out[i].s == "" {
			continue
		}
		_, size := utf8.DecodeRuneInString(out[i].s)
		out[i].s = out[i].s[size:]
		break
	}
	return out
}

func (g segs) render(width int) string {
	var b strings.Builder
	used := 0
	for _, p := range g {
		if used >= width {
			break
		}
		s := p.s
		if used+ansi.StringWidth(s) > width {
			s = ansi.Truncate(s, width-used, "…")
		}
		used += ansi.StringWidth(s)
		b.WriteString(fcStyle(p.cls).Render(s))
	}
	return b.String()
}

type outLine struct {
	g     segs
	id    string
	marks []mark
}

func outChips(t pipeline.Team, id string) segs {
	var g segs
	for _, ch := range t.Chips {
		switch {
		case ch.From == id:
			text := ch.Text
			if ch.Guess {
				text += " ≈"
			}
			bar := "══"
			if ch.Pending {
				bar = "┄┄"
			}
			g.add(" "+bar+" ", fcDim).add(text, chipCls(ch))
			if !ch.Pending {
				g.add(" ══▶", fcDim)
			}
		case ch.To == id:
			text := ch.Text
			if ch.Guess {
				text += " ≈"
			}
			g.add("  ◀══ ", fcDim).add(text, chipCls(ch)).add(" ══", fcDim)
		}
	}
	return g
}

const (
	TeamPickedMark = "⇄ "
	TeamTargetMark = "» "
)

func outPickedName(v TeamView, n pipeline.TeamNode) segs {
	mark := ""
	switch {
	case v.Picked == "":
	case n.ID == v.Picked:
		mark = TeamPickedMark
	case n.ID == v.Selected:
		mark = TeamTargetMark
	}
	if mark == "" {
		return outNodeName(n)
	}
	g := segs{{mark, fcSel}}
	return append(g, outNodeName(n)...)
}

func outNodeName(n pipeline.TeamNode) segs {
	var g segs
	name := n.Name
	if n.Running {
		name = pipeAgentName(pipeline.Agent{Name: n.Name, Program: n.Program, Model: n.Model})
	}
	g.add(toneMark(n.Tone)+" ", toneCls(n.Tone)).add(name, fcHead)
	return g
}

func renderTeamOutline(v TeamView, width, height int) []string {
	t := v.Team
	top, lanes, steps := teamParts(t)
	now := v.Now
	var head []outLine
	{
		g := segs{{" ", fcText}}
		g = append(g, teamHeadSegs(v, width)...)
		if h := OneLine(t.Header); h != "" {
			if pad := width - 2 - ansi.StringWidth(h) - g.width(); pad >= 2 {
				g.add(strings.Repeat(" ", pad), fcText).add(h, fcDim)
			}
		}
		head = append(head, outLine{g: g}, outLine{})
	}
	var asks []outLine
	for _, e := range t.Edges {
		if e.Kind != pipeline.EdgeAsk {
			continue
		}
		n, _ := t.Node(e.From)
		var g segs
		g.add(" ◆ you ", fcNeeds)
		you := g.width()
		g.add("◀── asks", fcNeeds)
		if a := shortAge(now, e.At); a != "" {
			g.add(" · "+a, fcNeeds)
		}
		g.add(" ── ", fcNeeds)
		marks := []mark{{a: pipeline.YouID, from: 1, to: you - 1}, {a: n.ID, b: askWire, from: g.width() - 1, to: you}}
		g = append(g, outNodeName(n)...)
		g.add("  "+OneLine(e.Label), fcText)
		id := ""
		if len(asks) == 0 {
			id = pipeline.YouID
		}
		asks = append(asks, outLine{g: g, id: id, marks: marks})
	}
	if len(asks) == 0 {
		var g segs
		g.add(" ◇ you  ", fcDim).add("nothing waits on you", fcDim)
		asks = append(asks, outLine{g: g, id: pipeline.YouID})
	}
	asks = append(asks, outLine{})
	var team []outLine
	lw := min(16, max(8, width/6))
	label := func(e pipeline.TeamEdge, child string) segs {
		var g segs
		if !e.Talked() {
			if e.From == child {
				g.add("◀"+strings.Repeat("─", lw+4)+" ", fcBorder)
				return g
			}
			g.add(strings.Repeat("─", lw+5)+"▶ ", fcBorder)
			return g
		}
		text := fitText(labelAge(e.Label, now, e.At), lw)
		text += strings.Repeat(" ", max(0, lw-ansi.StringWidth(text)))
		cls := fcDim
		if e.From == child {
			g.add("◀ ", fcText).add(text, cls).add(" ── ", fcBorder)
		} else {
			g.add("─ ", fcBorder).add(text, cls).add(" ──▶ ", fcBorder)
		}
		return g
	}
	if top.Kind == pipeline.NodeLead {
		g := segs{{" ", fcText}}
		g = append(g, outNodeName(top)...)
		if top.Live() {
			g.add("  live", fcDim)
		}
		lead := "  lead"
		if line := OneLine(top.Line); line != "" {
			lead += " · " + line
		}
		g.add(lead, fcDim)
		if a := shortAge(now, top.Since); a != "" {
			g.add("  "+a, fcDim)
		}
		team = append(team, outLine{g: g, id: top.ID})
	}
	for i, l := range lanes {
		last := i == len(lanes)-1
		branch, cont := "  ├", "  │ "
		if last {
			branch, cont = "  └", "    "
		}
		e, _ := talkBetween(t, top.ID, l.head.ID)
		g := segs{{branch, fcBorder}}
		g = append(g, label(e, l.head.ID)...)
		marks := []mark{{a: top.ID, b: l.head.ID, from: 0, to: g.width() - 1}}
		g = append(g, outPickedName(v, l.head)...)
		if l.head.Tone == pipeline.ToneNeeds {
			g.add("  asks you", fcNeeds)
		} else if l.head.Tone == pipeline.ToneOff {
			g.add("  not running", fcDim)
		} else if l.head.Live() {
			g.add("  live", fcDim)
		}
		from := g.width()
		g = append(g, outChips(t, l.head.ID)...)
		team = append(team, outLine{g: g, id: l.head.ID, marks: append(marks, chipMarks(steps, l.head.ID, from, g.width()-1)...)})
		for j, k := range l.kids {
			kb := "    └"
			if j < len(l.kids)-1 {
				kb = "    ├"
			}
			ke, _ := talkBetween(t, l.head.ID, k.ID)
			kg := segs{{cont, fcBorder}, {kb, fcBorder}}
			kg = append(kg, label(ke, k.ID)...)
			marks := []mark{{a: l.head.ID, b: k.ID, from: 4, to: kg.width() - 1}}
			kg = append(kg, outPickedName(v, k)...)
			if k.Live() {
				kg.add("  live", fcDim)
			}
			from := kg.width()
			kg = append(kg, outChips(t, k.ID)...)
			team = append(team, outLine{g: kg, id: k.ID, marks: append(marks, chipMarks(steps, k.ID, from, kg.width()-1)...)})
		}
	}
	var tail []outLine
	{
		tail = append(tail, outLine{g: segs{{" " + strings.Repeat("─", max(0, width-2)), fcBorder}}})
		var g segs
		g.add(" ", fcText)
		var marks []mark
		for i, s := range steps {
			if i > 0 {
				arrow := " ══ "
				if i == len(steps)-1 {
					arrow = " ══▶ "
				}
				from := g.width()
				g.add(arrow, fcDim)
				marks = append(marks, mark{a: steps[i-1].ID, b: s.ID, from: from, to: g.width() - 1})
			}
			cls := toneCls(s.Tone)
			if s.Tone == pipeline.ToneIdle {
				cls = fcText
			}
			if s.ID == v.Selected {
				cls = fcSel
			}
			g.add(s.Name, cls)
			var nums []string
			for _, it := range s.Items {
				if it.PR != nil && !t.Riding(it.ID) {
					mark, _ := stepItemMark(it)
					nums = append(nums, mark+"#"+strconv.Itoa(it.PR.Number))
				}
			}
			if len(nums) > 0 {
				g.add(" "+strings.Join(nums, " "), fcDim)
			}
		}
		stepID := ""
		for _, s := range steps {
			if s.ID == v.Selected {
				stepID = s.ID
			}
		}
		tail = append(tail, outLine{g: g, id: stepID, marks: marks})
	}
	var bottom []string
	bottom = append(bottom, teamDonePanel(v, width, false)...)
	bottom = append(bottom, teamDetail(v, width, false)...)
	fixed := len(head) + len(asks) + len(tail) + 1 + len(bottom)
	room := height - fixed
	if room < len(team) {
		if len(head) > 1 {
			head = head[:1]
			room++
		}
		if len(asks) > 1 && asks[len(asks)-1].id == "" && asks[len(asks)-1].g == nil {
			asks = asks[:len(asks)-1]
			room++
		}
	}
	for room < len(team) && len(asks) > 1 {
		asks = asks[:len(asks)-1]
		room++
	}
	if room < 1 {
		room = 1
	}
	start := 0
	if len(team) > room {
		sel := 0
		for i, l := range team {
			if l.id == v.Selected {
				sel = i
			}
		}
		if room > 1 {
			room--
		}
		start = min(max(0, sel-room/2), len(team)-room)
		more := len(team) - room
		team = append(append([]outLine(nil), team[start:start+room]...), outLine{g: segs{{"  +" + strconv.Itoa(more) + " more agents, j k scroll through them", fcDim}}})
	}
	var all []outLine
	all = append(all, head...)
	all = append(all, asks...)
	all = append(all, team...)
	all = append(all, tail...)
	all = append(all, outLine{})
	var out []string
	dabs := outlinePaint(v, all, width)
	for i, l := range all {
		var on map[int]dab
		if dabs != nil {
			on = dabs[i]
		}
		s := l.g.renderLit(width, on)
		if l.id != "" && l.id == v.Selected {
			s = fcStyle(fcSel).Render("▎") + l.g.dropFirst().renderLit(width-1, shiftDabs(on))
		}
		out = append(out, s)
	}
	out = append(out, bottom...)
	if len(out) > height {
		out = out[:height]
	}
	return out
}
