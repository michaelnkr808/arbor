package tmuxdesk

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestRAfterARebootBringsBackAnOpenCodeAgentWithItsModel(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	if _, _, err := d.RestoreRecorded(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Resume: ocNamed, Model: "opencode/grok-code", NoLeftover: true}, 0); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "OPENCODE_CONFIG=") })
	if i < 1 || args[i-1] != "-e" {
		t.Fatalf("no model settings: %q", args)
	}
	data, err := os.ReadFile(strings.TrimPrefix(args[i], "OPENCODE_CONFIG="))
	if err != nil || string(data) != `{"model":"opencode/grok-code"}` {
		t.Errorf("settings %q %v", data, err)
	}
}

func TestOpenCodeNotIdleSaysWhatIsInTheWay(t *testing.T) {
	for name, want := range map[string]string{
		"home-empty-120":     "",
		"home-empty-44":      "",
		"session-idle-120":   "",
		"session-wrapup-120": "",
		"home-draft-120":     OpenCodeDraftWhy,
		"pasted-short-120":   OpenCodeDraftWhy,
		"palette-120":        OpenCodeUnreadWhy,
		"home-empty-30":      OpenCodeUnreadWhy,
		"shell-mode-120":     OpenCodeUnreadWhy,
	} {
		if got := OpenCodeNotIdle(realOpenCode(t, name).plain()); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	asking := "  △ Permission required\n  ← Access external directory ~/x\n\n  Allow once   Allow always   Reject   ctrl+f fullscreen  ⇆ select  enter confirm\n"
	if got := OpenCodeNotIdle(asking); got != OpenCodeAsksWhy {
		t.Errorf("a permission question: %q", got)
	}
	if OpenCodeAsksWhy != "OpenCode is asking a question" || OpenCodeDraftWhy != "it has a draft in its box" || !strings.HasPrefix(OpenCodeUnreadWhy, "Arbor can't read OpenCode's screen") {
		t.Error("the words changed")
	}
}

func TestOnlyOpenCodesHomeScreenWithAnEmptyBoxReadsAsHomeIdle(t *testing.T) {
	for name, want := range map[string]bool{
		"home-empty-120":     true,
		"home-empty-80":      true,
		"home-empty-44":      true,
		"home-draft-120":     false,
		"home-empty-30":      false,
		"session-idle-120":   false,
		"session-wrapup-120": false,
		"pasted-short-120":   false,
		"status-dialog-120":  true,
	} {
		if got := OpenCodeHomeIdle(realOpenCode(t, name).plain()); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	for name, want := range map[string]bool{"session-wrapup-120": true, "session-idle-120": true, "home-empty-120": true, "home-empty-44": true, "home-empty-30": false, "home-draft-120": false, "pasted-short-120": false, "palette-120": false} {
		if got := OpenCodeIdleAtEmptyBox(realOpenCode(t, name).plain()); got != want {
			t.Errorf("idle at an empty box %s: %v, want %v", name, got, want)
		}
	}
}

func TestTheStopOfARestartNamesWhatKeepsOpenCodeBusy(t *testing.T) {
	for why, want := range map[string]string{
		"":                               "",
		"it is asking a question":        OpenCodeAsksWhy,
		"it is working":                  "it is working",
		openCodeTyped:                    OpenCodeDraftWhy,
		openCodeOver:                     OpenCodeDialogWhy,
		"its input box is not on screen": OpenCodeUnreadWhy + " (its input box is not on screen)",
	} {
		if got := openCodeStopWords(why); got != want {
			t.Errorf("%q: %q, want %q", why, got, want)
		}
	}
	for name, want := range map[string]string{
		"session-idle-120":  "",
		"home-empty-120":    "",
		"home-draft-120":    OpenCodeDraftWhy,
		"status-dialog-120": OpenCodeDialogWhy,
	} {
		if got := openCodeStopWords(openCodeQuitReady(realOpenCode(t, name))); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
