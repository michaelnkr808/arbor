package agentsview

import (
	"slices"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
)

const (
	endCounts   = 2 * time.Minute
	failureRest = time.Second
)

func (n *notifyState) hearEnds(prev, next common.AgentSet) {
	for id, now := range next {
		if was, seen := prev[id]; seen {
			next[id] = heardSince(was, now, n.Screens[id].idle)
			continue
		}
		now.Ends, now.Heard = nil, now.Looked
		next[id] = now
	}
}

func heardSince(was, now common.AgentSnap, rests bool) common.AgentSnap {
	ends, watched := now.Ends, rests && was.State == claudecode.StateWorking
	now.Ends, now.Heard = nil, was.Heard
	finished := now.State == claudecode.StateIdle && was.State == claudecode.StateWorking
	if finished || now.State == claudecode.StateWorking && !now.Told {
		now.Unseen = was.Unseen
	}
	if now.State == claudecode.StateNeedsYou || finished && len(ends) == 0 {
		if now.Looked.After(now.Heard) {
			now.Heard = now.Looked
		}
		return now
	}
	fresh := slices.DeleteFunc(slices.Clone(ends), func(e common.TurnEnd) bool { return !e.At.After(was.Heard) })
	if rests && !watched && len(fresh) > 0 {
		if last := fresh[len(fresh)-1]; last.Failed && now.Looked.Sub(last.At) < failureRest {
			fresh, now.Looked = fresh[:len(fresh)-1], last.At.Add(-1)
		}
	}
	if len(fresh) == 0 {
		return now
	}
	now.Heard = fresh[len(fresh)-1].At
	seen := -1
	if watched {
		seen = len(fresh) - 1
		if first := slices.IndexFunc(fresh, func(e common.TurnEnd) bool { return !e.HelperWorks }); finished && first >= 0 {
			seen, now.Failed = first, fresh[first].Failed
		}
	}
	for i, e := range fresh {
		last := rests && i == len(fresh)-1
		switch {
		case i == seen, e.Stopped:
		case !e.At.After(was.Looked) && now.Looked.Sub(e.At) >= endCounts:
		case !e.HelperWorks || last && now.Told:
			now.Ends = append(now.Ends, e)
		case last:
			now.State, now.Unseen = claudecode.StateWorking, e.At
		}
	}
	return now
}

func (m *State) turnUnseen(key string) bool {
	now := m.notify.CodexPrev[key]
	return len(now.Ends) > 0 || now.State == claudecode.StateIdle && !now.Unseen.IsZero()
}
