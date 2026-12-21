package tmuxdesk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func realOpenCode(t *testing.T, name string) openCodeLook {
	t.Helper()
	styled, err := os.ReadFile(filepath.Join("testdata", "opencode", name+".ansi"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.ReadFile(filepath.Join("testdata", "opencode", name+".info"))
	if err != nil {
		t.Fatal(err)
	}
	v := map[string]string{}
	for _, f := range strings.Fields(string(info)) {
		k, val, _ := strings.Cut(f, "=")
		v[k] = val
	}
	mark := strings.Join([]string{openCodeCursorMark, v["cursor_flag"], v["cursor_x"], v["cursor_y"], v["width"], v["height"]}, " ")
	return readOpenCodeLook(string(styled) + mark + "\n")
}

func realOpenCodePaste(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "opencode", name+".paste"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRealOpenCodeIsReadyOnlyIdleAtAnEmptyBoxWithNothingOverIt(t *testing.T) {
	for name, want := range map[string]NotReady{
		"home-empty-120":                 Ready,
		"home-empty-80":                  Ready,
		"home-empty-44":                  Ready,
		"home-empty-30":                  NotReadyNoInput,
		"home-draft-120":                 NotReadyNoInput,
		"palette-120":                    NotReadyNoInput,
		"status-dialog-120":              NotReadyMenu,
		"command-list-120":               NotReadyNoInput,
		"command-list-second-picked-120": NotReadyNoInput,
		"shell-mode-120":                 NotReadyNoInput,
		"leader-key-120":                 NotReadyNoInput,
		"pasted-short-120":               NotReadyNoInput,
		"pasted-at-file-list-120":        NotReadyNoInput,
		"exit-typed-picked-120":          NotReadyNoInput,
		"after-exit-120":                 NotReadyNoInput,
	} {
		l := realOpenCode(t, name)
		if got, why := openCodeReady(l); got != want {
			t.Errorf("%s: %v (%q), want %v", name, got, why, want)
		}
	}
}

func TestRealOpenCodeScreensSayWhyNothingIsTyped(t *testing.T) {
	for name, want := range map[string]string{
		"home-empty-120":    "",
		"home-empty-30":     "its input box is not on screen",
		"home-draft-120":    "something is already typed in its input box",
		"palette-120":       "its input box is not on screen",
		"status-dialog-120": "a list or dialog is open over its input box",
		"leader-key-120":    "it is waiting for the rest of a key",
		"shell-mode-120":    "its input box is not on screen",
		"command-list-120":  "its input box is not on screen",
	} {
		if got := openCodeQuitReady(realOpenCode(t, name)); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestRealOpenCodeHintIsNotTypedTextButADraftIs(t *testing.T) {
	for name, want := range map[string]string{
		"home-empty-120": "",
		"home-empty-44":  "",
		"home-draft-120": "draft text not sent",
	} {
		l := realOpenCode(t, name)
		box, r, why := l.atBox()
		if r != Ready {
			t.Fatalf("%s: not at its box: %v %q", name, r, why)
		}
		if got, found := l.typed(box); !found || got != want {
			t.Errorf("%s: typed %q %v, want %q", name, got, found, want)
		}
	}
}

func TestATypedLineThatLooksLikeOpenCodesHintIsTypedText(t *testing.T) {
	l := realOpenCode(t, "home-draft-120")
	styled := strings.Replace(l.styled, "draft text not sent", "Ask anything… \"Fix\"", 1)
	fake := readOpenCodeLook(styled + "\n" + strings.Join([]string{openCodeCursorMark, "1", "26", "21", "120", "40"}, " "))
	box, r, _ := fake.atBox()
	if r != Ready {
		t.Fatalf("not at its box: %v", r)
	}
	if got, found := fake.typed(box); !found || got == "" {
		t.Errorf("typed %q %v: a draft drawn in the typed colour was read as the hint", got, found)
	}
}

func TestRealOpenCodePasteShowsOnlyWhenItsBoxHoldsExactlyTheText(t *testing.T) {
	for _, name := range []string{"pasted-short-120", "pasted-long-120", "pasted-wrap-120"} {
		l := realOpenCode(t, name)
		text := realOpenCodePaste(t, name)
		if !openCodePasted(l, text) {
			t.Errorf("%s: the paste of %q did not read as shown", name, text)
		}
		if openCodePasted(l, "another text "+text[:20]) {
			t.Errorf("%s: another text read as shown", name)
		}
	}
	if openCodePasted(realOpenCode(t, "pasted-long-120"), "a short reply") {
		t.Error("OpenCode's stand-in for a long paste read as a short text")
	}
	at := realOpenCode(t, "pasted-at-file-list-120")
	if openCodePasted(at, realOpenCodePaste(t, "pasted-at-file-list-120")) {
		t.Error("a paste with OpenCode's file list open over its box read as shown")
	}
	if openCodePasted(realOpenCode(t, "home-empty-120"), "Ask anything… \"Fix a TODO in the codebase\"") {
		t.Error("OpenCode's hint read as a pasted text")
	}
}

func TestRealOpenCodeQuitIsPickedOnlyWhenItsRowHasTheOtherBackground(t *testing.T) {
	q := "/exit"
	for name, want := range map[string]bool{
		"exit-typed-picked-120":          true,
		"command-list-120":               false,
		"command-list-second-picked-120": false,
		"home-empty-120":                 false,
		"pasted-at-file-list-120":        false,
	} {
		if got := openCodeQuitPicked(realOpenCode(t, name), q, "Exit the app"); got != want {
			t.Errorf("%s: picked %v, want %v", name, got, want)
		}
	}
	if openCodeQuitPicked(realOpenCode(t, "exit-typed-picked-120"), "/btw", "One-shot") {
		t.Error("the row not picked read as picked")
	}
}

func TestOneOpenCodeListRowAloneIsNeverReadAsPicked(t *testing.T) {
	l := realOpenCode(t, "exit-typed-picked-120")
	rows := strings.Split(l.styled, "\n")
	for i, row := range rows {
		if strings.Contains(row, "/btw") {
			rows = append(rows[:i], rows[i+1:]...)
			rows = append([]string{""}, rows...)
			break
		}
	}
	one := readOpenCodeLook(strings.Join(rows, "\n"))
	if openCodeQuitPicked(one, "/exit", "Exit the app") {
		t.Error("a list of one row was read as picked")
	}
}

func TestRealOpenCodeSessionScreensReadAsReadyOnlyWhenIdle(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "agentsview", "testdata", "opencode", "*.txt"))
	if err != nil || len(files) < 40 {
		t.Fatalf("%d screens: %v", len(files), err)
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(file)
		got, why := OpenCodeReadiness(string(b))
		switch {
		case strings.HasPrefix(name, "working") && got == Ready:
			t.Errorf("%s: a working screen read as ready", name)
		case strings.HasPrefix(name, "working2-") && name != "working2-44.txt" && got != NotReadyWorking:
			t.Errorf("%s: %v %q, want working", name, got, why)
		case (strings.HasPrefix(name, "idle") || strings.HasPrefix(name, "home")) && got != Ready:
			t.Errorf("%s: %v %q, want ready", name, got, why)
		}
	}
}

func TestReplyReadinessReadsOpenCodesOwnScreen(t *testing.T) {
	plain := realOpenCode(t, "home-empty-120").plain()
	if got, why := ReplyReadiness(plain, ProgramOpenCode); got != Ready {
		t.Errorf("idle at its box: %v %q", got, why)
	}
	if got, _ := ReplyReadiness(realOpenCode(t, "shell-mode-120").plain(), ProgramOpenCode); got == Ready {
		t.Error("its shell mode read as ready")
	}
}
