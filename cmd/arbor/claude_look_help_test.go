package main

import (
	"testing"
	"time"
)

func newProcess() { agentPrograms = agentFinder{} }

func muchLater() { agentPrograms.asked.At = time.Now().Add(-time.Hour) }

func lookingOps(ops requestOps) requestOps {
	ops.Unseen = lookForUnseen(ops.Home)
	return ops
}

func setKnown(t *testing.T, folders ...string) {
	t.Helper()
	old := knownFolders
	knownFolders = func() []string { return folders }
	t.Cleanup(func() { knownFolders = old; newProcess() })
	newProcess()
}

func nothingKnown(t *testing.T) { t.Helper(); setKnown(t) }
