package main

import (
	"os"
	"testing"
)

// TestMain points the temp folder at a throwaway one. Opening a project makes
// a socket, and for a long Arbor home path it goes in the temp folder (see
// bridge.SocketPath); the tests must not leave those files in the real one.
func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "arbtest")
	if err != nil {
		panic(err)
	}
	os.Setenv("TMPDIR", tmp)
	code := m.Run()
	os.RemoveAll(tmp)
	os.Exit(code)
}
