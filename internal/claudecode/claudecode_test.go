package claudecode

import (
	"context"
	"reflect"
	"testing"
)

var bg = context.Background()

// sampleList mixes everything lenient parsing must survive: unknown fields,
// a missing status, an unknown kind, wrong types, and a non-object entry.
const sampleList = `[
 {"id":"aaaa1111","name":"one","kind":"interactive","state":"working","status":"busy","pid":10,
  "startedAt":1794203172762,"cwd":"/r/.claude/worktrees/one","sessionId":"s-1","futureField":{"x":1}},
 {"id":"bbbb2222","name":"two","kind":"interactive","state":"blocked","status":"waiting","waitingFor":"permission prompt"},
 {"id":"cccc3333","name":"three","kind":"interactive","state":"done"},
 {"id":"dddd4444","kind":"scheduled","state":"mystery"},
 {"id":"eeee5555","name":"five","kind":"interactive","state":"working","status":"idle"},
 {"id":"ffff6666","name":"six","state":"failed"},
 {"id":"gggg7777","name":"seven","state":"stopped"},
 {"id":"hhhh8888","name":7,"pid":"nope","startedAt":"later","waitingFor":["x"],"state":"working"},
 "not an object",
 null,
 42
]`

func TestListParsesLeniently(t *testing.T) {
	f := newFake(t)
	f.set("agents.json", sampleList)
	got, err := f.List(bg, ListOptions{All: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 8 {
		t.Fatalf("got %d sessions, want 8 (non-objects skipped): %+v", len(got), got)
	}
	want := []struct {
		id     string
		state  State
		reason string
	}{
		{"aaaa1111", StateWorking, ""},
		{"bbbb2222", StateNeedsYou, "waiting for your permission"},
		{"cccc3333", StateDone, ""},
		{"dddd4444", StateUnknown, ""},
		{"eeee5555", StateIdle, ""}, // working + idle means waiting for the next message
		{"ffff6666", StateFailed, ""},
		{"gggg7777", StateStopped, ""},
		{"hhhh8888", StateWorking, ""}, // wrong types become empty values
	}
	for i, w := range want {
		s := got[i]
		if s.ID != w.id || s.State != w.state || s.Reason != w.reason {
			t.Errorf("session %d = %s %s %q, want %s %s %q", i, s.ID, s.State, s.Reason, w.id, w.state, w.reason)
		}
	}
	first := got[0]
	if first.Name != "one" || first.PID != 10 || first.SessionID != "s-1" {
		t.Errorf("first session fields wrong: %+v", first)
	}
	if first.Started.UnixMilli() != 1794203172762 {
		t.Errorf("started = %v", first.Started)
	}
}

// A session claude calls "background" (started outside Arbor with --bg) is not
// Arbor's to list: it is dropped from the list.
func TestListSkipsBackgroundSessions(t *testing.T) {
	f := newFake(t)
	f.set("agents.json", `[{"id":"aaaa1111","name":"bg","kind":"background","state":"working"},{"id":"bbbb2222","name":"term","kind":"interactive","state":"working"}]`)
	got, err := f.List(bg, ListOptions{All: true})
	if err != nil || len(got) != 1 || got[0].ID != "bbbb2222" {
		t.Errorf("got %+v, %v; want only the interactive session", got, err)
	}
}

func TestListToleratesTextAfterTheArray(t *testing.T) {
	f := newFake(t)
	f.set("agents.json", `[{"id":"aaaa1111","kind":"interactive"}]`+"\nupdate available: run claude update\n")
	got, err := f.List(bg, ListOptions{})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestListRefusesRelativeCwd(t *testing.T) {
	f := newFake(t)
	if _, err := f.List(bg, ListOptions{Cwd: "relative"}); err == nil {
		t.Error("a relative cwd should be refused")
	}
	if _, err := f.List(bg, ListOptions{Cwd: "--all"}); err == nil {
		t.Error("a flag-like cwd should be refused")
	}
}

func TestListRejectsNonArray(t *testing.T) {
	f := newFake(t)
	f.set("agents.json", `{"oops":true}`)
	if _, err := f.List(bg, ListOptions{}); err == nil {
		t.Fatal("expected an error for a reply that is not a JSON array")
	}
}

func TestListArguments(t *testing.T) {
	f := newFake(t)
	if _, err := f.List(bg, ListOptions{All: true, Cwd: "/some/dir"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.List(bg, ListOptions{}); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"agents", "--json", "--all", "--cwd=/some/dir"},
		{"agents", "--json"},
	}
	if got := f.calls(t); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

func TestNeutralStates(t *testing.T) {
	cases := []struct {
		state, status, waiting string
		want                   State
		reason                 string
	}{
		{"working", "busy", "", StateWorking, ""},
		{"working", "idle", "", StateIdle, ""},
		{"working", "waiting", "input needed", StateNeedsYou, "waiting for your answer"},
		{"blocked", "waiting", "sandbox request", StateNeedsYou, "asking to leave its sandbox"},
		{"blocked", "", "worker request", StateNeedsYou, "a helper agent is asking"},
		{"blocked", "", "dialog open", StateNeedsYou, "a dialog is open"},
		{"blocked", "", "", StateNeedsYou, "needs you"},
		{"blocked", "", "something new", StateNeedsYou, "waiting: something new"},
		{"done", "idle", "", StateDone, ""},
		{"", "busy", "", StateWorking, ""},
		{"", "", "", StateUnknown, ""},
		{"working", "", "", StateWorking, ""},
	}
	for _, c := range cases {
		got, reason := neutralState(c.state, c.status, c.waiting)
		if got != c.want || reason != c.reason {
			t.Errorf("neutralState(%q,%q,%q) = %s %q, want %s %q", c.state, c.status, c.waiting, got, reason, c.want, c.reason)
		}
	}
}
