//go:build !live

package app

import "github.com/michaelnkr808/arbor/internal/testkit"

func hideRealPrograms() func() {
	return testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
}
