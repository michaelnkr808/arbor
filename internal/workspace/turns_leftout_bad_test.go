package workspace

import "testing"

func TestATimelineNamingPathsItLacksIsAnError(t *testing.T) {
	for _, at := range []string{"0-5", "3", "-1", "2-1", "x", "0,,1"} {
		s := sharedTimeline{Version: timelineShared, Trees: []sharedTree{{Root: "/w/a", NextSeq: 2,
			LeftOut: []TurnLeftOut{{Path: "a", Why: "w"}, {Path: "b", Why: "w"}, {Path: "c", Why: "w"}},
			Turns:   []sharedEntry{{TurnEntry: TurnEntry{Seq: 1}, LeftOutAt: at}}}}}
		if _, err := s.expand(); err == nil {
			t.Errorf("%q was read as a list", at)
		}
	}
}
