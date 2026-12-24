package tmuxdesk

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAFirstTurnGoesLastOnTheProgramsOwnCommand(t *testing.T) {
	const text = "You were closed by Arbor. Run mcp help -p; read /p/brief.md;"
	oc, err := NewOpenCodeSessionID()
	if err != nil {
		t.Fatal(err)
	}
	grok, err := NewNamedSessionID(programs.ByID(programs.IDGrok))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		o    StartOptions
		want []string
	}{
		"OpenCode":                {StartOptions{Program: "opencode", SessionID: oc}, []string{"--standalone", "--session", oc, "--prompt"}},
		"Grok Build":              {StartOptions{Program: "grok", SessionID: grok, Model: "m"}, []string{"--session-id", grok, "--model", "m", "--"}},
		"Grok Build, an identity": {StartOptions{Program: "grok", SessionID: grok, Args: []string{"- be kind"}}, []string{"--session-id", grok, "--rules=- be kind", "--"}},
	} {
		o, err := WithFirstTurn(c.o, text)
		if err != nil {
			t.Fatal(err)
		}
		o.Dir = t.TempDir()
		for range 2 {
			if _, err := checkStartOptions(&o); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		args := startArgs("a", "/bin/"+o.Program, o)
		words := args[slices.Index(args, "/bin/"+o.Program):]
		if want := append(append([]string{"/bin/" + o.Program}, c.want...), strings.TrimSuffix(text, ";")+"\\;"); !slices.Equal(words, want) {
			t.Errorf("%s:\ngot  %q\nwant %q", name, words, want)
		}
		if programs.ByProgram(o.Program).OneShot(words) {
			t.Errorf("%s: %q reads as a one-shot job", name, words)
		}
	}
}

func TestAFirstTurnIsRefusedWhereItCannotGo(t *testing.T) {
	oc, err := NewOpenCodeSessionID()
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		o    StartOptions
		text string
	}{
		"claude":          {StartOptions{}, "go"},
		"codex":           {StartOptions{Program: ProgramCodex}, "go"},
		"a resume":        {StartOptions{Program: ProgramOpenCode, Resume: oc}, "go"},
		"a flag":          {StartOptions{Program: ProgramOpenCode, SessionID: oc}, "--auto"},
		"only space":      {StartOptions{Program: ProgramOpenCode, SessionID: oc}, "  "},
		"a NUL":           {StartOptions{Program: ProgramOpenCode, SessionID: oc}, "a\x00b"},
		"with other args": {StartOptions{Program: ProgramOpenCode, SessionID: oc, Args: []string{"--auto"}}, "go"},
	} {
		c.o.Dir = t.TempDir()
		o, err := WithFirstTurn(c.o, c.text)
		if err == nil {
			_, err = checkStartOptions(&o)
		}
		if err == nil {
			t.Errorf("%s: started with a first message", name)
		}
	}
}
