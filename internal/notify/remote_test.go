package notify

import (
	"reflect"
	"testing"
)

func agent(id, name string, needs bool) RemoteAgent {
	return RemoteAgent{ID: id, Name: name, NeedsYou: needs}
}

func TestRemoteFirstReportSaysNothing(t *testing.T) {
	w := NewRemoteWatch()
	if got := w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", true)}); len(got) != 0 {
		t.Fatalf("an agent that already waited made %v", got)
	}
}

func TestRemoteOneTransitionFiresOnce(t *testing.T) {
	w := NewRemoteWatch()
	w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", false)})
	want := []RemoteEvent{{Machine: "studio", ID: "a", Name: "alpha"}}
	if got := w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", true)}); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := 0; i < 3; i++ {
		if got := w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", true)}); len(got) != 0 {
			t.Fatalf("repeat %d: %v", i, got)
		}
	}
	w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", false)})
	if got := w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", true)}); !reflect.DeepEqual(got, want) {
		t.Fatalf("a second wait: got %v", got)
	}
}

func TestRemoteNotConnectedReadsNothingAndKeepsThePast(t *testing.T) {
	w := NewRemoteWatch()
	w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", false)})
	w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", true), agent("b", "beta", false)})
	if got := w.Observe("studio", false, []RemoteAgent{agent("a", "alpha", true), agent("b", "beta", true)}); len(got) != 0 {
		t.Fatalf("a machine that is not live fired %v", got)
	}
	got := w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", true), agent("b", "beta", false)})
	if len(got) != 0 {
		t.Fatalf("an old wait fired again on reconnect: %v", got)
	}
}

func TestRemoteAWaitThatBeganWhileAwayFiresOnceOnReconnect(t *testing.T) {
	w := NewRemoteWatch()
	w.Observe("studio", true, []RemoteAgent{agent("b", "beta", false)})
	w.Observe("studio", false, nil)
	back := []RemoteAgent{agent("b", "beta", true)}
	if got := w.Observe("studio", true, back); len(got) != 1 || got[0].Name != "beta" {
		t.Fatalf("got %v", got)
	}
	if got := w.Observe("studio", true, back); len(got) != 0 {
		t.Fatalf("again: %v", got)
	}
}

func TestRemoteMachinesAreKeptApart(t *testing.T) {
	w := NewRemoteWatch()
	w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", false)})
	w.Observe("mini", true, []RemoteAgent{agent("a", "alpha", true)})
	if got := w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", true)}); len(got) != 1 || got[0].Machine != "studio" {
		t.Fatalf("got %v", got)
	}
}

func TestRemoteForgetStartsARemovedMachineOver(t *testing.T) {
	w := NewRemoteWatch()
	w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", false)})
	w.Forget(map[string]bool{})
	if got := w.Observe("studio", true, []RemoteAgent{agent("a", "alpha", true)}); len(got) != 0 {
		t.Fatalf("a re-added machine fired for what already waited: %v", got)
	}
}

func TestRemoteTextNamesTheMachine(t *testing.T) {
	if got := (RemoteEvent{Machine: "studio", Name: "alpha"}).Text(); got != "alpha needs you on studio" {
		t.Fatalf("got %q", got)
	}
}
