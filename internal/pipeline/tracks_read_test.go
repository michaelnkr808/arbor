package pipeline

import (
	"strings"
	"testing"
)

func TestTracksBeforeTheFlowReadDrawNoStepForPullRequests(t *testing.T) {
	f := tracksFacts()
	f.FlowRead = false
	f.Merged = nil
	for i := range f.PRs {
		f.PRs[i].Pull = nil
	}
	tr := tracksOf(f)
	p := tr.Projects[0]
	if !strings.Contains(p.Note, "not read yet") || strings.Contains(p.Note, "GitHub read 2m ago") && !strings.Contains(p.Note, "not read yet") {
		t.Errorf("the project line says %q", p.Note)
	}
	for _, r := range p.Rows {
		pr := strings.HasPrefix(r.Name, "#")
		for i, on := range r.At {
			if on && pr {
				t.Errorf("%q is drawn on %s before its steps were read", r.Name, TrackSteps[i])
			}
		}
		if r.Name == "search" && !r.At[0] {
			t.Errorf("an agent's branch with no pull request lost its working dot")
		}
	}
	text := TracksText(tr)
	if !strings.Contains(text, "not read yet") {
		t.Errorf("the text does not say the steps are not read:\n%s", text)
	}
}

func TestTracksSayWhenGitHubCouldNotBeReached(t *testing.T) {
	f := tracksFacts()
	f.GH = GH{Status: GHUnreachable, ReadAt: at(101), GoodAt: at(95)}
	tr := tracksOf(f)
	if !strings.Contains(tr.Projects[0].Note, "could not reach GitHub") {
		t.Errorf("the project line says %q", tr.Projects[0].Note)
	}
}

func TestTracksLegendGlyphsAreTrue(t *testing.T) {
	text := TracksText(tracksOf(tracksFacts()))
	legend := strings.Join(TrackLegend, "\n")
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, "◉") || strings.Contains(line, "the step it is in") {
			continue
		}
		track := line[strings.Index(line, "◉")-0:]
		if strings.Contains(strings.SplitN(track, "  ", 2)[0], "○") && strings.Contains(legend, "○ idle") {
			t.Errorf("a step a piece of work is not in is drawn ○, which the legend calls idle: %q", line)
		}
	}
	if !strings.Contains(legend, "a step it is not in") {
		t.Errorf("the legend does not say what an empty step looks like: %q", legend)
	}
}

func TestTracksMergedRowsCarryNoRounds(t *testing.T) {
	tr := tracksOf(tracksFacts())
	for _, r := range tr.Projects[0].Rows {
		if r.Name == "#11 show the opening hours" && (r.Counts != "" || strings.Contains(r.Tail(), "R0")) {
			t.Errorf("a merged row says %q", r.Tail())
		}
	}
	if !tr.Titles {
		t.Error("the tracks do not know they hold pull request titles")
	}
	f := tracksFacts()
	f.PRs, f.Merged = nil, nil
	if tracksOf(f).Titles {
		t.Error("tracks with no pull request say they hold titles")
	}
}

func TestTracksSVGKeepsTheLegendGaps(t *testing.T) {
	svg := string(TracksSVG(tracksOf(tracksFacts())))
	if strings.Contains(svg, "a guess   age") || !strings.Contains(svg, "a guess \u00a0\u00a0age") {
		t.Errorf("the legend's gaps would collapse in a browser:\n%s", svg)
	}
}
