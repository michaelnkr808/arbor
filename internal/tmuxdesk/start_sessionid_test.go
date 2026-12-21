package tmuxdesk

import (
	"slices"
	"testing"
)

// A new conversation's id Arbor gives goes last on claude's command line, as
// --resume does (the owner's extra flags stay before it).
func TestSessionIDGoesLastOnClaudesCommandLine(t *testing.T) {
	dir := t.TempDir()
	id, err := NewSessionID()
	if err != nil || !uuidForm.MatchString(id) || id[14] != '4' {
		t.Fatalf("NewSessionID = %q, %v", id, err)
	}
	if other, _ := NewSessionID(); other == id {
		t.Fatal("two new ids are the same")
	}
	args := startArgs("c1", "/bin/claude", StartOptions{Dir: dir, SessionID: id, ExtraFlags: []string{"--verbose"}})
	tail := args[len(args)-3:]
	if want := []string{"--verbose", "--session-id", id}; !slices.Equal(tail, want) {
		t.Errorf("claude tail = %q", tail)
	}
	if none := startArgs("c1", "/bin/claude", StartOptions{Dir: dir}); slices.Contains(none, "--session-id") {
		t.Errorf("an id with none given: %q", none)
	}
}

func TestSessionIDRefusals(t *testing.T) {
	dir := t.TempDir()
	const id = "0f8fad5b-d9cb-469f-a165-70867728950e"
	for name, o := range map[string]StartOptions{
		"not a uuid": {Dir: dir, Name: "n1", SessionID: "abc-123"},
		"a flag":     {Dir: dir, Name: "n1", SessionID: "--x"},
		"upper case": {Dir: dir, Name: "n1", SessionID: "0F8FAD5B-D9CB-469F-A165-70867728950E"},
		"and resume": {Dir: dir, Name: "n1", SessionID: id, Resume: "abc"},
		"and fork":   {Dir: dir, Name: "n1", SessionID: id, Fork: &ForkOptions{From: "abc", Instruction: "go"}},
		"for codex":  {Dir: dir, Name: "n1", SessionID: id, Program: ProgramCodex},
	} {
		o := o
		if _, err := checkStartOptions(&o); err == nil {
			t.Errorf("%s: no refusal", name)
		}
	}
	o := StartOptions{Dir: dir, Name: "n1", SessionID: id}
	if _, err := checkStartOptions(&o); err != nil {
		t.Errorf("a good id refused: %v", err)
	}
}
