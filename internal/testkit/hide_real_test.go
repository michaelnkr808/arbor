package testkit

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	unhide := HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	code := m.Run()
	unhide()
	os.Exit(code)
}
