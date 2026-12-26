package agentsview

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
)

type screenModel struct {
	pane        string
	proc        int
	name, level string
	at          time.Time
	base, first string
	started     string
}

func (s screenModel) picked() string {
	if s.name == s.first {
		return ""
	}
	return s.name
}

var screenModels = map[string]func(string) string{programs.IDOpenCode: openCodeScreenModel}

var codexModelLine = regexp.MustCompile(`^([a-z][a-z0-9._-]*[0-9-][a-z0-9._-]*)(?: (?:none|minimal|low|medium|high|xhigh|max|ultra|default))?(?: fast)? · [~/]`)

func codexScreenModel(screen string) string {
	lines := nonBlankTail(screen, codexTailLines)
	for i := len(lines) - 1; i >= 0 && !strings.HasPrefix(lines[i], codexComposer); i-- {
		if got := codexModelLine.FindStringSubmatch(lines[i]); got != nil && slices.ContainsFunc(lines[:i], func(l string) bool { return strings.HasPrefix(l, codexComposer) }) {
			return got[1]
		}
	}
	return ""
}

func openCodeScreenModel(screen string) string {
	lines := nonBlankTail(screen, codexTailLines)
	for i := len(lines) - 1; i > 0; i-- {
		if !openCodeRule(lines[i]) {
			continue
		}
		row, boxed := strings.CutPrefix(lines[i-1], openCodeBoxBorder)
		row = strings.TrimSpace(row)
		parts := strings.Split(row, openCodeTurnSep)
		if !boxed || openCodeGap.MatchString(row) || len(parts) < 2 || len(parts) > 3 || parts[0] == "" {
			return ""
		}
		return strings.TrimSpace(parts[1])
	}
	return ""
}

func openCodeNames(id, shown string) bool { return openCodeMatch(id, shown) > 0 }

func openCodeMatch(id, shown string) int {
	provider, _, ok := strings.Cut(id, "/")
	if !ok || shown == "" {
		return 0
	}
	model, _, _ := strings.Cut(id[strings.LastIndex(id, "/")+1:], "#")
	words := func(s string) string { return nameWords(strings.ReplaceAll(s, ".", "-")) }
	rest, ok := strings.CutPrefix(words(shown), words(model))
	switch provider = "-" + words(provider); {
	case ok && rest == "":
		return 1
	case ok && strings.HasPrefix(rest, provider):
		return len(provider)
	}
	return 0
}

func (m *State) followScreenModels(now time.Time) {
	a := &m.agents
	was := a.OnScreen
	a.OnScreen = map[string]screenModel{}
	for _, panes := range [][]CodexPane{a.CodexPanes, a.OpenCodePanes, a.BasicPanes} {
		for _, p := range panes {
			k := programs.ByRuntime(p.Runtime)
			key := k.RowKey(p.Name)
			s := was[key]
			if s.pane != p.PaneID || p.proc > 1 && s.proc > 1 && s.proc != p.proc {
				s = screenModel{pane: p.PaneID}
			}
			if p.proc > 1 {
				s.proc = p.proc
			}
			switch p.Model {
			case "":
			case s.name:
				s.level = p.level
			default:
				s.at = now
				if s.name == "" {
					s.at = p.Created
				}
				s.name, s.level = p.Model, p.level
			}
			switch k.ScreenModel {
			case programs.ScreenModelNone, programs.ScreenModelAlways:
			case programs.ScreenModelBeforeFile:
				seen, file := now, a.Models[key]
				if file != "" {
					seen = s.at
				}
				if s.name != "" && s.name != file && (file == "" || seen.After(a.ModelsAt[key])) {
					if a.Models == nil {
						a.Models = map[string]string{}
					}
					if a.ModelsAt == nil {
						a.ModelsAt = map[string]time.Time{}
					}
					a.Models[key], a.ModelsAt[key] = s.name, seen
				}
			case programs.ScreenModelUntilSent:
				at, started := a.ModelsAt[key], m.startedModel(p.Name)
				if started != "" && s.base == s.started {
					s.base = started
				}
				s.started = started
				base := firstText(a.Models[key], s.base, started)
				unsent := !at.IsZero() && at.Before(s.at)
				recorded := at.IsZero() || !at.Before(p.Created) || base == started
				switch {
				case s.first == "", base != s.base && !unsent, s.first == s.base && at.After(s.at),
					recorded && openCodeNames(base, s.name) && !openCodeNames(base, s.first):
					s.base, s.first = base, s.name
				case base != s.base:
					s.base, s.first = base, base
				}
			}
			a.OnScreen[key] = s
		}
	}
}

func (m *State) pickedOnScreen(key string) (name string, pid int, reads bool) {
	s := m.agents.OnScreen[key]
	return s.picked(), s.proc, s.name != "" && s.proc > 1
}

func (m *State) markScreenModel(row *Row, p CodexPane) {
	s, k := m.agents.OnScreen[row.Key], programs.ByRuntime(p.Runtime)
	if k.ScreenModel == programs.ScreenModelUntilSent {
		name, started := s.picked(), m.startedModel(p.Name)
		switch {
		case name == "" && s.base != "", openCodeNames(s.base, name):
			row.ShownModel = s.base
		case openCodeNames(started, name):
			row.ShownModel = started
		case name != "" || row.ShownModel == "":
			row.ShownModel = listedOrShown(k, firstText(name, s.name))
		}
		return
	}
	name, level := s.name, s.level
	had := nameWords(row.ShownModel)
	if name == "" || had == nameWords(name) || had == nameWords(nameAtLevel(name, level)) {
		return
	}
	if strings.Contains(row.ShownModel, "(") {
		name = nameAtLevel(name, level)
	}
	row.ShownModel = name
}

func listedOrShown(k programs.Kind, shown string) string {
	if shown == "" {
		return ""
	}
	if res, ok := knownModels(k); ok {
		return firstText(listedAs(k, res, shown), shown)
	}
	return shown
}

func (m *State) switchedModel(key string) string {
	k := programs.ByID(programs.IDClaudeCode)
	if said := m.agents.ModelsSaid[key]; said != "" {
		return modellist.ShortName(k, said)
	}
	name, _ := m.liveModel(key, k.Runtime)
	return name
}
