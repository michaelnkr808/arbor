package app

import (
	"os"
	"regexp"

	tea "github.com/charmbracelet/bubbletea"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

func TestPipelineEBeforeTheFlowReadDrawsNoStepForPullRequests(t *testing.T) {
	m := pipeScene(t).m
	if m.inbox.PRs.Flow {
		t.Fatal("the scene already has the page's own read")
	}
	press(m, "e")
	entries, err := os.ReadDir(m.ws.ExportsDir())
	if err != nil {
		t.Fatalf("no picture: %v (notice %q)", err, m.notice)
	}
	var text string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".txt") {
			b, _ := os.ReadFile(filepath.Join(m.ws.ExportsDir(), e.Name()))
			text = string(b)
		}
	}
	if !strings.Contains(text, pipeline.TrackNotRead) {
		t.Errorf("the picture does not say the steps are not read yet:\n%s", text)
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "#9 the inbox") && strings.Contains(line, "◉") {
			t.Errorf("a pull request is drawn on a step before its steps were read: %q", line)
		}
	}
	if !strings.Contains(m.notice, "exports/") {
		t.Errorf("the bottom line does not say the picture holds every project: %q", m.notice)
	}
}

func TestPipelineHintShowsThePictureKey(t *testing.T) {
	m := pipeScene(t).m
	for _, w := range []int{80, 160} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		lines := strings.Split(oneScreenText(m), "\n")
		if last := lines[len(lines)-1]; !strings.Contains(last, "e save picture") {
			t.Errorf("%d columns: the bottom line is %q", w, last)
		}
	}
}

func TestPipelineShareWarningSurvivesANarrowWindow(t *testing.T) {
	m := pipeScene(t).m
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	press(m, "e")
	if !regexp.MustCompile("^[^/]*look before").MatchString(m.notice) {
		t.Errorf("the warning comes after the path: %q", m.notice)
	}
	if s := oneScreenText(m); !strings.Contains(s, "look before") {
		t.Errorf("a 60-column window loses the warning:\n%s", s)
	}
	m.inbox.PRs.PRs = nil
	press(m, "e")
	if strings.Contains(m.notice, "titles") {
		t.Errorf("a picture with no pull request warns about titles: %q", m.notice)
	}
}
