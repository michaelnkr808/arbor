package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestFirstOfferAnswerIsKept(t *testing.T) {
	w := newOfferWorld(t)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	if err := saveOfferAnswer(w.home, true, at); err != nil {
		t.Fatal(err)
	}
	if err := saveOfferAnswer(w.home, false, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if answer, ok := w.remembered(t); !ok || answer != "yes" {
		t.Errorf("remembered %q (%v), want the first answer, yes", answer, ok)
	}
	if left, _ := filepath.Glob(filepath.Join(w.home, "setup-offer-*.tmp")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
