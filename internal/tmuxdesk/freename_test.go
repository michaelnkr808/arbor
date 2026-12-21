package tmuxdesk

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type freeNameCase struct {
	tmux, ask, series, want string
	taken                   []string
}

func runFreeNameCases(t *testing.T, cases []freeNameCase) {
	t.Helper()
	for _, c := range cases {
		d, _ := fakeDesk(t, false)
		t.Setenv("FAKE_TMUX_SESSIONS", c.tmux)
		taken := func(n string) bool { return slices.Contains(c.taken, n) }
		got, err := d.freeName(context.Background(), c.ask, taken, c.series)
		if err != nil || got != c.want {
			t.Errorf("tmux %q taken %v asked %q series %q: got %q %v, want %q", c.tmux, c.taken, c.ask, c.series, got, err, c.want)
		}
	}
}

func TestFreeNameContinuesTheSeriesTheStartNumbered(t *testing.T) {
	runFreeNameCases(t, []freeNameCase{
		{tmux: "exp exp-2", ask: "exp-2", series: "exp", want: "exp-3"},
		{tmux: "exp exp-2 exp-3", ask: "exp-2", series: "exp", want: "exp-4"},
		{tmux: "exp exp-2 exp-3", ask: "exp-3", series: "exp", want: "exp-4"},
		{tmux: "exp exp-2 exp-4", ask: "exp-2", series: "exp", want: "exp-3"},
		{tmux: "exp-2", ask: "exp-2", series: "exp", want: "exp-3"},
		{tmux: "exp", ask: "exp-2", series: "exp", want: "exp-2"},
		{tmux: "arb-97 arb-97-2", ask: "arb-97-2", series: "arb-97", want: "arb-97-3"},
	})
}

func TestFreeNameLeavesANamePeopleTypedAsItWas(t *testing.T) {
	runFreeNameCases(t, []freeNameCase{
		{tmux: "pr-99", ask: "pr-99", want: "pr-99-2"},
		{tmux: "arb-97", ask: "arb-97", want: "arb-97-2"},
		{tmux: "arb-97 arb-97-2", ask: "arb-97", want: "arb-97-3"},
		{tmux: "exp exp-2", ask: "exp-2", want: "exp-2-2"},
		{tmux: "exp", ask: "exp", want: "exp-2"},
		{tmux: "arb-100", ask: "arb-100", want: "arb-100-2"},
		{tmux: "arb-02", ask: "arb-02", want: "arb-02-2"},
		{tmux: "arb-", ask: "arb-", want: "arb--2"},
		{tmux: "pr-99", ask: "pr-99", series: "pr-99", want: "pr-99-2"},
	})
}

func TestFreeNameGoesOnFromTheWholeNameWhenTheSeriesRunsOut(t *testing.T) {
	var all []string
	for i := 2; i <= 99; i++ {
		all = append(all, "exp-"+strconv.Itoa(i))
	}
	full := "exp " + strings.Join(all, " ")
	runFreeNameCases(t, []freeNameCase{
		{tmux: full, ask: "exp-2", series: "exp", want: "exp-2-2"},
		{tmux: full, ask: "exp-99", series: "exp", want: "exp-99-2"},
	})
}

func TestFreeNameStopsAtTheSameBoundAndLength(t *testing.T) {
	var all []string
	for i := 2; i <= 99; i++ {
		all = append(all, "exp-"+strconv.Itoa(i))
	}
	alwaysTaken := func(string) bool { return true }
	for _, ask := range []string{"exp-2", "pr-99"} {
		d, _ := fakeDesk(t, false)
		if got, err := d.freeName(context.Background(), ask, alwaysTaken, ""); err == nil || !strings.Contains(err.Error(), "too many") {
			t.Errorf("asked %q: got %q %v, want the too-many error", ask, got, err)
		}
	}
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_SESSIONS", "exp "+strings.Join(all, " "))
	if got, err := d.freeName(context.Background(), "exp", nil, ""); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Errorf("plain name with every suffix taken: got %q %v", got, err)
	}
	long := strings.Repeat("n", 38) + "-2"
	runFreeNameCases(t, []freeNameCase{
		{tmux: long, ask: long, series: strings.Repeat("n", 38), want: strings.Repeat("n", 38) + "-3"},
	})
	over := strings.Repeat("n", 41)
	t.Setenv("FAKE_TMUX_SESSIONS", over)
	if got, err := d.freeName(context.Background(), over, nil, ""); err == nil || !strings.Contains(err.Error(), "no short free name") {
		t.Errorf("a too long name: got %q %v", got, err)
	}
}

func TestFreeNameSkipsWhatTakenSays(t *testing.T) {
	runFreeNameCases(t, []freeNameCase{
		{tmux: "exp exp-2", ask: "exp-2", series: "exp", taken: []string{"exp-3"}, want: "exp-4"},
		{tmux: "exp", ask: "exp", taken: []string{"exp-2"}, want: "exp-3"},
		{tmux: "exp", ask: "exp", taken: []string{"exp-2", "exp-3"}, want: "exp-4"},
		{tmux: "", ask: "exp", taken: []string{"exp"}, want: "exp-2"},
		{tmux: "exp exp-2", ask: "exp-2", series: "exp", taken: []string{"other"}, want: "exp-3"},
		{tmux: "pr-99", ask: "pr-99", taken: []string{"pr-99-2"}, want: "pr-99-3"},
	})
}

func TestStartAsksTakenForTheName(t *testing.T) {
	d, log := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_SESSIONS", "exp exp-2")
	o := StartOptions{Name: "exp-2", SeriesOf: "exp", Dir: t.TempDir(), Taken: func(n string) bool { return n == "exp-3" }}
	st, err := d.StartRecorded(context.Background(), o)
	if err != nil {
		t.Logf("start answer: %v", err)
	}
	if st.Name != "" && st.Name != "exp-4" {
		t.Errorf("started as %q, want exp-4", st.Name)
	}
	var made string
	for _, c := range calls(t, log) {
		if c[0] == "new-session" {
			for i, a := range c {
				if a == "-s" && i+1 < len(c) {
					made = c[i+1]
				}
			}
		}
	}
	if made != "exp-4" {
		t.Errorf("the session made is %q, want exp-4", made)
	}
}
