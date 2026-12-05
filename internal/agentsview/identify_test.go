package agentsview

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Right after a start ps may not answer yet: the Identifier asks again a few
// times, well under a second in all (agent-tracking.md, "Records are whole when written"), and leaves "" for the
// next poll when ps still can't say (the record is written identity
// unknown; tracking rule row 6b reads it later).
func TestTheIdentifierAsksPsAgainBeforeGivingUp(t *testing.T) {
	s, _, _, _ := newState(t)
	was := identifyPause
	identifyPause = time.Millisecond
	t.Cleanup(func() { identifyPause = was })
	calls := 0
	s.SetOutsideOps("", func(pid int) (string, error) {
		calls++
		if calls < 3 {
			return "", errors.New("ps gave nothing")
		}
		return "S42", nil
	}, nil)
	if start, _ := s.Identifier()(context.Background(), 42); start != "S42" || calls != 3 {
		t.Errorf("start %q after %d asks, want S42 on the third", start, calls)
	}
	calls = 0
	s.SetOutsideOps("", func(int) (string, error) { calls++; return "", errors.New("ps gave nothing") }, nil)
	began := time.Now()
	if start, _ := s.Identifier()(context.Background(), 42); start != "" || calls != identifyTries {
		t.Errorf("start %q after %d asks, want \"\" after %d", start, calls, identifyTries)
	}
	if identifyTries*int(was) >= int(time.Second) {
		t.Errorf("the tries take %v in all, not well under a second", time.Duration(identifyTries)*was)
	}
	if time.Since(began) > time.Second {
		t.Error("giving up took a second or more")
	}
}
