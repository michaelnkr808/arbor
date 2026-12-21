package tmuxdesk

import (
	"context"
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestGrokBuildSessionIDsAreUUIDsArborMakes(t *testing.T) {
	g := programs.ByID(programs.IDGrok)
	for i := 0; i < 20; i++ {
		id, err := NewNamedSessionID(g)
		if err != nil || !NamedSessionID(g, id) || !uuidForm.MatchString(id) {
			t.Fatalf("id %q, err %v", id, err)
		}
	}
	oc, _ := NewOpenCodeSessionID()
	for id, want := range map[string]bool{
		"6f1e2d3c-1111-4abc-8def-0123456789ab": true,
		oc:                                     false,
		"":                                     false,
		"main":                                 false,
		"6f1e2d3c-1111-4abc-8def-0123456789ab --always-approve": false,
	} {
		if got := NamedSessionID(g, id); got != want {
			t.Errorf("%q: %v, want %v", id, got, want)
		}
	}
	if NamedSessionID(programs.ByID(programs.IDOpenCode), "6f1e2d3c-1111-4abc-8def-0123456789ab") || !NamedSessionID(programs.ByID(programs.IDOpenCode), oc) {
		t.Error("OpenCode's session ids changed")
	}
	for _, id := range []string{programs.IDClaudeCode, programs.IDCodex, programs.IDAntigravity, programs.IDMuse} {
		if _, err := NewNamedSessionID(programs.ByID(id)); err == nil || NamedSessionID(programs.ByID(id), "6f1e2d3c-1111-4abc-8def-0123456789ab") {
			t.Errorf("%s got a session id of Arbor's", id)
		}
	}
}

func TestAGrokBuildStartNamesItsSessionAndAResumeContinuesItOnTheSameModel(t *testing.T) {
	const id = "6f1e2d3c-1111-4abc-8def-0123456789ab"
	d, log, stand := grokDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir(), SessionID: id, Model: "grok-4.7", Args: []string{"you are the tester"}}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	at := slices.Index(args, stand)
	if at < 0 || !slices.Equal(args[at+1:at+3], []string{"--session-id", id}) || !slices.Contains(args, "grok-4.7") || args[len(args)-1] != "--rules=you are the tester" {
		t.Fatalf("args %q", args)
	}
	if slices.Contains(args, "--resume") {
		t.Errorf("a new session was resumed: %q", args)
	}
	d, log, stand = grokDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir(), Resume: id, Model: "grok-4.7"}); err != nil {
		t.Fatal(err)
	}
	args = newSession(t, log)
	at = slices.Index(args, stand)
	if at < 0 || !slices.Equal(args[at+1:at+3], []string{"--resume", id}) || !slices.Contains(args, "grok-4.7") || slices.Contains(args, "--session-id") || slices.Contains(args, "--fork-session") {
		t.Fatalf("args %q", args)
	}
}

func TestAGrokBuildStartRefusesASessionItCantName(t *testing.T) {
	const id = "6f1e2d3c-1111-4abc-8def-0123456789ab"
	oc, _ := NewOpenCodeSessionID()
	for name, o := range map[string]StartOptions{
		"an OpenCode id":             {SessionID: oc},
		"a word for a resume":        {Resume: "latest"},
		"a title for a resume":       {Resume: "my session"},
		"both":                       {SessionID: id, Resume: id},
		"a first prompt on a resume": {Resume: id, Args: []string{"go on"}},
		"a fork":                     {Fork: &ForkOptions{From: id, Instruction: "x"}},
	} {
		d, log, _ := grokDesk(t)
		o.Program, o.Name, o.Dir = "grok", "gk", t.TempDir()
		if _, err := d.Start(context.Background(), o); err == nil {
			t.Errorf("%s: started %q", name, newSession(t, log))
		}
	}
}
