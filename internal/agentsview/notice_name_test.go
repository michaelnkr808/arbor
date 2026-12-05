package agentsview

import (
	"strings"
	"testing"
)

// The start notice names the agent whole: the bottom line wraps, so the name
// is not cut at 14 characters.
func TestStartedNoticeKeepsTheWholeName(t *testing.T) {
	name := "add-a-file-child-txt-containing-hello-all"
	if got := StartedNotice(AgentStartedMsg{Name: name}); !strings.Contains(got, name) || strings.Contains(got, "…") {
		t.Errorf("got %q", got)
	}
}
