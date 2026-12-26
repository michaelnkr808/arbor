package workspace

import (
	"errors"
	"strconv"
	"strings"
)

const turnsShareLeftOut = 1000

var errTimelineLeftOut = errors.New("an entry names left-out paths the timeline does not have")

type sharedTimeline struct {
	Version int          `json:"version"`
	Trees   []sharedTree `json:"trees"`
}

type sharedTree struct {
	Root    string        `json:"root"`
	NextSeq int           `json:"next_seq"`
	LeftOut []TurnLeftOut `json:"left_out,omitempty"`
	Turns   []sharedEntry `json:"turns"`
}

type sharedEntry struct {
	TurnEntry
	LeftOutAt string `json:"left_out_at,omitempty"`
}

func leftOutCount(tl Timeline) int {
	n := 0
	for _, tr := range tl.Trees {
		for _, e := range tr.Turns {
			n += len(e.LeftOut)
		}
	}
	return n
}

func shareLeftOut(tl Timeline) sharedTimeline {
	out := sharedTimeline{Version: timelineShared, Trees: make([]sharedTree, 0, len(tl.Trees))}
	for _, tr := range tl.Trees {
		st := sharedTree{Root: tr.Root, NextSeq: tr.NextSeq, Turns: make([]sharedEntry, 0, len(tr.Turns))}
		at := map[TurnLeftOut]int{}
		for _, e := range tr.Turns {
			var spans strings.Builder
			first, last := -1, -1
			flush := func() {
				if first < 0 {
					return
				}
				if spans.Len() > 0 {
					spans.WriteByte(',')
				}
				spans.WriteString(strconv.Itoa(first))
				if last > first {
					spans.WriteString("-" + strconv.Itoa(last))
				}
			}
			for _, l := range e.LeftOut {
				i, ok := at[l]
				if !ok {
					i = len(st.LeftOut)
					at[l] = i
					st.LeftOut = append(st.LeftOut, l)
				}
				if first >= 0 && i == last+1 {
					last = i
					continue
				}
				flush()
				first, last = i, i
			}
			flush()
			e.LeftOut = nil
			st.Turns = append(st.Turns, sharedEntry{TurnEntry: e, LeftOutAt: spans.String()})
		}
		out.Trees = append(out.Trees, st)
	}
	return out
}

func (s sharedTimeline) expand() (Timeline, error) {
	tl := Timeline{Version: timelineVersion}
	for _, st := range s.Trees {
		tr := TurnTree{Root: st.Root, NextSeq: st.NextSeq}
		if st.Turns != nil {
			tr.Turns = make([]TurnEntry, 0, len(st.Turns))
		}
		same := map[string][]TurnLeftOut{}
		for _, e := range st.Turns {
			if e.LeftOutAt != "" {
				list, ok := same[e.LeftOutAt]
				if !ok {
					var err error
					if list, err = leftOutAt(st.LeftOut, e.LeftOutAt); err != nil {
						return Timeline{}, err
					}
					same[e.LeftOutAt] = list
				}
				e.LeftOut = list
			}
			tr.Turns = append(tr.Turns, e.TurnEntry)
		}
		tl.Trees = append(tl.Trees, tr)
	}
	return tl, nil
}

func leftOutAt(all []TurnLeftOut, spans string) ([]TurnLeftOut, error) {
	var out []TurnLeftOut
	for _, span := range strings.Split(spans, ",") {
		from, to, ranged := strings.Cut(span, "-")
		first, err := strconv.Atoi(from)
		last := first
		if err == nil && ranged {
			last, err = strconv.Atoi(to)
		}
		if err != nil || first < 0 || last < first || last >= len(all) {
			return nil, errTimelineLeftOut
		}
		out = append(out, all[first:last+1]...)
	}
	return out[:len(out):len(out)], nil
}
