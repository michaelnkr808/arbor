package workspace

import (
	"strings"
	"testing"
	"time"
)

func TestDecisionsReadIsOncePerProjectPerDayAndCountsAgainstTheCap(t *testing.T) {
	home := t.TempDir()
	a, b := Open(home), Open(home)
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.Local)
	if got, err := a.TakeDecisionsRead("p1", now, 2); err != nil || got != ReadTaken {
		t.Fatalf("%v %v", got, err)
	}
	if got, _ := b.TakeDecisionsRead("p1", now.Add(time.Hour), 2); got != ReadAlready {
		t.Errorf("a second window read the same project: %v", got)
	}
	if !b.DecisionsReadToday("p1", now) || b.DecisionsReadToday("p2", now) {
		t.Error("the day's reads are wrong")
	}
	if got, _ := b.TakeDecisionsRead("p2", now, 2); got != ReadTaken {
		t.Errorf("another project: %v", got)
	}
	if got, _ := a.TakeDecisionsRead("p3", now, 2); got != ReadCapped {
		t.Errorf("past the cap: %v", got)
	}
	if a.OutsideUsed(now) != 2 {
		t.Errorf("used %d", a.OutsideUsed(now))
	}
	next := now.Add(24 * time.Hour)
	if got, _ := a.TakeDecisionsRead("p1", next, 2); got != ReadTaken {
		t.Errorf("the next day: %v", got)
	}
}

func TestCodexReadsKeepABoundedAnswerAndNoneReplacesIt(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Now()
	if err := w.SaveCodexRead("p1", CodexRead{At: now, Lead: "boss", Count: 2, Answer: strings.Repeat("x", MaxCodexAnswer*2)}); err != nil {
		t.Fatal(err)
	}
	all, err := w.CodexReads()
	if err != nil || len(all["p1"].Answer) != MaxCodexAnswer || all["p1"].Count != 2 {
		t.Fatalf("%d %v", len(all["p1"].Answer), err)
	}
	if err := w.SaveCodexRead("p1", CodexRead{At: now.Add(time.Hour), Lead: "boss"}); err != nil {
		t.Fatal(err)
	}
	all, _ = w.CodexReads()
	if all["p1"].Count != 0 || all["p1"].Answer != "" {
		t.Errorf("NONE kept the old answer: %+v", all["p1"])
	}
}

func TestOutsideReviewClaimIsBounded(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Now()
	for i := range maxOutsideReviewed + 20 {
		if ok, err := w.ClaimOutsideReview("k"+string(rune('a'+i%26))+strings.Repeat("z", i), now.Add(time.Duration(i)*time.Second)); err != nil || !ok {
			t.Fatalf("%d %v %v", i, ok, err)
		}
	}
	f := w.readOutside(now)
	if len(f.Reviewed) != maxOutsideReviewed {
		t.Errorf("%d claims kept", len(f.Reviewed))
	}
}
