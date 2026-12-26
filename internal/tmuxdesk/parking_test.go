package tmuxdesk

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeParking struct {
	name  string
	end   error
	ended []int
}

func (p *fakeParking) Parked(int) (string, bool) { return p.name, p.name != "" }

func (p *fakeParking) End(_ context.Context, pid int) error {
	p.ended = append(p.ended, pid)
	return p.end
}

func TestAStopEndsTheBackgroundSessionFirstOrTouchesNothing(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "kid", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	refused := errors.New("claude stop did not end it")
	p := &fakeParking{name: "kid", end: refused}
	d.Parking = p
	if _, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID+1); err == nil || len(p.ended) != 0 {
		t.Fatalf("a pane that isn't the recorded one: err %v, ended %v", err, p.ended)
	}
	if _, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID); !errors.Is(err, refused) || !hasSessionNamed(run, "kid") {
		t.Fatalf("a refused stop: err %v, session still there %v", err, hasSessionNamed(run, "kid"))
	}
	p.end = nil
	if out, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID); err != nil || out != Stopped || hasSessionNamed(run, "kid") {
		t.Fatalf("stop = %v, %v", out, err)
	}
	if len(p.ended) != 2 || p.ended[1] != st.PID {
		t.Errorf("ended for %v, want the pane's process %d", p.ended, st.PID)
	}
}

func TestAPaneIsTypedIntoOnlyWhenItShowsTheConversation(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	pane := strings.TrimSpace(run("list-panes", "-t", "=keeper:", "-F", "#{pane_id}"))
	d.Parking = &fakeParking{name: "long-experiment"}
	for title, want := range map[string]error{
		"claude agents":                    ErrAgentView,
		"2 awaiting input · claude agents": ErrAgentView,
		"✳ long-experiment":                nil,
		"long-experiment":                  nil,
		"✳ long-experiment-2":              ErrOtherOnPane,
		"zsh":                              ErrOtherOnPane,
	} {
		run("select-pane", "-t", pane, "-T", title)
		if err := d.ShowsConversation(ctx, Target{PaneID: pane, PID: 7}); !errors.Is(err, want) || want == nil && err != nil {
			t.Errorf("title %q: %v, want %v", title, err, want)
		}
	}
	d.Parking = &fakeParking{}
	if err := d.ShowsConversation(ctx, Target{PaneID: pane, PID: 7}); err != nil {
		t.Errorf("an agent that was not moved: %v", err)
	}
}

func TestTheInputBoxNamesTheConversationItIsFor(t *testing.T) {
	box := func(label string) string {
		return "⏺ done\n\n──────────────── " + label + " ─\n❯ \n─────────────────────────────\n  ? for shortcuts\n"
	}
	for _, tc := range []struct {
		screen, name string
		want         bool
	}{
		{box("long-experiment"), "long-experiment", true},
		{box("long-expe…"), "long-experiment", true},
		{box("long…"), "long-experiment", false},
		{box("another"), "long-experiment", false},
		{box(""), "long-experiment", false},
		{box(""), "", false},
	} {
		if got := boxNames(tc.screen, tc.name); got != tc.want {
			t.Errorf("%q in %q = %v", tc.name, tc.screen, got)
		}
	}
}

func TestTheBackgroundServiceIsToldFromACommand(t *testing.T) {
	for line, want := range map[string]bool{
		"/opt/bin/claude daemon run --origin transient": true,
		"node /x/cli.js daemon run":                     true,
		"/bin/zsh -c claude daemon run":                 false,
		"claude --resume x daemon":                      false,
		"otherd daemon run":                             false,
	} {
		if IsClaudeDaemon(line) != want {
			t.Errorf("IsClaudeDaemon(%q) = %v", line, !want)
		}
	}
}
