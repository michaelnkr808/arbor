package programs

import "testing"

// A saved word is shown only when it is plain: letters, digits, dashes and
// underscores, at most 20 characters; anything else is "unknown".
func TestShownWord(t *testing.T) {
	for saved, want := range map[string]string{
		"":                           "claude",
		"claude":                     "claude",
		"codex":                      "codex",
		"opencode":                   "opencode",
		"zzz":                        "zzz",
		"my-tool_2":                  "my-tool_2",
		"abcdefghijklmnopqrstuvwxyz": "abcdefghijklmnopqrst",
		"zz z":                       "unknown",
		"zz\x1b[31m":                 "unknown",
		"\"quoted\"":                 "unknown",
		"zz\n":                       "unknown",
		"wörd":                       "unknown",
	} {
		if got := Shown(saved); got != want {
			t.Errorf("Shown(%q) = %q, want %q", saved, got, want)
		}
	}
}
