package ownevents

import (
	"slices"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
)

func (l Log) Ends(of string) []common.TurnEnd {
	s := l.sessions[of]
	if _, helper := l.parents[of]; helper || s == nil {
		return nil
	}
	return slices.Clone(s.ends)
}

func (l Log) helperWorks(of string, at time.Time) bool {
	for id, s := range l.sessions {
		if id != of && s.turn == Started && s.helperCounts(at) && l.inFamily(id, of) {
			return true
		}
	}
	return false
}
