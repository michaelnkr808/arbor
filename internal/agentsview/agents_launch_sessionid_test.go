package agentsview

import (
	"reflect"
	"testing"
)

// --session-id is dropped from a carried-over launch the way --resume is:
// which conversation a restart continues is Arbor's to say, and an id given
// once (:close's new conversation) is never carried into another start. So an
// agent Arbor closed can be restarted or closed again, even counted as
// started by hand; ParseLaunchWithout still finds the owner's extra flags
// just before it.
func TestParseLaunchDropsTheSessionID(t *testing.T) {
	const id = "0f8fad5b-d9cb-469f-a165-70867728950e"
	for _, argv := range [][]string{
		{"claude", "--model", "haiku", "--session-id", id},
		{"claude", "--model", "haiku", "--session-id=" + id},
		{"claude", "--session-id", id, "--model", "haiku"},
	} {
		got, why := ParseLaunch(argv)
		if why != "" || !reflect.DeepEqual(got, RestartLaunch{Model: "haiku"}) {
			t.Errorf("%v: got %+v (%q)", argv, got, why)
		}
	}
	l, why := ParseLaunchWithout([]string{"claude", "--model", "opus", "--debug", "api", "--session-id", id}, "--debug api")
	if why != "" || l.Model != "opus" || len(l.Flags) != 0 {
		t.Errorf("before --session-id: %+v %q", l, why)
	}
}
