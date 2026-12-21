package agentsview

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// A lead's first message after its close goes after its identity's prompt in
// one first message, whole: a prompt too long for both is cut instead.
func TestWithGreetingKeepsTheGreetingWhole(t *testing.T) {
	greet := "You were closed by Arbor. Read your brief."
	if got, cut := withGreeting("", greet); got != greet || cut {
		t.Errorf("alone: %q %v", got, cut)
	}
	if got, cut := withGreeting("You are the lead.", greet); got != "You are the lead. "+greet || cut {
		t.Errorf("short prompt: %q %v", got, cut)
	}
	long := strings.Repeat("é", tmuxdesk.MaxSendBytes)
	got, cut := withGreeting(long, greet)
	if !cut || !strings.HasSuffix(got, " "+greet) || len(got) > tmuxdesk.MaxSendBytes || !utf8.ValidString(got) {
		t.Errorf("long prompt: %d bytes, cut %v, valid %v", len(got), cut, utf8.ValidString(got))
	}
}
