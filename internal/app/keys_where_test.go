package app

import (
	"context"
	"strings"
	"testing"
)

type keysSide struct {
	*recordingSide
	onArbor bool
}

func (k *keysSide) ArborHasKeys(context.Context) (bool, error) { return k.onArbor, nil }

func TestTheFooterDropsBackToTheListOnceTheKeysAreBack(t *testing.T) {
	g := showOneBeside(t)
	m := g.m
	side := &keysSide{recordingSide: g.side}
	m.agents.UseLiveSidebar(side)
	if !strings.HasSuffix(m.notice, listBackSuffix) {
		t.Fatalf("after the show the footer says %q; want the way back to the list", m.notice)
	}
	look := func() {
		m.one.keysWatch.pending = false
		cmd := m.keysWatchKick()
		if cmd == nil {
			t.Fatalf("nothing looks where the keys are while the footer says %q", m.notice)
		}
		m.Update(cmd())
		m.View()
	}
	look()
	if !strings.HasSuffix(m.notice, listBackSuffix) {
		t.Errorf("the keys are still in the agent, but the footer says %q", m.notice)
	}
	side.onArbor = true
	look()
	if strings.HasSuffix(m.notice, listBackSuffix) || strings.Contains(oneScreenText(m), listBackSuffix) {
		t.Errorf("the tmux pane key took the keys back to the list, but the footer still says %q", m.notice)
	}
}
