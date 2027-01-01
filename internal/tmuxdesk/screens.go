package tmuxdesk

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	defaultScreenTime = 2 * time.Second
	firstScreenTimes  = 4
	restingShare      = 4
)

type ScreenNote struct {
	State      string
	Model      string
	Level      string
	Asks       string
	Question   Question
	NotIdle    string
	Failed     bool
	Asked      bool
	Said       string
	Context    string
	Rests      bool
	Unread     bool
	Unsettled  bool
	Unreported bool
}

func (n ScreenNote) apart() ScreenNote {
	for _, s := range []*string{&n.State, &n.Model, &n.Level, &n.Asks, &n.NotIdle, &n.Said, &n.Context} {
		*s = strings.Clone(*s)
	}
	return n
}

type screenKey struct {
	pane, program string
	created       int64
}

type screenTurn struct {
	note  ScreenNote
	known bool
	again bool
	tried uint64
	seen  int64
	moved bool
	stir  bool
}

type screenMemory struct {
	mu    sync.Mutex
	turn  uint64
	reads uint64
	panes map[screenKey]screenTurn
}

func (d *Desk) ReadScreens(ctx context.Context, panes []CodexPane, lines int, look func(program string) func(text string) ScreenNote) []ScreenNote {
	m := &d.screens
	m.mu.Lock()
	defer m.mu.Unlock()
	limit := d.ScreenTime
	if limit <= 0 {
		limit = defaultScreenTime
	}
	if len(m.panes) == 0 {
		limit *= firstScreenTimes
	}
	keys := make([]screenKey, len(panes))
	turns := map[screenKey]screenTurn{}
	readers := make([]func(string) ScreenNote, len(panes))
	var order []int
	for i, p := range panes {
		keys[i] = screenKey{pane: p.PaneID, program: p.Program, created: p.Created.Unix()}
		if readers[i] = look(p.Program); readers[i] != nil {
			t := m.panes[keys[i]]
			t.moved = t.known && t.note.Rests && p.Active > 0 && p.Active >= t.seen
			turns[keys[i]] = t
			order = append(order, i)
		}
	}
	order = m.inTurn(order, func(i int) screenTurn { return turns[keys[i]] })
	m.turn++
	out := make([]ScreenNote, len(panes))
	began, late := time.Now(), false
	for n, i := range order {
		t := turns[keys[i]]
		if late = late || ctx.Err() != nil || n > 0 && time.Since(began) >= limit; !late {
			t.tried = m.turn
			at := time.Now().Unix()
			if !t.again && (!t.moved || t.stir) {
				m.reads++
			}
			if text, err := d.CapturePaneByID(ctx, panes[i].PaneID, lines); err == nil {
				note := readers[i](text)
				if above := min(panes[i].History, lines); above > 0 {
					note.Context = readers[i](belowLines(text, above)).Context
				}
				note = note.apart()
				note.Unread, note.Unsettled = false, t.known && note.State != t.note.State
				t.note, t.known, t.again = note, true, note.Unsettled && !t.again
				t.seen, t.stir = at, t.moved && note.Rests
				turns[keys[i]], out[i] = t, note
				continue
			}
			t.stir = t.moved
			turns[keys[i]] = t
		}
		out[i] = t.note
		out[i].Unread = true
	}
	if !late {
		m.reads = 1
	}
	m.panes = turns
	return out
}

func belowLines(text string, n int) string {
	for ; n > 0; n-- {
		_, text, _ = strings.Cut(text, "\n")
	}
	return text
}

func (m *screenMemory) inTurn(order []int, turn func(i int) screenTurn) []int {
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(turn(a).tried, turn(b).tried) })
	var out, moved, active, resting []int
	for _, i := range order {
		switch t := turn(i); {
		case t.again:
			out = append(out, i)
		case t.moved && !t.stir:
			moved = append(moved, i)
		case t.known && t.note.Rests && t.moved:
			active = append(active, i)
		case t.known && t.note.Rests:
			resting = append(resting, i)
		default:
			active = append(active, i)
		}
	}
	out = append(out, moved...)
	for at := m.reads; len(active)+len(resting) > 0; at++ {
		from := &active
		if len(active) == 0 || len(resting) > 0 && at%restingShare == 0 {
			from = &resting
		}
		out, *from = append(out, (*from)[0]), (*from)[1:]
	}
	return out
}
