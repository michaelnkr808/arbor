package pipeline

import (
	"math"
	"testing"
	"time"
)

func TestALightGlidesFromCellToCell(t *testing.T) {
	const cells = 20
	for _, kind := range []LightKind{LightWork, LightPass, LightNeed} {
		var last [cells]float64
		for i := range 2001 {
			at := float64(i) / 2000
			head := Head(at, cells)
			if away := math.Abs(head - (at*cells - 0.5)); away > 1.0/cellSteps {
				t.Fatalf("kind %d at %.4f: the light is %.3f cells from its place", kind, at, away)
			}
			var now [cells]float64
			for c := range now {
				now[c] = Glow(kind, head, c, cells, 3)
				if now[c] < 0 || now[c] > 1 {
					t.Fatalf("kind %d at %.4f: cell %d glows %.3f", kind, at, c, now[c])
				}
				if jump := math.Abs(now[c] - last[c]); i > 0 && jump > 0.2 {
					t.Fatalf("kind %d at %.4f: cell %d jumps by %.3f", kind, at, c, jump)
				}
			}
			last = now
		}
	}
}

func TestHalfWayBetweenTwoCellsBothGlowTheSame(t *testing.T) {
	a, b := Glow(LightWork, 9.5, 9, 20, 3), Glow(LightWork, 9.5, 10, 20, 3)
	if a != b || a <= Glow(LightWork, 9.5, 8, 20, 3) {
		t.Errorf("the two cells glow %.3f and %.3f", a, b)
	}
}

func TestALightKeepsItsTime(t *testing.T) {
	for _, cells := range []int{1, 7, 40} {
		for i := range 100 {
			at := (float64(i) + 0.5) / 100
			if got, want := int(Head(at, cells)+0.5), int(at*float64(cells)); got < want || got > want+1 {
				t.Errorf("%d cells at %.3f: in cell %d, want %d", cells, at, got, want)
			}
		}
	}
	if WorkLap != 6*time.Second || passHop != 900*time.Millisecond || passLeast != 1400*time.Millisecond || needFor != 2200*time.Millisecond {
		t.Error("a light takes another time")
	}
}

func TestThePaceDropsWhenAFrameTakesLongAndComesBack(t *testing.T) {
	every := 33 * time.Millisecond
	if got := Pace(every, time.Millisecond); got != every {
		t.Errorf("a quick frame waits %v", got)
	}
	var usual time.Duration
	for range 20 {
		usual = Usual(usual, 40*time.Millisecond)
	}
	if got := Pace(every, usual); got < 150*time.Millisecond {
		t.Errorf("frames of 40 ms come every %v", got)
	}
	for range 20 {
		usual = Usual(usual, time.Millisecond)
	}
	if got := Pace(every, usual); got != every {
		t.Errorf("the pace stays at %v after the slow frames", got)
	}
	if got := Pace(every, Usual(0, time.Minute)); got > 150*time.Millisecond {
		t.Errorf("one stall makes the next frame wait %v", got)
	}
	if got := Pace(every, time.Minute); got != PaceLeast {
		t.Errorf("the slowest pace is %v, want %v", got, PaceLeast)
	}
}
