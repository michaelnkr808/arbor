package app

import (
	"sort"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file keeps the Claude Code usage figures. Claude Code reports how full
// its 5-hour and weekly windows are inside each headless turn. Arbor keeps the
// last good figure of each window (a later report with no number never wipes
// it) and saves them in its home folder, so a restart still has them, with
// their age.

// Claude Code's own names for the two windows.
const (
	windowFiveHour = "five_hour"
	windowWeek     = "seven_day"
)

// usageKey is the name a window is kept under. A figure that came without one
// (older callers) is named from its label.
func usageKey(w llm.UsageWindow) string {
	switch {
	case w.Key != "":
		return w.Key
	case w.Label == "5 hours":
		return windowFiveHour
	case w.Label == "week":
		return windowWeek
	case w.Label == "":
		return "usage"
	}
	return w.Label
}

// recordUsage keeps a new figure for its window in memory; the file is saved
// by saveUsage, in the command that got the figure.
func (m *Model) recordUsage(w llm.UsageWindow) {
	if m.usage == nil {
		m.usage = map[string]llm.UsageWindow{}
	}
	w.Key = usageKey(w)
	if w.SeenAt.IsZero() {
		w.SeenAt = time.Now()
	}
	m.usage[w.Key] = w
}

// stampUsage names each window (usageKey) and stamps the ones that came
// without a time with now.
func stampUsage(windows []llm.UsageWindow) []llm.UsageWindow {
	out := make([]llm.UsageWindow, 0, len(windows))
	for _, w := range windows {
		w.Key = usageKey(w)
		if w.SeenAt.IsZero() {
			w.SeenAt = time.Now()
		}
		out = append(out, w)
	}
	return out
}

// saveUsage saves what a usage turn reported, merged under the lock the
// agents' status lines take (workspace.MergeClaudeUsage), so a newer figure
// an agent saved is never written over by an older one. It can wait for that
// lock, so it runs in a command, never on the screen thread. It returns every
// window saved.
func saveUsage(ws *workspace.Workspace, windows []llm.UsageWindow) (map[string]workspace.UsageFigure, error) {
	fresh := map[string]workspace.UsageFigure{}
	for _, w := range stampUsage(windows) {
		fresh[w.Key] = workspace.UsageFigure{Label: w.Label, Used: w.Used, ResetsAt: w.ResetsAt, SeenAt: w.SeenAt}
	}
	saved, err := ws.MergeClaudeUsage(fresh)
	if err == nil {
		_ = ws.ClearUsageRefreshBackoff()
	}
	return saved, err
}

// loadUsage reads the figures saved by an earlier run. A damaged file only
// costs the figures, so it says so and carries on.
func (m *Model) loadUsage() {
	saved, err := m.ws.ClaudeUsage()
	if err != nil {
		m.AddNotice("Usage figures were not read: " + err.Error())
		return
	}
	m.usage = map[string]llm.UsageWindow{}
	for key, v := range saved {
		m.usage[key] = llm.UsageWindow{Key: key, Label: v.Label, Used: v.Used, ResetsAt: v.ResetsAt, SeenAt: v.SeenAt}
	}
}

// mergeSavedUsage takes in figures that another process saved to the file
// (an agent's status line, see internal/usagehook): a window is replaced only
// by a newer one. Read errors are ignored; the figures we hold stay.
func (m *Model) mergeSavedUsage() {
	saved, err := m.ws.ClaudeUsage()
	if err != nil {
		return
	}
	m.mergeUsage(saved)
}

// mergeUsage takes in saved figures: a window is replaced only by a newer one.
func (m *Model) mergeUsage(saved map[string]workspace.UsageFigure) {
	if m.usage == nil {
		m.usage = map[string]llm.UsageWindow{}
	}
	for key, v := range saved {
		if cur, ok := m.usage[key]; ok && !v.SeenAt.After(cur.SeenAt) {
			continue
		}
		m.usage[key] = llm.UsageWindow{Key: key, Label: v.Label, Used: v.Used, ResetsAt: v.ResetsAt, SeenAt: v.SeenAt}
	}
}

// usageWindows is the figures in display order: 5-hour, week, then any other.
func (m *Model) usageWindows() []llm.UsageWindow {
	out := make([]llm.UsageWindow, 0, len(m.usage))
	for _, w := range m.usage {
		out = append(out, w)
	}
	rank := func(key string) int {
		switch key {
		case windowFiveHour:
			return 0
		case windowWeek:
			return 1
		}
		return 2
	}
	sort.Slice(out, func(i, j int) bool {
		if ri, rj := rank(out[i].Key), rank(out[j].Key); ri != rj {
			return ri < rj
		}
		return out[i].Key < out[j].Key
	})
	return out
}
