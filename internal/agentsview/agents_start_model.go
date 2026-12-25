package agentsview

import (
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
)

type startLook struct {
	conversation, screen, model string
	modelAt                     time.Time
}

type startWatch struct {
	began time.Time
	first startLook
	over  bool
}

func (w *startWatch) see(now startLook) {
	first := &w.first
	switch {
	case first.conversation == "":
		first.conversation = now.conversation
	case now.conversation != "" && now.conversation != first.conversation:
		w.over = true
	}
	switch {
	case first.screen == "":
		first.screen = now.screen
	case now.screen != "" && now.screen != first.screen:
		w.over = true
	}
	switch {
	case first.model == "":
		first.model, first.modelAt = now.model, now.modelAt
	case now.model != "" && (now.model != first.model || !now.modelAt.Equal(first.modelAt)):
		w.over = true
	}
}

func (m *State) holdStartModels() {
	a := &m.agents
	was := a.StartWatch
	a.StartWatch = map[string]startWatch{}
	for name, w := range was {
		if _, ok := a.Started[name]; ok {
			a.StartWatch[name] = w
		}
	}
	hold := func(k programs.Kind, key, name, started string, began time.Time, now startLook) {
		w := was[name]
		if !w.began.Equal(began) {
			w = startWatch{began: began}
		}
		now.model, now.modelAt = a.Models[key], a.ModelsAt[key]
		w.see(now)
		if !now.modelAt.IsZero() && !now.modelAt.Before(began) || !a.ModelsSet[key].at.Before(began) ||
			screenNames(k, now.model, now.screen) && !screenNames(k, started, now.screen) {
			w.over = true
		}
		a.StartWatch[name] = w
		if w.over || started == "" || now.model == "" || now.modelAt.IsZero() || sameAsStarted(k, started, firstText(a.ModelsSaid[key], now.model)) {
			return
		}
		a.Models[key] = started
		delete(a.ModelsSaid, key)
	}
	for _, s := range a.Sessions {
		name := a.TmuxNames[s.ID]
		if st, ok := a.Started[name]; ok && name != "" {
			hold(programs.ByID(programs.IDClaudeCode), programs.ClaudeKey(s.ID), name, st.Model, st.At, startLook{conversation: s.SessionID})
		}
	}
	for _, panes := range [][]CodexPane{a.CodexPanes, a.OpenCodePanes, a.BasicPanes} {
		for _, p := range panes {
			k := programs.ByRuntime(p.Runtime)
			hold(k, k.RowKey(p.Name), p.Name, m.startedModel(p.Name), p.Created, startLook{screen: p.Model})
		}
	}
}

func screenNames(k programs.Kind, id, screen string) bool {
	return screen != "" && nameWords(id) == nameWords(screen) || k.ScreenModel == programs.ScreenModelUntilSent && openCodeNames(id, screen)
}

func sameAsStarted(k programs.Kind, started, now string) bool {
	plain, _, _ := strings.Cut(started, "#")
	return nameWords(plain) == nameWords(now) || len(k.Launch().Models.Fixed) > 0 && modellist.NamesModel(k, started, now)
}
