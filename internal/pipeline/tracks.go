package pipeline

import (
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	TrackNameCells    = 40
	TrackMaxProjects  = 40
	TrackMaxRows      = 200
	trackProjectCells = 60
	trackNoteCells    = 80
	trackIndent       = 2
	trackGap          = 2
)

var TrackSteps = []BlockID{Working, InReview, InFix, InTest, InCheck, YourWord, MergedToday}

var TrackLegend = []string{
	"◉ the step it is in  ◦ a step it is not in   ● an agent works  ○ idle  ◆ asks you  · nobody on it",
	"R5 T4 = 5 commits reviewed, 4 tested   † reported, not seen   ≈ a guess   age: since the last commit or GitHub update",
}

const TrackFooter = "made with Arbor"

type TrackRow struct {
	ID     string
	Who    string
	Name   string
	At     []bool
	Mark   string
	Counts string
	Age    string
}

func (r TrackRow) Tail() string {
	var parts []string
	for _, p := range []string{r.Counts, r.Age} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return r.Mark + strings.Join(parts, " ")
}

type TrackProject struct {
	ID   string
	Name string
	Note string
	Rows []TrackRow
	More int
}

type Tracks struct {
	Title    string
	Projects []TrackProject
	Hidden   int
	Titles   bool
}

type TrackCol struct {
	Heading           string
	Start, Width, Mid int
}

type TrackLayout struct {
	Who, Name, NameCells, Track, Tail int
	Cols                              []TrackCol
}

var trackShort = map[BlockID]string{Working: "work", InReview: "rev", InFix: "fix", InTest: "test", InCheck: "check", YourWord: "word", MergedToday: "merge"}

const (
	trackTailCells = 14
	trackMinName   = 8
)

func TrackLayoutFor(width int) TrackLayout {
	full := trackLayout(TrackNameCells, false)
	if width <= 0 {
		return full
	}
	room := func(l TrackLayout) int { return width - (l.Tail + trackTailCells - l.NameCells) }
	if n := room(full); n >= 20 {
		return trackLayout(min(n, TrackNameCells), false)
	}
	compact := trackLayout(TrackNameCells, true)
	return trackLayout(max(trackMinName, min(room(compact), TrackNameCells)), true)
}

func TrackLayoutWith(nameCells int, short bool) TrackLayout {
	return trackLayout(max(0, nameCells), short)
}

func trackLayout(nameCells int, short bool) TrackLayout {
	l := TrackLayout{Who: trackIndent, Name: trackIndent + 2, NameCells: nameCells}
	l.Track = l.Name + nameCells + trackGap
	x := l.Track
	for _, s := range TrackSteps {
		h := string(s)
		if short {
			h = trackShort[s]
		}
		w := Cells(h) + 2
		if short {
			w = 6
		}
		l.Cols = append(l.Cols, TrackCol{Heading: h, Start: x, Width: w, Mid: x + w/2})
		x += w
	}
	l.Tail = l.Cols[len(l.Cols)-1].Mid + 1 + trackGap
	return l
}

func (l TrackLayout) Header() string {
	end := l.Cols[len(l.Cols)-1]
	line := []rune(strings.Repeat(" ", end.Start+end.Width))
	for _, c := range l.Cols {
		at := c.Mid - Cells(c.Heading)/2
		copy(line[at:], []rune(c.Heading))
	}
	return strings.TrimRight(string(line), " ")
}

func (l TrackLayout) Row(r TrackRow) string {
	name := clipCells(r.Name, l.NameCells)
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", l.Who))
	b.WriteString(r.Who)
	b.WriteString(strings.Repeat(" ", max(1, l.Name-l.Who-Cells(r.Who))))
	b.WriteString(name)
	b.WriteString(strings.Repeat(" ", max(1, l.Track-l.Name-Cells(name))))
	first, last := l.Cols[0].Mid, l.Cols[len(l.Cols)-1].Mid
	for x := l.Track; x < l.Tail; x++ {
		ch := " "
		if x >= first && x <= last {
			ch = "─"
		}
		for i, c := range l.Cols {
			if x == c.Mid {
				ch = "◦"
				if i < len(r.At) && r.At[i] {
					ch = "◉"
				}
			}
		}
		b.WriteString(ch)
	}
	b.WriteString(r.Tail())
	return strings.TrimRight(b.String(), " ")
}

func BuildTracks(boards []Board, now time.Time, mask func(string) string) Tracks {
	if mask == nil {
		mask = func(s string) string { return s }
	}
	text := func(s string, cells int) string { return TrackText(mask(TrackText(s, 1<<20)), cells) }
	t := Tracks{Title: "Arbor · pipeline · " + now.Format("2 Jan 2006 15:04")}
	rows := 0
	for i, b := range boards {
		if i >= TrackMaxProjects {
			t.Hidden = len(boards) - i
			break
		}
		tp := TrackProject{ID: b.Project.ID, Name: text(b.Project.Name, trackProjectCells)}
		seen := map[string]bool{}
		for _, it := range trackItems(b) {
			if seen[it.ID] {
				continue
			}
			seen[it.ID] = true
			if rows >= TrackMaxRows {
				tp.More++
				continue
			}
			rows++
			t.Titles = t.Titles || it.PR != nil
			tp.Rows = append(tp.Rows, trackRow(it, now, text, trackUnread(b)))
		}
		tp.Note = text(trackNote(b, len(seen), now), trackNoteCells)
		t.Projects = append(t.Projects, tp)
	}
	return t
}

func trackItems(b Board) []Item {
	var out []Item
	for _, place := range []Place{Main, Side} {
		for _, bl := range b.Blocks {
			if bl.Block.Place == place {
				out = append(out, bl.Items...)
			}
		}
	}
	return out
}

const TrackNotRead = "steps not read yet: pull requests drawn without one"

func trackUnread(b Board) bool { return b.Flow != nil && !b.Flow.Read }

func trackNote(b Board, n int, now time.Time) string {
	switch {
	case b.NoGit:
		return NoteNotGit
	case b.Flow != nil && b.Flow.Fold != "":
		return b.Flow.Fold
	}
	var parts []string
	if b.Flow != nil && b.Flow.Unreachable {
		parts = append(parts, "could not reach GitHub")
	}
	switch {
	case trackUnread(b):
		parts = append(parts, TrackNotRead)
	case b.Flow != nil && b.Flow.Header != "":
		parts = append(parts, b.Flow.Header)
	}
	if n == 0 {
		parts = append(parts, "nothing in flight")
	}
	return strings.Join(parts, " · ")
}

func trackRow(it Item, now time.Time, text func(string, int) string, unread bool) TrackRow {
	r := TrackRow{ID: it.ID, Who: it.Mark(), Name: text(trackName(it), TrackNameCells), At: make([]bool, len(TrackSteps)),
		Mark: TrackMark(it), Counts: TrackCounts(it), Age: Age(now, it.LastMove)}
	if it.Block == MergedToday {
		r.Counts, r.Mark = "", ""
		if it.ByRepo || it.Linked {
			r.Mark = "≈"
		}
	}
	if unread && it.PR != nil {
		return r
	}
	for _, blk := range trackBlocks(it) {
		for i, s := range TrackSteps {
			if s == blk {
				r.At[i] = true
			}
		}
	}
	return r
}

func trackBlocks(it Item) []BlockID {
	if it.Flow == nil || len(it.Flow.Blocks) == 0 {
		if it.Block == NeedsYou {
			return []BlockID{it.From}
		}
		return []BlockID{it.Block}
	}
	if it.Flow.Blocks[0] == NeedsYou {
		return it.Flow.From
	}
	return it.Flow.Blocks
}

func trackName(it Item) string {
	if it.PR != nil {
		return it.Name()
	}
	if l := it.Label(); l != it.Branch {
		return l
	}
	b := it.Branch
	if i := strings.LastIndex(b, "/"); i >= 0 {
		b = b[i+1:]
	}
	if b == "" {
		return "no branch"
	}
	return b
}

func TrackMark(it Item) string {
	pl := it.Flow
	if pl == nil {
		return ""
	}
	counts := TrackCounts(it) != ""
	switch {
	case pl.Guessed:
		return "≈"
	case pl.Reported || counts && (pl.RReported || pl.TReported):
		return "†"
	case it.Linked:
		return "≈"
	}
	return ""
}

func TrackCounts(it Item) string {
	pl := it.Flow
	unreviewed := pl != nil && pl.R == 0 && (it.Block == InCheck || it.Block == YourWord)
	if pl == nil || !(pl.R >= 2 || pl.T >= 2 || pl.Untested || unreviewed) {
		return ""
	}
	more := ""
	if pl.Capped {
		more = "+"
	}
	return "R" + strconv.Itoa(pl.R) + more + " T" + strconv.Itoa(pl.T) + more
}

func TrackText(s string, cells int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r), r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			return -1
		case unicode.Is(unicode.Cf, r), unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r), unicode.Is(unicode.Variation_Selector, r):
			return -1
		}
		return r
	}, s)
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) > 1 && (w[0] == '/' || w[0] == '~') || strings.Contains(w, "/Users/") || strings.Contains(w, "/home/") {
			words[i] = "[path]"
		}
	}
	return clipCells(strings.Join(words, " "), cells)
}

func cellWidth(r rune) int {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me):
		return 0
	case unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana), r >= 0x1F000 && r <= 0x1FAFF, r >= 0xFF00 && r <= 0xFF60:
		return 2
	}
	return 1
}

func Cells(s string) int {
	n := 0
	for _, r := range s {
		n += cellWidth(r)
	}
	return n
}

func clipCells(s string, cells int) string {
	if Cells(s) <= cells {
		return s
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		w := cellWidth(r)
		if n+w > cells-1 {
			break
		}
		b.WriteRune(r)
		n += w
	}
	return b.String() + "…"
}

func TracksText(t Tracks) string {
	l := TrackLayoutFor(0)
	var out []string
	out = append(out, t.Title, "")
	for _, p := range t.Projects {
		head := p.Name
		if p.Note != "" {
			head += " · " + p.Note
		}
		out = append(out, head)
		if len(p.Rows) > 0 {
			out = append(out, l.Header())
		}
		for _, r := range p.Rows {
			out = append(out, l.Row(r))
		}
		if p.More > 0 {
			out = append(out, strings.Repeat(" ", l.Name)+"and "+strconv.Itoa(p.More)+" more not drawn")
		}
		out = append(out, "")
	}
	if t.Hidden > 0 {
		out = append(out, "and "+strconv.Itoa(t.Hidden)+" more projects not drawn", "")
	}
	out = append(out, TrackLegend...)
	out = append(out, TrackFooter)
	return strings.Join(out, "\n") + "\n"
}
