package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

const usageNone = "–"

func usageProviders() []programs.Kind {
	var out []programs.Kind
	for _, k := range programs.All() {
		if k.Known() && k.Allows(programs.Usage) {
			out = append(out, k)
		}
	}
	return out
}

func usageName(k programs.Kind) string {
	name, _, _ := strings.Cut(k.Name, " ")
	return name
}

func (m *Model) usagePinned(k programs.Kind) bool {
	return slices.Contains(m.keys.Settings.UsagePins, k.ID)
}

func (m *Model) pinnedProviders() []programs.Kind {
	var out []programs.Kind
	for _, k := range usageProviders() {
		if m.usagePinned(k) {
			out = append(out, k)
		}
	}
	return out
}

func usageProviderByWord(word string) (programs.Kind, bool) {
	word = strings.ToLower(strings.TrimSpace(word))
	for _, k := range usageProviders() {
		if word == k.ID || word == strings.ToLower(k.Name) || word == strings.ToLower(usageName(k)) || word == strings.ToLower(k.Program) {
			return k, true
		}
	}
	return programs.Kind{}, false
}

func usageProviderWords() string {
	var names []string
	for _, k := range usageProviders() {
		names = append(names, k.ID)
	}
	return strings.Join(names, ", ")
}

func (m *Model) windowPick(k programs.Kind, now time.Time) (usagePick, bool) {
	switch {
	case k.IsClaudeCode():
		return m.claudePick(now), true
	case k.IsCodex():
		return m.codexPick(now), true
	}
	return usagePick{}, false
}

func (m *Model) usageSpent(k programs.Kind) (tokens.Spent, int) {
	return m.agents.SpentBy(k)
}

func spentTotal(s tokens.Spent) int { return s.In + s.Out + s.Reasoning }

func (m *Model) providerForms(k programs.Kind, now time.Time) (forms [5]string, warn, counts bool) {
	name := usageName(k)
	p, windows := m.windowPick(k, now)
	counts = !windows
	if windows {
		if p.ok {
			f := [5]string{
				name + " " + p.text(true, true), name + " " + p.text(false, true),
				name + " " + p.text(true, false), name + " " + p.text(false, false),
				p.text(false, false),
			}
			if k.IsClaudeCode() && !p.seen.IsZero() {
				age := ", " + usageAge(now.Sub(p.seen))
				for i := range f[:4] {
					f[i] += age
				}
			}
			return f, p.used > 80, counts
		}
	} else if spent, n := m.usageSpent(k); n > 0 {
		c := tokens.Count(spentTotal(spent))
		return [5]string{name + " " + c + " tokens", name + " " + c + " tokens", name + " " + c + " tok", name + " " + c + " tok", c + " tok"}, false, counts
	}
	return [5]string{name + " " + usageNone, name + " " + usageNone, name + " " + usageNone, name + " " + usageNone, usageNone}, false, counts
}

func spentBreakdown(s tokens.Spent) string {
	parts := []string{tokens.Count(s.In) + " in", tokens.Count(s.Out) + " out"}
	if s.Reasoning > 0 {
		parts = append(parts, tokens.Count(s.Reasoning)+" reasoning")
	}
	if s.CacheRead > 0 {
		parts = append(parts, tokens.Count(s.CacheRead)+" read from cache, not counted")
	}
	if s.CacheWrite > 0 {
		parts = append(parts, tokens.Count(s.CacheWrite)+" written to cache, not counted")
	}
	if s.Cost > 0 {
		parts = append(parts, "$"+strconv.FormatFloat(s.Cost, 'f', 2, 64))
	}
	return strings.Join(parts, " · ")
}

func (m *Model) setUsagePin(k programs.Kind, on bool) {
	if m.usagePinned(k) == on {
		if on {
			m.notice = k.Name + " is already pinned"
		} else {
			m.notice = k.Name + " is not pinned"
		}
		return
	}
	if !m.saveSetting("the usage pins", func(s *keys.Settings) {
		pins := slices.DeleteFunc(slices.Clone(s.UsagePins), func(id string) bool { return id == k.ID })
		if on {
			pins = append(pins, k.ID)
		}
		s.UsagePins = pins
	}) {
		return
	}
	if on {
		m.notice = "Pinned " + k.Name + ": its usage shows at the top of the list"
	} else {
		m.notice = "Unpinned " + k.Name + ": its usage no longer shows at the top of the list"
	}
}

func (m *Model) usageCommand(arg string) tea.Cmd {
	verb, rest, _ := strings.Cut(strings.TrimSpace(arg), " ")
	switch verb {
	case "":
		return m.openOverlay(ovUsage)
	case "refresh":
		return m.commandUsage()
	case "pin", "unpin":
		k, ok := usageProviderByWord(rest)
		if !ok {
			m.notice = ":usage " + verb + " needs a program whose usage Arbor reads: " + usageProviderWords()
			return nil
		}
		m.setUsagePin(k, verb == "pin")
		return nil
	}
	m.notice = ":usage takes refresh, pin NAME or unpin NAME"
	return nil
}

func (m *Model) usagePageKey(key string) bool {
	all := usageProviders()
	switch key {
	case "j", "down":
		m.one.usageAt = min(m.one.usageAt+1, max(0, len(all)-1))
	case "k", "up":
		m.one.usageAt = max(m.one.usageAt-1, 0)
	case "p":
		if m.one.usageAt < len(all) {
			k := all[m.one.usageAt]
			m.setUsagePin(k, !m.usagePinned(k))
		}
	default:
		return false
	}
	return true
}
