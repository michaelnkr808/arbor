package agentops

import "testing"

func TestAWaitKeepsItsCountThroughOneMissedPollAndStartsOverAfterTheListingIsGone(t *testing.T) {
	for _, missed := range []int{1, unprovenWaitPolls} {
		st, h := wrappedRig(t)
		alive(h, 900)
		worktreeStartRecord(t, h, "cgone", "%1", 900)
		h.asked = map[int]bool{900: true}
		e := unprovenListing("cgone")
		polled(h, e)
		syncTimes(st, unprovenWaitPolls)
		polled(h)
		syncTimes(st, missed)
		polled(h, e)
		syncTimes(st, 1)
		want := 2
		if missed >= unprovenWaitPolls {
			want = 1
		}
		if nodes := agentNodes(h); len(nodes) != want {
			t.Errorf("listing gone for %d polls: %d records on the first poll it is back, want %d", missed, len(nodes), want)
		}
	}
}
