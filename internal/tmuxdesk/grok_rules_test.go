package tmuxdesk

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestAGrokBuildIdentityGoesInWithItsOwnRulesFlagNeverAsAFirstMessage(t *testing.T) {
	const id = "6f1e2d3c-1111-4abc-8def-0123456789ab"
	d, log, stand := grokDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir(), SessionID: id, Args: []string{"you are the tester"}}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	at := slices.Index(args, "--rules=you are the tester")
	if at < 0 || slices.Index(args, stand) > at || slices.Contains(args, "--rules") {
		t.Fatalf("args %q", args)
	}
	if after := args[slices.Index(args, stand)+1:]; slices.Contains(after, "--") || slices.Contains(args, "--system-prompt-file") || slices.Contains(args, "--system-prompt") || slices.Contains(args, "--system-prompt-override") {
		t.Errorf("the identity went in some other way: %q", args)
	}
	d, log, _ = grokDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir(), SessionID: id}); err != nil {
		t.Fatal(err)
	}
	if args := newSession(t, log); slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--rules") }) {
		t.Errorf("a start without an identity got rules: %q", args)
	}
}

func TestAResumedGrokBuildSessionIsGivenNoIdentityAgain(t *testing.T) {
	d, log, _ := grokDesk(t)
	_, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir(), Resume: "6f1e2d3c-1111-4abc-8def-0123456789ab", Args: []string{"you are the tester"}})
	if err == nil || err.Error() != "a resumed Grok Build session keeps what it was started with, so it is given no identity prompt again" {
		t.Errorf("err %v", err)
	}
	if got := calls(t, log); len(got) != 0 {
		t.Errorf("reached tmux: %q", got)
	}
}

func TestAGrokBuildIdentityThatStartsWithADashStaysOneWordWithItsFlag(t *testing.T) {
	const prompt = "- You review code.\n- You never push."
	d, log, stand := grokDesk(t)
	if _, err := d.Start(context.Background(), StartOptions{Program: "grok", Name: "gk", Dir: t.TempDir(), SessionID: "6f1e2d3c-1111-4abc-8def-0123456789ab", Args: []string{prompt}}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	after := args[slices.Index(args, stand)+1:]
	var rules []string
	for i, a := range after {
		if strings.HasPrefix(a, "--rules") {
			rules = append(rules, a)
			if a == "--rules" || (i+1 < len(after) && strings.HasPrefix(after[i+1], "- ")) {
				t.Errorf("the identity is a word of its own after --rules: %q", after)
			}
		}
		if strings.HasPrefix(a, "- ") {
			t.Errorf("a markdown list item is a word of its own: %q", after)
		}
	}
	if len(rules) != 1 || strings.ReplaceAll(rules[0], "\x1e", "\n") != "--rules=- You review code.\n- You never push." {
		t.Errorf("rules %q", rules)
	}
}
