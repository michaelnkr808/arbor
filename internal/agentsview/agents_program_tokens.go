package agentsview

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/sqlread"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

type programTarget struct {
	Key      string
	DB       string
	Dir      string
	Since    time.Time
	OpenCode bool
	Grok     bool
}

func programTargets(home string, openCode, basic []CodexPane, conversationOf func(session string) string, seen *openCodeSeen) []programTarget {
	var out []programTarget
	if seen != nil {
		folders := map[string]int{}
		ours := map[int]bool{}
		for _, p := range openCode {
			if p.Path != "" {
				folders[realDir(p.Path)]++
			}
			if pid := seen.panes[p.PaneID]; p.PaneID != "" && pid > 1 {
				ours[pid] = true
			}
		}
		oc := programs.ByID(programs.IDOpenCode)
		for _, p := range openCode {
			if p.Path == "" || p.Created.IsZero() {
				continue
			}
			dir := realDir(p.Path)
			if folders[dir] != 1 || seen.outsider(dir, ours) {
				continue
			}
			out = append(out, programTarget{Key: oc.RowKey(p.Name), DB: tokens.OpenCodeDB(home), Dir: p.Path, Since: p.Created, OpenCode: true})
		}
	}
	agy := agycli.Home(home)
	for _, p := range basic {
		k := programs.ByRuntime(p.Runtime)
		if k.IsGrok() && conversationOf != nil {
			if id := conversationOf(p.Name); tmuxdesk.NamedSessionID(k, id) {
				out = append(out, programTarget{Key: k.RowKey(p.Name), DB: tokens.GrokUsageFile(home, id), Grok: true})
			}
			continue
		}
		if !k.IsAntigravity() || conversationOf == nil || p.Path == "" {
			continue
		}
		id := conversationOf(p.Name)
		if !agycli.IDShaped(id) || agycli.StandingOf(agy, id, p.Path) != codexcli.Alone {
			continue
		}
		out = append(out, programTarget{Key: k.RowKey(p.Name), DB: filepath.Join(agy, "conversations", id+".db")})
	}
	if len(out) > maxTokenTargets {
		out = out[:maxTokenTargets]
	}
	return out
}

func readPrograms(cache *tokens.Cache, targets []programTarget) map[string]tokens.Figure {
	out := map[string]tokens.Figure{}
	keys := map[string]bool{}
	type group struct {
		keys   []string
		agents []tokens.OpenCodeAgent
	}
	byDB := map[string]*group{}
	var order []string
	for _, t := range targets {
		if t.Grok {
			key := "grok\x00" + t.DB
			keys[key] = true
			figs := cache.Stored(key, sqlread.Stamp(t.DB), func() map[int]tokens.Figure {
				if fig, ok := tokens.ReadGrok(t.DB); ok {
					return map[int]tokens.Figure{0: fig}
				}
				return nil
			})
			if fig, ok := figs[0]; ok {
				out[t.Key] = fig
			}
			continue
		}
		if !t.OpenCode {
			key := "agy\x00" + t.DB
			keys[key] = true
			figs := cache.Stored(key, sqlread.Stamp(t.DB), func() map[int]tokens.Figure {
				if fig, ok := tokens.ReadAntigravity(t.DB); ok {
					return map[int]tokens.Figure{0: fig}
				}
				return nil
			})
			if fig, ok := figs[0]; ok {
				out[t.Key] = fig
			}
			continue
		}
		g := byDB[t.DB]
		if g == nil {
			g = &group{}
			byDB[t.DB] = g
			order = append(order, t.DB)
		}
		g.keys = append(g.keys, t.Key)
		g.agents = append(g.agents, tokens.OpenCodeAgent{Dir: t.Dir, Since: t.Since})
	}
	for _, db := range order {
		g := byDB[db]
		key := "opencode\x00" + db
		keys[key] = true
		stamp := sqlread.Stamp(db)
		if stamp != "" {
			parts := []string{stamp}
			for _, a := range g.agents {
				parts = append(parts, a.Dir, a.Since.UTC().Format(time.RFC3339Nano))
			}
			stamp = strings.Join(parts, "\x00")
		}
		figs := cache.Stored(key, stamp, func() map[int]tokens.Figure { return tokens.ReadOpenCode(db, g.agents) })
		for i, k := range g.keys {
			if fig, ok := figs[i]; ok {
				out[k] = fig
			}
		}
	}
	cache.KeepStored(keys)
	return out
}

func mergePrograms(figs, into map[string]tokens.Figure, models map[string]string) {
	for key, fig := range figs {
		into[key] = fig
		if fig.Model != "" {
			models[key] = fig.Model
		}
	}
}

func mergeProgramTimes(figs map[string]tokens.Figure, into map[string]time.Time) {
	for key, fig := range figs {
		if fig.Model != "" && !fig.LastActive.IsZero() {
			into[key] = fig.LastActive
		}
	}
}

func mergeProgramLast(figs map[string]tokens.Figure, into map[string]string) map[string]string {
	for key, fig := range figs {
		if text := clipLast(fig.Last); text != "" {
			if into == nil {
				into = map[string]string{}
			}
			into[key] = text
		}
	}
	return into
}

func (m *State) UsageOf(key string) string {
	return m.agents.Tokens[key].Spent.Text()
}
