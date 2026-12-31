package codexcli

import "testing"

func TestAReleaseIsComparedWithTheOneAsked(t *testing.T) {
	for version, want := range map[string][2]bool{
		"codex-cli 0.175.0":   {true, true},
		"codex-cli 1.0.0":     {true, true},
		"codex-cli 0.174.1":   {false, true},
		"codex-cli 0.9.0":     {false, true},
		"codex-cli 0.175.0-a": {false, false},
		"":                    {false, false},
	} {
		program, _ := standInCodex(t, version)
		if yes, known := AtLeast(program, "0.175.0"); yes != want[0] || known != want[1] {
			t.Errorf("%q: %v %v, want %v", version, yes, known, want)
		}
	}
	program, _ := standInCodex(t, "codex-cli 0.180.0")
	if yes, known := AtLeast(program, "0.181.0"); yes || !known {
		t.Errorf("0.180.0 at least 0.181.0: %v %v", yes, known)
	}
}
