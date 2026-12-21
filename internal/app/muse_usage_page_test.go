package app

import (
	"strings"
	"testing"
)

func TestTheUsagePageSaysWhyMuseCodeIsNotShown(t *testing.T) {
	e := startedProgramEnv(t, museStarted)
	got := e.m.oneUsageDetails(80)
	if !strings.Contains(got, " Muse Code") || !strings.Contains(got, "not shown: Arbor shows no usage for Muse Code") || !strings.Contains(got, "Meta account") {
		t.Errorf("usage page:\n%s", got)
	}
	m := oneSceneKeys(t, 120, 30).m
	withUsage(m)
	if got := m.oneUsageDetails(80); strings.Contains(got, "Muse Code") {
		t.Errorf("Muse Code shown with no Muse Code agent:\n%s", got)
	}
}
