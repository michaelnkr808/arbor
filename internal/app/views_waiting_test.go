package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestShutdownReleasesTheProjectLock(t *testing.T) {
	env := newProjectEnv(t)
	env.m.Shutdown()
	lock, err := workspace.Open(env.ws.Home()).LockProject(env.a.ID, 0)
	if err != nil {
		t.Fatalf("Shutdown should release the lock: %v", err)
	}
	lock.Release()
}
