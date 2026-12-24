package agentsview

import "testing"

func TestAReadAtANewPaneSizeKeepsTheLastState(t *testing.T) {
	type read struct {
		state  CodexState
		size   string
		failed bool
	}
	wide := "120x40"
	for name, c := range map[string]struct {
		reads []read
		want  []CodexState
	}{
		"working, cut to nothing it knows": {[]read{{CodexWorking, wide, false}, {CodexStarting, "80x24", false}, {CodexWorking, "80x24", false}}, []CodexState{CodexWorking, CodexWorking, CodexWorking}},
		"working, cut to an idle look":     {[]read{{CodexWorking, wide, false}, {CodexIdle, "80x24", false}, {CodexWorking, "80x24", false}}, []CodexState{CodexWorking, CodexWorking, CodexWorking}},
		"idle, cut to nothing it knows":    {[]read{{CodexIdle, wide, false}, {CodexStarting, "80x24", false}, {CodexIdle, "80x24", false}}, []CodexState{CodexIdle, CodexIdle, CodexIdle}},
		"asking, cut to nothing it knows":  {[]read{{CodexNeedsYou, wide, false}, {CodexStarting, "80x24", false}, {CodexNeedsYou, "80x24", false}}, []CodexState{CodexNeedsYou, CodexNeedsYou, CodexNeedsYou}},
		"redrawn after the read":           {[]read{{CodexWorking, wide, false}, {CodexWorking, "80x24", false}, {CodexStarting, "80x24", false}, {CodexWorking, "80x24", false}}, []CodexState{CodexWorking, CodexWorking, CodexWorking, CodexWorking}},
		"starts asking at once":            {[]read{{CodexWorking, wide, false}, {CodexNeedsYou, "80x24", false}}, []CodexState{CodexWorking, CodexNeedsYou}},
		"starts working at once":           {[]read{{CodexIdle, wide, false}, {CodexWorking, "80x24", false}}, []CodexState{CodexIdle, CodexWorking}},
		"failed at once":                   {[]read{{CodexWorking, wide, false}, {CodexIdle, "80x24", true}}, []CodexState{CodexWorking, CodexIdle}},
		"really stopped":                   {[]read{{CodexWorking, wide, false}, {CodexIdle, "80x24", false}, {CodexIdle, "80x24", false}, {CodexIdle, "80x24", false}, {CodexIdle, "80x24", false}}, []CodexState{CodexWorking, CodexWorking, CodexWorking, CodexWorking, CodexIdle}},
		"stopped with no resize":           {[]read{{CodexWorking, wide, false}, {CodexIdle, wide, false}}, []CodexState{CodexWorking, CodexIdle}},
		"live with no resize":              {[]read{{CodexWorking, wide, false}, {CodexStarting, wide, false}}, []CodexState{CodexWorking, CodexStarting}},
		"a size that could not be read":    {[]read{{CodexWorking, wide, false}, {CodexWorking, "", false}, {CodexStarting, "80x24", false}}, []CodexState{CodexWorking, CodexWorking, CodexWorking}},
	} {
		var last []CodexPane
		for i, r := range c.reads {
			now := []CodexPane{{Name: "a", PaneID: "%5", Runtime: "grok", State: r.state, Size: r.size, Failed: r.failed}}
			steadyThroughResize(last, now)
			if now[0].State != c.want[i] {
				t.Errorf("%s: read %d shows %q, want %q", name, i, now[0].State, c.want[i])
			}
			last = now
		}
	}
	other := []CodexPane{{Name: "a", PaneID: "%6", Runtime: "grok", State: CodexIdle, Size: "80x24"}}
	steadyThroughResize([]CodexPane{{Name: "a", PaneID: "%5", Runtime: "grok", State: CodexWorking, Size: wide}}, other)
	if other[0].State != CodexIdle {
		t.Errorf("another pane took the state of the old one: %q", other[0].State)
	}
}
