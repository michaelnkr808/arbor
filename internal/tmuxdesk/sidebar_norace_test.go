//go:build !race

package tmuxdesk

import (
	"os"
	"testing"
)

// Without the race detector the test program itself is a fast enough fake
// tmux (see sidebar_race_test.go for the other case).
func fakeTmuxBinary(t *testing.T) string {
	t.Helper()
	return os.Args[0]
}
