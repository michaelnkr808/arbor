package programs

import (
	"strings"
	"testing"
)

func TestAProgramIsKnownByItsOwnNameOrBehindItsWrapper(t *testing.T) {
	for _, c := range []struct {
		id            string
		argv          string
		runs, wrapped bool
	}{
		{IDCodex, "node /opt/homebrew/bin/codex", true, true},
		{IDCodex, "/x/vendor/aarch64-apple-darwin/bin/codex", true, false},
		{IDCodex, "/x/bin/codex app-server --listen unix://", false, false},
		{IDCodex, "node /opt/homebrew/bin/codex exec hi", false, true},
		{IDCodex, "-zsh", false, false},
		{IDCodex, "/bin/zsh -c codex", false, false},
		{IDCodex, "vim codex", false, false},
		{IDOpenCode, "/opt/homebrew/bin/opencode --standalone", true, false},
		{IDOpenCode, "/opt/homebrew/bin/opencode serve --stdio --port 0", false, false},
		{IDAntigravity, "/bin/bash /opt/homebrew/bin/agy", true, true},
		{IDAntigravity, "/opt/homebrew/Caskroom/antigravity-cli/1/antigravity --model m", true, false},
		{IDGrok, "grok", true, false},
		{IDMuse, "muse", true, false},
		{IDMuse, "grok", false, false},
	} {
		runs, wrapped := ByID(c.id).RunBy(strings.Fields(c.argv))
		if runs != c.runs || wrapped != c.wrapped {
			t.Errorf("%s %q: runs %v wrapped %v", c.id, c.argv, runs, wrapped)
		}
	}
}
