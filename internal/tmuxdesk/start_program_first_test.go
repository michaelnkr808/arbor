package tmuxdesk

import (
	"slices"
	"strings"
	"testing"
)

func TestAPlainStartOfEveryProgramTakesItsRowsModelAndEffort(t *testing.T) {
	for _, tc := range []struct {
		program, effort string
		want            []string
	}{
		{ProgramCodex, "high", []string{"-m", "m1", "-c", "model_reasoning_effort=high"}},
		{"agy", "", []string{"--model", "m1"}},
		{"muse", "none", []string{"--model", "m1", "--reasoning-effort", "none"}},
		{"grok", "", []string{"--model", "m1"}},
	} {
		o := StartOptions{Program: tc.program, Dir: t.TempDir(), Model: "m1", Effort: tc.effort}
		if _, err := checkStartOptions(&o); err != nil {
			t.Fatalf("%s: %v", tc.program, err)
		}
		args := startArgs("n", "/bin/"+tc.program, o)
		at := slices.Index(args, "/bin/"+tc.program)
		if at < 0 || !slices.Equal(args[at+1:], tc.want) {
			t.Errorf("%s: %q", tc.program, args)
		}
		if got := strings.Join(ProgramWords(o), " "); got != tc.program+" "+strings.Join(tc.want, " ") {
			t.Errorf("%s: the Command line shows %q", tc.program, got)
		}
	}
}

func TestAStartRefusesAModelNameWithASpaceAControlCharacterOrTooLong(t *testing.T) {
	for _, program := range []string{"", ProgramCodex, "agy"} {
		for _, model := range []string{"gpt 5", "gpt\t5", "opus\n--x", "a\x1bb", "a\u00a0b", strings.Repeat("m", 121), strings.Repeat("m", 300)} {
			o := StartOptions{Program: program, Dir: t.TempDir(), Model: model}
			_, err := checkStartOptions(&o)
			if err == nil || !strings.Contains(err.Error(), "model") {
				t.Errorf("%q with model %q: %v", program, model, err)
			}
		}
		o := StartOptions{Program: program, Dir: t.TempDir(), Model: strings.Repeat("m", 120)}
		if _, err := checkStartOptions(&o); err != nil {
			t.Errorf("%q with a 120-character model: %v", program, err)
		}
	}
}

func TestAStartRefusesAnEffortOrModelItsProgramDoesNotTake(t *testing.T) {
	for _, o := range []StartOptions{
		{Program: "grok", Effort: "ultra"},
		{Program: "agy", Effort: "turbo"},
		{Program: "muse", Model: "-x"},
		{Program: "agy", Model: "--prompt-interactive"},
	} {
		o.Dir = t.TempDir()
		if _, err := checkStartOptions(&o); err == nil {
			t.Errorf("%+v was not refused", o)
		}
	}
}
