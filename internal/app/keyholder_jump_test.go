package app

import (
	"slices"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestJumpsGoRoundAWaitingAgentAndTwoRequests(t *testing.T) {
	sc := requestScene(t)
	m := sc.m
	first, second := askFor(t, sc, "lit", m.oneNow()), askFor(t, sc, "lit-two", m.oneNow().Add(time.Second))
	refreshRequests(m)
	if agents, requests := len(m.agents.NextUpRows()), len(m.inbox.Requests); agents != 1 || requests != 2 {
		t.Fatalf("%d agents and %d requests wait, want 1 and 2", agents, requests)
	}
	agent := m.agents.NextUpRows()[0].Key
	var at []string
	for range 6 {
		if err := workspace.RequestNext(m.ws.Home(), time.Now()); err != nil {
			t.Fatal(err)
		}
		m.Update(waitTickMsg{})
		m.View()
		spot := ""
		if it, ok := m.inbox.Selected(m.inboxItems()); m.inbox.Open && ok {
			spot = it.ID
			if it.RowKey != "" {
				spot = it.RowKey
			}
		} else if row, ok := m.agents.CursorRow(); ok {
			spot = row.Key
		}
		at = append(at, spot)
	}
	for _, want := range []string{agent, "request:" + first.ID, "request:" + second.ID} {
		if !slices.Contains(at[:3], want) {
			t.Errorf("three jumps never reach %s: %v", want, at)
		}
	}
	if !slices.Equal(at[:3], at[3:]) {
		t.Errorf("the second round differs from the first: %v", at)
	}
}
