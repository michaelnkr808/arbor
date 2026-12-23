package app

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	lightEvery = 125 * time.Millisecond
	driftEvery = 250 * time.Millisecond
	fadeEvery  = pipeline.FadeEvery / 8
	lightLook  = 4 * time.Second
)

type lightTickMsg struct{ gen int }

type lightLookMsg struct {
	look logoLook
	ok   bool
}

type keptPage struct {
	team, ok, hinted, keyed, statused bool
	t                                 pipeline.Team
	index, count                      int
	hints                             []ui.Hint
	keys                              string
	status                            pipeline.Status
}

type lightsState struct {
	kept    keptPage
	quick   bool
	gen     int
	ticking bool
	at      time.Time
	from    time.Time
	motion  pipeline.Motion
	busy    bool
	needs   bool
	fresh   bool
	lit     bool
	head    bool
	pane    string
	hidden  bool
	looking bool
}

func (m *Model) lightsOnPage() bool {
	return m.one.overlay == ovPipeline && m.pageOpen() && !m.helpOpen && !m.switcherOpen() && !m.pipe.doneOpen
}

func (m *Model) lightsOnList() bool {
	return !m.pageOpen() && m.oneShowing() && !m.inbox.Open
}

func (m *Model) lightsAllowed() bool {
	return m.width > 0 && m.keys != nil && m.keys.Settings.MovingLights() && !m.takesText() && !m.line.open() && !m.questionOpen() &&
		!m.listSideOpen() && !m.agents.AnswerWaiting() && !m.agents.AnswerModeOn()
}

func (m *Model) lightsObserve() {
	l := &m.pipe.lights
	l.busy, l.needs, l.fresh = false, false, true
	if !m.pipe.open || !m.keys.Settings.MovingLights() {
		l.motion = pipeline.Motion{}
	}
	switch {
	case m.one.overlay == ovPipeline:
		t, _, _, ok := m.pipelineTeam()
		if m.lightsOnPage() {
			m.pipelineSayGone()
		}
		if !ok || !m.keys.Settings.MovingLights() {
			return
		}
		res := m.inbox.PRs
		l.motion = l.motion.Observe(t, pipeline.Sight{Work: res.Flow && !res.Failed, WorkAt: res.At}, m.oneNow())
		l.busy, l.needs = t.Busy(), t.Needs > 0
	case m.lightsAllowed() && m.lightsOnList():
		l.needs = m.oneNeedsCount() > 0
	}
}

func (m *Model) lightsWant() (time.Duration, bool) {
	l := &m.pipe.lights
	if !m.lightsAllowed() {
		return 0, false
	}
	fades := l.needs && !ui.PlainTerminal()
	switch {
	case m.lightsOnPage():
		switch {
		case l.motion.Running(m.oneNow()):
			return lightEvery, true
		case fades:
			return fadeEvery, true
		}
		return driftEvery, l.busy && (l.fresh || l.lit)
	case m.lightsOnList():
		return fadeEvery, fades && (l.fresh || l.head)
	}
	return 0, false
}

func (m *Model) lightsSync() tea.Cmd {
	l := &m.pipe.lights
	m.lightsObserve()
	every, want := m.lightsWant()
	var look tea.Cmd
	if want && !l.looking {
		look = m.lightsLook(0)
	}
	if !want || l.hidden {
		l.at = time.Time{}
		return look
	}
	if l.ticking && !l.at.IsZero() {
		return look
	}
	l.at = m.oneNow()
	l.from = l.at
	if l.ticking {
		return look
	}
	return tea.Batch(look, m.lightsNext(every))
}

func (m *Model) lightsNext(every time.Duration) tea.Cmd {
	l := &m.pipe.lights
	l.ticking = true
	l.gen++
	gen := l.gen
	return tea.Tick(every, func(time.Time) tea.Msg { return lightTickMsg{gen: gen} })
}

func (m *Model) lightsLook(after time.Duration) tea.Cmd {
	pane := m.pipe.lights.pane
	if m.logoWatching() || pane == "" {
		return nil
	}
	m.pipe.lights.looking = true
	look := func() tea.Msg {
		lk, ok := readLogoLook(pane)
		return lightLookMsg{look: lk, ok: ok}
	}
	if after == 0 {
		return look
	}
	return tea.Tick(after, func(time.Time) tea.Msg { return look() })
}

func (m *Model) lightsSeen(look logoLook, ok bool) tea.Cmd {
	l := &m.pipe.lights
	was := l.hidden
	l.hidden = ok && (look.hidden || len(look.viewers) == 0)
	if was == l.hidden {
		return nil
	}
	if l.hidden {
		l.at = time.Time{}
		return nil
	}
	l.fresh = true
	every, want := m.lightsWant()
	if !want || l.ticking {
		return nil
	}
	l.at = m.oneNow()
	l.from = l.at
	return m.lightsNext(every)
}

func (m *Model) lightsUpdate(msg tea.Msg) (cmd tea.Cmd, taken bool) {
	l := &m.pipe.lights
	l.quick = false
	switch msg := msg.(type) {
	case logoLookMsg:
		return m.lightsSeen(msg.look, msg.ok), false
	case lightLookMsg:
		m.frameReuse = m.frameFresh
		cmd := m.lightsSeen(msg.look, msg.ok)
		l.looking = false
		if _, want := m.lightsWant(); want {
			cmd = tea.Batch(cmd, m.lightsLook(lightLook))
		}
		return cmd, true
	case lightTickMsg:
		if msg.gen != l.gen {
			m.frameReuse = m.frameFresh
			return nil, true
		}
		l.fresh = false
		every, want := m.lightsWant()
		if !want || l.hidden {
			l.ticking = false
			m.frameReuse = m.frameFresh && l.at.IsZero()
			m.frameFresh = m.frameReuse
			l.at = time.Time{}
			return nil, true
		}
		l.at = m.oneNow()
		m.frameFresh, m.frameReuse, l.quick = false, false, true
		return m.lightsNext(every), true
	}
	return nil, false
}

func (m *Model) lightsFade() float64 {
	if m.pipe.lights.at.IsZero() || !m.pipe.lights.needs {
		return 0
	}
	return pipeline.Fade(m.pipe.lights.at.Sub(m.pipe.lights.from))
}

func (m *Model) lightsOver(v ui.TeamView) ui.TeamView {
	l := &m.pipe.lights
	if l.at.IsZero() || l.motion.Project() != v.Team.Project.ID {
		return v
	}
	v.Lights, v.Fade, v.Lit = l.motion.Lights(v.Team, l.at), m.lightsFade(), &l.lit
	return v
}
