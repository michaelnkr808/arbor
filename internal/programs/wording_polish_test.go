package programs

import "testing"

func TestMuseUsageReasonIsOnePlainLine(t *testing.T) {
	if why := ByID(IDMuse).Rule(Usage).Reason; len(why) > 70 {
		t.Errorf("%d characters: %q", len(why), why)
	}
}
