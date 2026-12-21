package main

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestEachReplyCarriesItsOwnMessageIDSoTheNewestIsRead(t *testing.T) {
	a := &agent{home: t.TempDir(), cwd: "/work/demo", sessionID: "sess-1", started: time.Now()}
	for _, reply := range []string{"first reply", "second reply", "third reply"} {
		a.write("user", "question")
		a.write("assistant", reply)
	}
	got, ok := tokens.LastClaudeText(a.transcript(a.sessionID))
	if !ok || got != "third reply" {
		t.Fatalf("LastClaudeText = %q, %v; want the third reply", got, ok)
	}
}
