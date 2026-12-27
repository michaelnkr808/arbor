package agentsview

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAMessageReachesAnAgentStartedAgainByHandOnceItsRecordsProcessIsGone(t *testing.T) {
	eachRecordBelowAShell(t, func(t *testing.T, r *mailRig, _ *int) {
		table := map[int]int{4242: 100, 100: 1}
		r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) { return table, nil }
		r.mail(t, "lead", "run the tests", "%7", 100, r.now.Add(-time.Minute))
		r.pollsAnew(t, 2)
		r.arrivedOnce(t)
	})
}

func TestAMessageWaitsWhilePsFailsAndArrivesOnceItAnswers(t *testing.T) {
	eachRecordBelowAShell(t, func(t *testing.T, r *mailRig, front *int) {
		*front = belowShellPID
		r.mail(t, "lead", "run the tests", "%7", 100, r.now.Add(-time.Minute))
		r.s.desk.ReadStart = func(int) (string, error) { return "", errors.New("ps timed out") }
		r.node.Process.PaneStart = "Tue Dec 1 10:00:00 2020"
		r.pollsAnew(t, 4)
		if r.pasted() != 0 || len(r.mailFile(t))+len(r.heldFile(t)) != 1 {
			t.Fatalf("pasted %d times, mail %+v, held %+v", r.pasted(), r.mailFile(t), r.heldFile(t))
		}
		r.s.desk.ReadStart = func(int) (string, error) { return r.node.Process.PaneStart, nil }
		r.pollsAnew(t, 3)
		r.arrivedOnce(t)
	})
}
