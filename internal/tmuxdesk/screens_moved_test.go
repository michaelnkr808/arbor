package tmuxdesk

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func sixtyPanes() []CodexPane {
	panes := screenPanes("", 60)
	kinds := programs.All()
	for i := range panes {
		panes[i].Program, panes[i].Active = kinds[i%len(kinds)].Program, 1700000000
	}
	return panes
}

func TestAnIdleAgentWhoseWindowChangedIsReadFirst(t *testing.T) {
	r := newScreenRig(t)
	panes := sixtyPanes()
	for i := range panes {
		state := "idle"
		if i < 20 {
			state = "working"
		}
		r.show(t, i+1, state)
	}
	r.d.ScreenTime = time.Minute
	r.readResting(t, panes)
	r.readResting(t, panes)
	r.d.ScreenTime = time.Nanosecond
	for i := 20; i < 60; i++ {
		r.show(t, i+1, "working")
		panes[i].Active = time.Now().Unix() + 1
		if asked := r.readResting(t, panes); !slices.Equal(asked, []string{panes[i].PaneID}) {
			t.Errorf("%s of %s began to work, and the next poll read %v", panes[i].PaneID, panes[i].Program, asked)
		}
		r.readResting(t, panes)
	}
}

func TestIdleScreensThatKeepMovingDoNotHoldUpTheOthers(t *testing.T) {
	r := newScreenRig(t)
	panes := sixtyPanes()
	for i := range panes {
		state := "idle"
		if i < 20 {
			state = "working"
		}
		r.show(t, i+1, state)
	}
	r.d.ScreenTime = time.Minute
	r.readResting(t, panes)
	r.readResting(t, panes)
	r.d.ScreenTime = time.Nanosecond
	read := map[string]int{}
	for range 200 {
		for i := 20; i < 60; i++ {
			panes[i].Active = time.Now().Unix() + 1
		}
		for _, p := range r.readResting(t, panes) {
			read[p]++
		}
	}
	for _, p := range panes {
		if read[p.PaneID] < 2 {
			t.Errorf("%s read %d times in 200 single reads", p.PaneID, read[p.PaneID])
		}
	}
}

func TestThePaneListSaysWhenAWindowLastChanged(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, "s1\t%7\tcodex\t/w\t1700000000 1700000050\tcodex\n"))
	got, err := d.CodexPanes(context.Background())
	if err != nil || len(got) != 1 || got[0].Active != 1700000050 || !got[0].Created.Equal(time.Unix(1700000000, 0)) {
		t.Errorf("panes %+v, %v", got, err)
	}
}
