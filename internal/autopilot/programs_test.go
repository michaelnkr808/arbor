package autopilot

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func (g *rig) startAs(program string) {
	g.t.Helper()
	t := lead
	t.Runtime, t.ClaudePID, t.SessionID = programs.ByProgram(program).Runtime, 0, ""
	if _, err := (Store{Home: g.home}).Start(State{Target: t, ProjectID: "p1", Project: "proj", Log: LogPath(t.Cwd, g.now)}, g.now); err != nil {
		g.t.Fatal(err)
	}
	g.agents["%1"] = Agent{Listed: true, State: "working"}
}

func (g *rig) setAgent(state, last string) {
	a := g.agents["%1"]
	a.State, a.Last = state, last
	g.agents["%1"] = a
}

func (g *rig) ocTick(r *Runner) Report {
	return r.Tick(context.Background(), g.agents, Config{HardCeiling: 90, SpendCap: 2})
}

func (g *rig) openCode(costs map[string]float64, err *error) *Runner {
	d := g.deps()
	d.OpenCodeSpend = func(context.Context, string) (map[string]float64, error) {
		if *err != nil {
			return nil, *err
		}
		out := map[string]float64{}
		for k, v := range costs {
			out[k] = v
		}
		return out, nil
	}
	return NewRunner(d)
}

func TestACodexRunStopsAtCodexsWeeklyPlanLimitAndPausesItsOwnWay(t *testing.T) {
	g := newRig(t)
	reads := 0
	week := 40
	var pausedAs []Target
	d := g.deps()
	d.Usage = nil
	d.CodexLimits = func(context.Context) (codexcli.Limits, error) {
		reads++
		return codexcli.Limits{Secondary: &codexcli.Window{UsedPercent: week, Minutes: 10080, ResetsAt: g.now.Add(72 * time.Hour)}}, nil
	}
	d.PauseAgent = func(_ context.Context, t Target) error {
		pausedAs = append(pausedAs, t)
		return nil
	}
	r := NewRunner(d)
	g.startAs(programs.ByID(programs.IDCodex).Program)
	g.setAgent("idle", "")
	g.tick(r)
	if g.count(briefWords) != 1 || reads != 1 {
		t.Fatalf("brief %q, reads %d", g.texts, reads)
	}
	week = 95
	g.now = g.now.Add(5 * time.Minute)
	g.setAgent("working", "")
	if rep := g.tick(r); rep.State.Phase != PhaseOn || reads != 1 {
		t.Fatalf("read again before the figure was old: reads %d, %+v", reads, rep.State)
	}
	g.now = g.now.Add(FreshFor)
	rep := g.tick(r)
	if reads != 2 || rep.State.Phase != PhaseStopping || !rep.State.Pause || !strings.Contains(rep.State.StopWhy, "Codex's weekly usage is 95%") {
		t.Fatalf("reads %d, %+v", reads, rep.State)
	}
	if last := g.texts[len(g.texts)-1]; !strings.HasPrefix(last, wrapWords) || !strings.Contains(last, "Codex's weekly usage is nearly used up") {
		t.Errorf("wrap-up %q", last)
	}
	g.now = g.now.Add(2 * time.Minute)
	g.setAgent("idle", "done\nAUTOPILOT DONE")
	rep = g.tick(r)
	if len(pausedAs) != 1 || len(g.paused) != 0 || pausedAs[0].Pane != "%1" || !pausedAs[0].Kind().IsCodex() {
		t.Fatalf("paused %+v, by the plain pause %q", pausedAs, g.paused)
	}
	if rep.State.Phase != PhaseEnded || strings.Contains(rep.State.EndWhy, "claude --resume") {
		t.Errorf("end %+v", rep.State)
	}
}

func TestACodexRunWhoseLimitsCantBeReadIsNeverStopped(t *testing.T) {
	g := newRig(t)
	d := g.deps()
	d.CodexLimits = func(context.Context) (codexcli.Limits, error) { return codexcli.Limits{}, errors.New("not logged in") }
	r := NewRunner(d)
	g.startAs(programs.ByID(programs.IDCodex).Program)
	g.setAgent("idle", "")
	rep := g.tick(r)
	if rep.State.Phase != PhaseOn || len(rep.Notes) == 0 || !strings.Contains(strings.Join(rep.Notes, " "), "Codex's usage could not be read") {
		t.Fatalf("%+v notes %q", rep.State, rep.Notes)
	}
	g.usage = usage(0.99, g.now)
	g.now = g.now.Add(FreshFor)
	if rep := g.tick(r); rep.State.Phase != PhaseOn {
		t.Errorf("Claude's weekly figure stopped a Codex run: %+v", rep.State)
	}
}

func TestTheProgramIsKeptInTheSavedRun(t *testing.T) {
	g := newRig(t)
	g.startAs(programs.ByID(programs.IDOpenCode).Program)
	if st := load(t, g.home); !st.Target.Kind().IsOpenCode() {
		t.Errorf("target %+v", st.Target)
	}
	if !lead.Kind().IsClaudeCode() {
		t.Errorf("a target with no program is not Claude Code")
	}
}

func TestAnOpenCodeRunCountsEverySessionAndSubAgentFromItsStart(t *testing.T) {
	g := newRig(t)
	var noErr error
	costs := map[string]float64{"old": 7.5}
	r := g.openCode(costs, &noErr)
	g.startAs(programs.ByID(programs.IDOpenCode).Program)
	g.setAgent("idle", "")
	g.ocTick(r)
	if g.count(briefWords) != 1 {
		t.Fatalf("brief %q", g.texts)
	}
	cfg := Config{HardCeiling: 90, SpendCap: 2}
	step := func() Report {
		g.now = g.now.Add(time.Minute)
		g.setAgent("working", "")
		return r.Tick(context.Background(), g.agents, cfg)
	}
	costs["old"], costs["new"], costs["sub"] = 8, 0.3, 0.2
	if rep := step(); rep.State.Phase != PhaseOn || math.Abs(SpentSince(rep.State.SpendLog, g.now)-1.0) > 1e-9 {
		t.Fatalf("spent %v, %+v", SpentSince(rep.State.SpendLog, g.now), rep.State)
	}
	costs["new"], costs["subsub"] = 0.9, 0.5
	rep := step()
	if rep.State.Phase != PhaseStopping || !rep.State.Pause || !strings.Contains(rep.State.StopWhy, "OpenCode spent $2.10 under autopilot in the last 24 hours, at or above the nightly cap of $2.00") {
		t.Fatalf("%+v", rep.State)
	}
	if last := g.texts[len(g.texts)-1]; !strings.Contains(last, "Tonight's OpenCode spending cap is reached") {
		t.Errorf("wrap-up %q", last)
	}
	g.now = g.now.Add(2 * time.Minute)
	g.setAgent("idle", "AUTOPILOT DONE")
	if rep := r.Tick(context.Background(), g.agents, cfg); rep.State.Phase != PhaseEnded || len(g.paused) != 1 {
		t.Errorf("%+v paused %q", rep.State, g.paused)
	}
}

func TestAnOpenCodeRunWhoseCostCantBeReadTypesNothingAndEnds(t *testing.T) {
	g := newRig(t)
	err := errors.New("OpenCode gives no cost for llamacpp/local")
	r := g.openCode(map[string]float64{}, &err)
	g.startAs(programs.ByID(programs.IDOpenCode).Program)
	g.setAgent("idle", "")
	rep := g.ocTick(r)
	if len(g.texts) != 0 || rep.State.Phase != PhaseBriefing || !strings.Contains(strings.Join(rep.Notes, " "), "no cost for llamacpp/local") {
		t.Fatalf("typed %q, %+v notes %q", g.texts, rep.State, rep.Notes)
	}
	g.now = g.now.Add(BlindFor)
	rep = g.ocTick(r)
	if len(g.texts) != 0 || rep.State.Phase != PhaseEnded || !strings.Contains(rep.State.EndWhy, "nightly cap can't be kept; nothing was typed") || len(g.paused) != 0 {
		t.Errorf("typed %q, %+v", g.texts, rep.State)
	}
}

func TestAnOpenCodeRunThatLosesItsCostFigurePausesWithoutAWrapUp(t *testing.T) {
	g := newRig(t)
	var err error
	r := g.openCode(map[string]float64{}, &err)
	g.startAs(programs.ByID(programs.IDOpenCode).Program)
	g.setAgent("idle", "")
	g.ocTick(r)
	if g.count(briefWords) != 1 {
		t.Fatalf("brief %q", g.texts)
	}
	typed := len(g.texts)
	err = errors.New("OpenCode's database could not be read")
	g.setAgent("idle", "")
	for i := 0; i < 3; i++ {
		g.now = g.now.Add(BlindFor / 2)
		g.ocTick(r)
	}
	rep := load(t, g.home)
	if len(g.texts) != typed || rep.Phase != PhaseEnded || len(g.paused) != 1 || !strings.Contains(rep.EndWhy, "no wrap-up was typed") {
		t.Errorf("typed %q, paused %q, %+v", g.texts[typed:], g.paused, rep)
	}
}

func TestTheNightlyCapCountsEarlierRunsAndRestartsAndForgetsADayLater(t *testing.T) {
	g := newRig(t)
	var noErr error
	cfg := Config{HardCeiling: 90, SpendCap: 2}
	costs := map[string]float64{}
	g.startAs(programs.ByID(programs.IDOpenCode).Program)
	r := g.openCode(costs, &noErr)
	g.setAgent("idle", "")
	g.ocTick(r)
	g.now = g.now.Add(time.Minute)
	costs["a"] = 1.5
	g.setAgent("working", "")
	r.Tick(context.Background(), g.agents, cfg)
	r.Close()
	g.now = g.now.Add(time.Minute)
	r2 := g.openCode(costs, &noErr)
	costs["a"] = 1.8
	if rep := r2.Tick(context.Background(), g.agents, cfg); rep.State.Phase != PhaseOn || math.Abs(SpentSince(rep.State.SpendLog, g.now)-1.8) > 1e-9 {
		t.Fatalf("a restarted window lost the spending: %+v", rep.State)
	}
	r2.Close()
	if _, err := (Store{Home: g.home}).Change(func(s *State) error { s.Phase = PhaseEnded; return nil }); err != nil {
		t.Fatal(err)
	}
	g.now = g.now.Add(time.Hour)
	costs["a"] = 2.5
	g.startAs(programs.ByID(programs.IDOpenCode).Program)
	if st := load(t, g.home); math.Abs(SpentSince(st.SpendLog, g.now)-1.8) > 1e-9 {
		t.Fatalf("a new run started the night's total over: %+v", st)
	}
	r3 := g.openCode(costs, &noErr)
	g.setAgent("idle", "")
	g.ocTick(r3)
	g.now = g.now.Add(time.Minute)
	costs["b"] = 0.3
	g.setAgent("working", "")
	if rep := r3.Tick(context.Background(), g.agents, cfg); rep.State.Phase != PhaseStopping || !strings.Contains(rep.State.StopWhy, "OpenCode spent $2.10") {
		t.Fatalf("the second run passed the night's cap: %+v", rep.State)
	}
	r3.Close()
	if _, err := (Store{Home: g.home}).Change(func(s *State) error { s.Phase = PhaseEnded; return nil }); err != nil {
		t.Fatal(err)
	}
	g.texts = nil
	g.startAs(programs.ByID(programs.IDOpenCode).Program)
	r4 := g.openCode(costs, &noErr)
	g.setAgent("idle", "")
	if rep := r4.Tick(context.Background(), g.agents, cfg); rep.State.Phase != PhaseEnded || len(g.texts) != 0 || !strings.Contains(rep.State.EndWhy, "before the brief") {
		t.Fatalf("a run started over the night's cap: %+v typed %q", rep.State, g.texts)
	}
	g.now = g.now.Add(SpendWindow)
	if got := SpentSince(load(t, g.home).SpendLog, g.now); got != 0 {
		t.Errorf("a day later the total is %v", got)
	}
}

func TestACostReadFailingDuringTheWrapUpWaitsAndKeepsWhatWasTyped(t *testing.T) {
	g := newRig(t)
	var err error
	costs := map[string]float64{}
	r := g.openCode(costs, &err)
	g.startAs(programs.ByID(programs.IDOpenCode).Program)
	g.setAgent("idle", "")
	g.ocTick(r)
	g.now = g.now.Add(time.Minute)
	costs["a"] = 2.5
	g.setAgent("idle", "")
	if rep := g.ocTick(r); rep.State.Phase != PhaseStopping || rep.State.WrapSent.IsZero() {
		t.Fatalf("no wrap-up: %+v", rep.State)
	}
	typed := len(g.texts)
	err = errors.New("gone")
	g.now = g.now.Add(10 * time.Second)
	g.setAgent("working", "")
	if rep := g.ocTick(r); rep.State.Phase != PhaseStopping || len(g.paused) != 0 {
		t.Fatalf("one failed read ended it: %+v paused %q", rep.State, g.paused)
	}
	g.now = g.now.Add(BlindFor)
	rep := g.ocTick(r)
	if len(g.texts) != typed || rep.State.Phase != PhaseEnded || len(g.paused) != 1 {
		t.Fatalf("typed %q, paused %q, %+v", g.texts[typed:], g.paused, rep.State)
	}
	if !strings.Contains(rep.State.EndWhy, "wrap-up message sent, then OpenCode's spending can't be read (gone)") || strings.Contains(rep.State.EndWhy, "no wrap-up was typed") {
		t.Errorf("end %q", rep.State.EndWhy)
	}
}

func TestACostReadThatFailsMostRoundsStillEndsTheRun(t *testing.T) {
	g := newRig(t)
	var err error
	r := g.openCode(map[string]float64{}, &err)
	g.startAs(programs.ByID(programs.IDOpenCode).Program)
	g.setAgent("idle", "")
	g.ocTick(r)
	typed := len(g.texts)
	for i := 0; i < 40; i++ {
		if i%4 == 3 {
			err = nil
		} else {
			err = errors.New("busy")
		}
		g.now = g.now.Add(30 * time.Second)
		g.setAgent("working", "")
		if rep := g.ocTick(r); rep.State.Phase == PhaseEnded {
			if i > 12 || len(g.paused) != 1 || len(g.texts) != typed {
				t.Errorf("ended at round %d, paused %q, typed %q", i, g.paused, g.texts[typed:])
			}
			return
		}
	}
	t.Fatalf("a reader failing three rounds in four never ended the run")
}

func TestTheCodexWeekIsFoundByItsLengthWhicheverWindowItIs(t *testing.T) {
	week := &codexcli.Window{UsedPercent: 97, Minutes: 10080}
	short := &codexcli.Window{UsedPercent: 99, Minutes: 300}
	for name, c := range map[string]struct {
		l    codexcli.Limits
		want int
	}{
		"week as primary":    {codexcli.Limits{Primary: week}, 97},
		"week as secondary":  {codexcli.Limits{Primary: short, Secondary: week}, 97},
		"only a short one":   {codexcli.Limits{Primary: short}, -1},
		"secondary, no size": {codexcli.Limits{Secondary: &codexcli.Window{UsedPercent: 50}}, 50},
	} {
		got := codexWeekOf(c.l)
		if (got == nil) != (c.want < 0) || got != nil && got.UsedPercent != c.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	g := newRig(t)
	d := g.deps()
	d.CodexLimits = func(context.Context) (codexcli.Limits, error) { return codexcli.Limits{Primary: week}, nil }
	r := NewRunner(d)
	g.startAs(programs.ByID(programs.IDCodex).Program)
	g.setAgent("idle", "")
	if rep := g.tick(r); rep.State.Phase != PhaseEnded || len(g.texts) != 0 {
		t.Errorf("a full week given as primary: %+v typed %q", rep.State, g.texts)
	}
}
