package app

import (
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestTheRatesOfTheLights(t *testing.T) {
	for _, c := range []struct {
		pass, work, fades, glide, far bool
		every                         time.Duration
		want                          bool
	}{
		{pass: true, work: true, fades: true, glide: true, every: time.Second / 30, want: true},
		{work: true, glide: true, every: time.Second / 20, want: true},
		{work: true, fades: true, glide: true, every: time.Second / 20, want: true},
		{fades: true, glide: true, every: fadeEvery, want: true},
		{pass: true, glide: true, far: true, every: time.Second / 15, want: true},
		{work: true, glide: true, far: true, every: time.Second / 10, want: true},
		{pass: true, every: 125 * time.Millisecond, want: true},
		{work: true, every: 250 * time.Millisecond, want: true},
		{glide: true},
	} {
		every, want := lightsRate(c.pass, c.work, c.fades, c.glide, c.far)
		if want != c.want || want && every.Round(time.Millisecond) != c.every.Round(time.Millisecond) {
			t.Errorf("%+v: every %v, %v", c, every, want)
		}
	}
}

func TestAFrameThatWouldLookTheSameIsNotDrawn(t *testing.T) {
	m := lightPage(t).m
	now := m.oneNow()
	m.one.now = func() time.Time { return now }
	m.Update(struct{}{})
	m.View()
	lightTick(m)
	draws := m.frameDraws
	if !lightTick(m) {
		t.Fatal("the clock stopped")
	}
	if m.frameDraws != draws {
		t.Error("the same picture was drawn again")
	}
	now = now.Add(time.Second)
	if !lightTick(m) || m.frameDraws != draws+1 {
		t.Errorf("a second later %d frames were drawn, want 1", m.frameDraws-draws)
	}
}

func TestAPassMovesOnEveryFrameAndDrawsWhatAFullFrameDoes(t *testing.T) {
	m, send := passScene(t)
	now := m.oneNow().Add(-10 * time.Minute)
	m.one.now = func() time.Time { return now }
	m.pipe.lights = lightsState{}
	m.Update(struct{}{})
	now = now.Add(10 * time.Minute)
	send()
	m.Update(struct{}{})
	m.View()
	if !m.pipe.lights.motion.Running(now) {
		t.Fatal("no pass runs")
	}
	seen := map[string]bool{}
	for range 30 {
		now = now.Add(lightEvery)
		if !lightTick(m) {
			t.Fatal("the clock stopped")
		}
		quick := m.frame
		seen[quick] = true
		m.frameFresh, m.frameReuse = false, false
		if full := m.View(); full != quick {
			t.Fatal("a light's frame differs from a full one")
		}
	}
	if len(seen) < 25 {
		t.Errorf("%d pictures in 30 frames of a pass", len(seen))
	}
}

func TestWithoutShadesTheClockKeepsItsOldRate(t *testing.T) {
	m := lightPage(t).m
	if every, want := m.lightsWant(); !want || every >= stepEvery {
		t.Errorf("with shades: every %v, %v", every, want)
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	if every, want := m.lightsWant(); !want || every != crawlEvery {
		t.Errorf("a plain terminal: every %v, %v", every, want)
	}
}
