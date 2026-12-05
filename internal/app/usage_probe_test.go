package app

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestUsageProbeWithNoFigureOrAnErrorSaysSo(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	e.m.handleUsageProbe(usageProbeMsg{})
	if e.m.notice != "Claude sent no usage figure this time" {
		t.Errorf("notice = %q", e.m.notice)
	}
	e.m.handleUsageProbe(usageProbeMsg{err: context.DeadlineExceeded})
	if e.m.notice == "" {
		t.Error("no notice for an error")
	}
}
