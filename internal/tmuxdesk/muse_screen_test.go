package tmuxdesk

import (
	"os"
	"path/filepath"
	"testing"
)

func museCapture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "muse", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func musePaste(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "muse", name+".paste"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRealMuseCodeScreensReadAsTheyLook(t *testing.T) {
	for _, c := range []struct {
		name  string
		state MuseState
		ready NotReady
		model string
	}{
		{"home-empty-120", MuseIdle, Ready, "echo"},
		{"home-after-clear-120", MuseIdle, Ready, "echo"},
		{"answered-idle-120", MuseIdle, Ready, "echo"},
		{"working-120", MuseWorking, NotReadyWorking, "echo"},
		{"working-draft-120", MuseWorking, NotReadyWorking, "echo"},
		{"working-double-check-120", MuseWorking, NotReadyWorking, "echo"},
		{"trust-120", MuseAsking, NotReadyAsking, ""},
		{"home-draft-120", MuseUnknown, Ready, "echo"},
		{"command-list-120", MuseUnknown, Ready, "echo"},
		{"command-list-e-120", MuseUnknown, Ready, "echo"},
		{"exit-typed-120", MuseUnknown, Ready, "echo"},
		{"pasted-short-120", MuseUnknown, Ready, "echo"},
		{"pasted-long-120", MuseUnknown, Ready, "echo"},
		{"shell-mode-120", MuseUnknown, NotReadyNoInput, ""},
	} {
		screen := museCapture(t, c.name)
		state, model := MuseScreen(screen)
		if state != c.state || model != c.model {
			t.Errorf("%s: state %d model %q, want %d %q", c.name, state, model, c.state, c.model)
		}
		if r, _ := MuseReadiness(screen); r != c.ready {
			t.Errorf("%s: readiness %d, want %d", c.name, r, c.ready)
		}
		if r, _ := ReplyReadiness(screen, "muse"); r != c.ready {
			t.Errorf("%s: reply readiness %d, want %d", c.name, r, c.ready)
		}
	}
	if q := MuseQuestion(museCapture(t, "trust-120")); q != "Do you trust this workspace?" {
		t.Errorf("trust question %q", q)
	}
}

func TestOnlyAnEmptyMuseCodeBoxTakesAReply(t *testing.T) {
	for name, empty := range map[string]bool{
		"home-empty-120":    true,
		"answered-idle-120": true,
		"home-draft-120":    false,
		"command-list-120":  false,
		"exit-typed-120":    false,
		"pasted-long-120":   false,
	} {
		typed, found := MuseInputText(museCapture(t, name))
		if !found || (typed == "") != empty {
			t.Errorf("%s: typed %q found %v, want empty %v", name, typed, found, empty)
		}
	}
	if typed, _ := MuseInputText(museCapture(t, "home-draft-120")); typed != "adraftofmine" {
		t.Errorf("the draft reads %q", typed)
	}
	if _, found := MuseInputText(museCapture(t, "trust-120")); found {
		t.Error("the trust question has no input box")
	}
}

func TestAMuseCodePasteCountsOnlyAsItShows(t *testing.T) {
	for _, name := range []string{"pasted-short-120", "pasted-wrap-120", "pasted-long-120"} {
		screen, text := museCapture(t, name), musePaste(t, name)
		if !musePasted(screen, text) {
			t.Errorf("%s: the paste is not seen", name)
		}
		if !pastedReady(screen, "muse", text) {
			t.Errorf("%s: not at its box after the paste", name)
		}
		if musePasted(screen, text+" more") {
			t.Errorf("%s: another text is taken for the paste", name)
		}
	}
	for _, name := range []string{"home-empty-120", "home-draft-120", "working-draft-120", "trust-120", "command-list-120"} {
		if musePasted(museCapture(t, name), "a draft of mine") && name != "home-draft-120" {
			t.Errorf("%s: taken for a paste", name)
		}
	}
	if musePasted(museCapture(t, "working-draft-120"), "typed while it works") {
		t.Error("a box under a running turn is taken for a paste")
	}
}

func TestMuseCodesQuitIsTypedOnlyAtAnEmptyBoxAndEnteredOnlyWhenPicked(t *testing.T) {
	for name, want := range map[string]string{
		"home-empty-120":     "",
		"answered-idle-120":  "",
		"home-draft-120":     "something is already typed in its input box",
		"working-120":        "it is working",
		"trust-120":          "it is asking a question",
		"shell-mode-120":     "its input box is not on screen",
		"command-list-e-120": "something is already typed in its input box",
	} {
		if got := museQuitReady(museCapture(t, name)); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if !museQuitPicked(museCapture(t, "exit-typed-120"), "/exit", "Quit when idle") {
		t.Error("/exit typed alone is not seen as picked")
	}
	for _, name := range []string{"command-list-120", "command-list-e-120", "home-empty-120", "home-draft-120"} {
		if museQuitPicked(museCapture(t, name), "/exit", "Quit when idle") {
			t.Errorf("%s: seen as /exit picked", name)
		}
	}
}
