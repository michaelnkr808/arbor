//go:build !live

package agentsview

import (
	"os"
	"testing"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

func TestMain(m *testing.M) {
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	code := m.Run()
	unhide()
	os.Exit(code)
}
