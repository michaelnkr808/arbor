package workspace

import (
	"os"
	"testing"
)

func TestAgentFilingsSetClearAndReload(t *testing.T) {
	w := newWS(t)
	if all, err := w.AgentFilings(); err != nil || len(all) != 0 {
		t.Fatalf("empty store: %v %v", all, err)
	}
	if err := w.SetAgentFiling("one", "p1"); err != nil {
		t.Fatal(err)
	}
	if err := w.SetAgentFiling("two", "p2"); err != nil {
		t.Fatal(err)
	}
	if err := w.SetAgentFiling("", "p1"); err != nil { // nothing to file
		t.Fatal(err)
	}
	// a second workspace on the same folder sees the same choices: they live on disk
	again := Open(w.Home())
	all, err := again.AgentFilings()
	if err != nil || len(all) != 2 || all["one"].ProjectID != "p1" || all["two"].ProjectID != "p2" || all["one"].At.IsZero() {
		t.Fatalf("reloaded = %+v %v", all, err)
	}
	if err := w.ClearAgentFiling("one"); err != nil {
		t.Fatal(err)
	}
	all, _ = again.AgentFilings()
	if _, still := all["one"]; still || len(all) != 1 {
		t.Fatalf("after clear = %+v", all)
	}
}

func TestForgetAgentFilingsDropsOnlyWhatTheFunctionSaysAndWritesOnlyThen(t *testing.T) {
	w := newWS(t)
	for _, n := range []string{"a", "b", "c"} {
		if err := w.SetAgentFiling(n, "p"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.ForgetAgentFilings(func(n string, _ AgentFiling) bool { return n != "b" }); err != nil {
		t.Fatal(err)
	}
	all, _ := w.AgentFilings()
	if len(all) != 1 || all["b"].ProjectID != "p" {
		t.Fatalf("kept = %+v, want only b", all)
	}
	// nothing to drop: the file is not rewritten
	info, err := os.Stat(w.agentFilingPath())
	if err != nil {
		t.Fatal(err)
	}
	if err := w.ForgetAgentFilings(func(string, AgentFiling) bool { return false }); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(w.agentFilingPath())
	if !after.ModTime().Equal(info.ModTime()) {
		t.Error("the file was rewritten though nothing was dropped")
	}
}

func TestADamagedFilingsFileIsAnErrorNotSilentlyEmpty(t *testing.T) {
	w := newWS(t)
	if err := os.MkdirAll(w.Home(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.agentFilingPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.AgentFilings(); err == nil {
		t.Error("a damaged file must say so")
	}
	if err := w.SetAgentFiling("x", "p"); err == nil {
		t.Error("saving over a damaged file must not quietly replace it")
	}
}
