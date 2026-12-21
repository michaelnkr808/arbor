package tmuxdesk

import (
	"strings"
	"testing"
)

func TestOpenCodeShowsAPasteOfThreeLinesOrOver150CharactersAsItsLineCount(t *testing.T) {
	long := strings.Repeat("x", 151)
	for text, want := range map[string]string{
		"a short reply":               "",
		"one\ntwo":                    "",
		"one\ntwo\nthree":             "[Pasted ~3 lines]",
		"one\r\ntwo\r\nthree\r\nfour": "[Pasted ~4 lines]",
		"one\ntwo\n\n\n":              "",
		"\n\none\ntwo\nthree\n":       "[Pasted ~3 lines]",
		long:                          "[Pasted ~1 lines]",
		strings.Repeat("x", 150):      "",
		strings.Repeat("😀", 76):       "[Pasted ~1 lines]",
		long + "\nsecond":             "[Pasted ~2 lines]",
	} {
		if got := openCodeStandIn(text); got != want {
			t.Errorf("%q: stand-in %q, want %q", text, got, want)
		}
	}
}

func TestRealOpenCodeMultiLinePastesShowAsTheirOwnStandInOrTheirOwnLines(t *testing.T) {
	for _, name := range []string{"pasted-three-lines-120", "pasted-two-lines-120", "pasted-two-long-lines-120"} {
		look, text := realOpenCode(t, name), realOpenCodePaste(t, name)
		if !openCodePasted(look, text) {
			t.Errorf("%s: its own paste does not show", name)
		}
		if openCodePasted(look, text+"\nand one more line") {
			t.Errorf("%s: a paste of more lines shows", name)
		}
	}
	if openCodePasted(realOpenCode(t, "pasted-three-lines-120"), "one\ntwo\nthree\nfour") {
		t.Error("four lines read as the three-line stand-in")
	}
}

func TestRealOpenCodeSessionAfterATurnIsReadyAtItsEmptyBox(t *testing.T) {
	for _, name := range []string{"session-idle-120", "session-idle-200", "session-idle-80"} {
		look := realOpenCode(t, name)
		if r, why := OpenCodeReadiness(look.plain()); r != Ready {
			t.Errorf("%s: readiness %v %q", name, r, why)
		}
		if r, why := openCodeReady(look); r != Ready {
			t.Errorf("%s: ready %v %q", name, r, why)
		}
		if why := openCodeQuitReady(look); why != "" {
			t.Errorf("%s: quit %q", name, why)
		}
	}
}

func TestOpenCodeRepliesThatWouldNotReachItsModelAreRefusedBeforeTyping(t *testing.T) {
	for text, want := range map[string]string{
		"look at the tests":                "",
		"look at @hel":                     "starts with @",
		"@hel":                             "starts with @",
		"look at @hel and fix it":          "",
		"mail me@example.com":              "",
		"see the file\n@src/main.go":       "starts with @",
		"look at @hel  ":                   "starts with @",
		strings.Repeat("word ", 40) + "@x": "",
		"shot.png":                         "pictures or PDFs",
		"'my shot.PNG' notes.pdf":          "pictures or PDFs",
		"look at shot.png":                 "",
		".png":                             "",
		"exit":                             "would quit OpenCode",
		" quit ":                           "would quit OpenCode",
	} {
		got := OpenCodeReplyProblem(text)
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
