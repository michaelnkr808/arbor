package outsidecheck

import "testing"

func TestTheDefaultConfigHasTheAutoReviewOff(t *testing.T) {
	if (&Env{}).cfg().AutoReview {
		t.Error("an Env with no Config has the automatic review on")
	}
}
