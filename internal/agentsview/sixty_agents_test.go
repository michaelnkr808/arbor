package agentsview

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func sixtyMostly(id string) map[string]int {
	count := map[string]int{id: 40}
	for _, k := range programs.All() {
		if k.ID != id {
			count[k.ID] = 4
		}
	}
	return count
}

func (h *manyDesk) rows() []string {
	var out []string
	for _, s := range h.sessions {
		out = append(out, programs.ClaudeKey(s.ID))
	}
	for _, list := range [][]CodexPane{h.codex, h.openCode, h.basic} {
		for _, p := range list {
			if k := programs.ByRuntime(p.Runtime); k.ID != programs.IDMuse {
				out = append(out, k.RowKey(p.Name))
			}
		}
	}
	return out
}

func (h *manyDesk) transcriptRows() map[string]bool {
	out := map[string]bool{}
	for _, s := range h.sessions {
		out[programs.ClaudeKey(s.ID)] = true
	}
	for _, p := range h.codex {
		out[programs.CodexKey(p.Name)] = true
	}
	return out
}

func TestEveryAgentOfSixtyShowsItsFigures(t *testing.T) {
	for _, k := range programs.All() {
		h := newManyDesk(t, sixtyMostly(k.ID), 2)
		cache, models := &tokens.Cache{}, &modelCache{}
		h.poll(cache, models)
		got := h.poll(cache, models)
		for _, row := range h.rows() {
			if _, ok := got.figs[row]; !ok {
				t.Errorf("mostly %s: %s shows nothing after two polls", k.Name, row)
			}
		}
	}
}

func TestSixtyAgentsAllChangingNeverGoBlankAndComeRoundInTurn(t *testing.T) {
	for _, k := range programs.All() {
		h := newManyDesk(t, sixtyMostly(k.ID), 2)
		cache, models := &tokens.Cache{}, &modelCache{}
		transcripts := h.transcriptRows()
		seen := map[string]bool{}
		for poll := 1; poll <= 14; poll++ {
			asks := poll%4 < 2
			text := "Done."
			if asks {
				text = "Shall I go on?"
			}
			said := h.say(t, text)
			got := h.poll(cache, models)
			if used := cache.Used(turnTranscripts) + cache.Used(turnPrograms); used > maxAllReads || cache.Used(turnTranscripts) > maxTokenReads {
				t.Errorf("mostly %s: %d files read in one poll", k.Name, used)
			}
			for _, row := range h.rows() {
				fig, ok := got.figs[row]
				if !ok || got.models[row] == "" && transcripts[row] {
					if seen[row] || poll > 5 {
						t.Errorf("mostly %s: poll %d, %s is blank (read before: %v)", k.Name, poll, row, seen[row])
					}
					continue
				}
				seen[row] = true
				if !transcripts[row] {
					continue
				}
				if fig.Tokens < 1000*(said-2) {
					t.Errorf("mostly %s: poll %d, %s shows what it said %d polls ago", k.Name, poll, row, said-fig.Tokens/1000)
				}
				if asks && !fig.Asked && !got.wait[row] {
					t.Errorf("mostly %s: poll %d, %s asked and nothing says so", k.Name, poll, row)
				}
				if !got.wait[row] && fig.Tokens != 1000*said {
					t.Errorf("mostly %s: poll %d, %s is not marked as waiting and shows %d", k.Name, poll, row, fig.Tokens)
				}
			}
		}
	}
}

func TestOpeningAnAgentBesideArborKeepsItsFiguresAtSixty(t *testing.T) {
	arbor := time.Now().Add(-48 * time.Hour)
	for _, k := range programs.All() {
		h := newManyDesk(t, sixtyMostly(k.ID), 2)
		for _, panes := range [][]CodexPane{h.codex, h.basic} {
			for i := range panes {
				panes[i].proc = 7000 + i
			}
		}
		cache, models := &tokens.Cache{}, &modelCache{}
		for range 5 {
			h.poll(cache, models)
		}
		h.active = map[string]int64{}
		poll := func(what, row string) {
			h.say(t, "Shall I go on?")
			at := time.Now().Unix() + 5
			for _, r := range h.rows() {
				h.active[r] = at
			}
			for _, panes := range [][]CodexPane{h.codex, h.basic} {
				for i := range panes {
					panes[i].Active = at
				}
			}
			got := h.poll(cache, models)
			if _, ok := got.figs[row]; !ok {
				t.Errorf("mostly %s: %s is blank %s", k.Name, row, what)
			}
		}
		for _, panes := range [][]CodexPane{h.codex, h.basic} {
			for i := range panes {
				p := &panes[i]
				of := programs.ByRuntime(p.Runtime)
				if of.ID == programs.IDMuse {
					continue
				}
				own := p.Created
				p.Created = arbor
				poll("once it is open beside Arbor", of.RowKey(p.Name))
				p.Created = own
				poll("once it is put back", of.RowKey(p.Name))
			}
		}
	}
}

func TestAWindowThatChangedIsReadBeforeSixtyOthers(t *testing.T) {
	h := newManyDesk(t, map[string]int{programs.IDClaudeCode: 30, programs.IDCodex: 30}, 2)
	cache, models := &tokens.Cache{}, &modelCache{}
	h.poll(cache, models)
	h.poll(cache, models)
	rows := []string{programs.ClaudeKey(h.sessions[29].ID), programs.CodexKey(h.codex[29].Name)}
	h.active = map[string]int64{}
	for _, row := range h.rows() {
		h.active[row] = 1
	}
	for _, row := range rows {
		h.active[row] = time.Now().Unix() + 5
	}
	h.say(t, "Shall I go on?")
	got := h.poll(cache, models)
	for _, row := range rows {
		if !got.figs[row].Asked || got.wait[row] {
			t.Errorf("%s: its window changed and the next poll says %+v, waits %v", row, got.figs[row], got.wait[row])
		}
	}
}

func TestAWaitingRowShowsNothingOfTheProcessBefore(t *testing.T) {
	h := newManyDesk(t, map[string]int{programs.IDClaudeCode: 30, programs.IDCodex: 30, programs.IDGrok: 30}, 2)
	cache, models := &tokens.Cache{}, &modelCache{}
	for range 5 {
		h.poll(cache, models)
	}
	for i := range h.sessions {
		h.sessions[i].PID = 5000 + i
	}
	for _, panes := range [][]CodexPane{h.codex, h.basic} {
		for i := range panes {
			panes[i].PaneID = fmt.Sprintf("%%9%d", i)
		}
	}
	said := h.say(t, "Done.")
	got := h.poll(cache, models)
	waits := 0
	for row := range h.transcriptRows() {
		if !got.wait[row] {
			continue
		}
		waits++
		if fig, ok := got.figs[row]; ok || got.models[row] != "" {
			t.Errorf("%s was not read since its process is new and shows %+v (now %d)", row, fig, 1000*said)
		}
	}
	grok := 0
	for _, p := range h.basic {
		if _, ok := got.figs[programs.ByRuntime(p.Runtime).RowKey(p.Name)]; ok {
			grok++
		}
	}
	if waits != 28 || grok != 8 {
		t.Errorf("%d transcripts wait, want 28; %d Grok Build rows show a figure, want the 8 read", waits, grok)
	}
}

func TestAnAgentThatStoppedIsReadBeforeSixtyAtWork(t *testing.T) {
	h := newManyDesk(t, map[string]int{programs.IDClaudeCode: 30, programs.IDCodex: 30}, 2)
	cache, models := &tokens.Cache{}, &modelCache{}
	h.poll(cache, models)
	h.poll(cache, models)
	for i := range h.sessions {
		h.sessions[i].State = claudecode.StateWorking
	}
	for i := range h.codex {
		h.codex[i].State = CodexWorking
	}
	h.sessions[29].State, h.codex[29].State = claudecode.StateIdle, CodexIdle
	h.say(t, "Shall I go on?")
	got := h.poll(cache, models)
	for _, row := range []string{programs.ClaudeKey(h.sessions[29].ID), programs.CodexKey(h.codex[29].Name)} {
		if !got.figs[row].Asked {
			t.Errorf("%s asked and stopped, and the first poll says %+v", row, got.figs[row])
		}
	}
}

func TestTheQuietCheckReachesEveryoneOfSixty(t *testing.T) {
	desk, _ := fakeTmuxDesk(t, "")
	m, _, _, _ := newState(t)
	names := map[string]bool{}
	m.agents.TmuxNames, m.agents.TmuxPanes = map[string]string{}, map[string]string{}
	for _, k := range programs.All() {
		for i := range 10 {
			name, pane := fmt.Sprintf("%s-%d", k.ID, i), fmt.Sprintf("%%%d", len(names)+1)
			names[name] = true
			p := CodexPane{Name: name, State: CodexWorking, PaneID: pane, Runtime: k.Runtime}
			switch {
			case k.IsClaudeCode():
				m.agents.Sessions = append(m.agents.Sessions, claudecode.Session{ID: name, State: claudecode.StateWorking})
				m.agents.TmuxNames[name], m.agents.TmuxPanes[name] = name, pane
			case k.IsOpenCode():
				m.agents.OpenCodePanes = append(m.agents.OpenCodePanes, p)
			case k.Limited():
				m.agents.BasicPanes = append(m.agents.BasicPanes, p)
			default:
				m.agents.CodexPanes = append(m.agents.CodexPanes, p)
			}
		}
	}
	targets := QuietTargets(m.agents.Sessions, m.agents.TmuxNames, m.agents.TmuxPanes, "", "", append(append(m.agents.CodexPanes, m.agents.OpenCodePanes...), m.agents.BasicPanes...))
	if len(targets) != 60 {
		t.Fatalf("%d targets", len(targets))
	}
	now := time.Now()
	m.agents.QuietAfter, m.agents.Now = 20*time.Minute, func() time.Time { return now }
	events := 0
	for check := range 8 {
		if check == 4 {
			now = now.Add(time.Hour)
		}
		res := AskQuiet(context.Background(), desk, true, targets)
		if len(res.Prints) > maxQuietReads {
			t.Errorf("%d screens read in one check", len(res.Prints))
		}
		events += len(m.ApplyQuiet(res, now))
	}
	for name := range names {
		if track := m.agents.Quiet[name]; track == nil || !track.Marked {
			t.Errorf("%s stood still for an hour and is not marked quiet", name)
		}
	}
	if events != 60 {
		t.Errorf("%d notices, want one each", events)
	}
}
