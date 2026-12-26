package main

import (
	"strings"
	"testing"
)

func TestSendSaysThatALostMessageIsReported(t *testing.T) {
	e := sendEnv(t)
	e.sessions["boss"] = true
	code, out, errOut := e.send("%3", "", "boss", "the tests pass")
	if code != 0 || !strings.Contains(out, "is dropped, and Arbor tells you if you still run") {
		t.Errorf("code %d out %q err %q", code, out, errOut)
	}
}
