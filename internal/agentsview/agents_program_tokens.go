package agentsview

import (
	"cmp"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
	Session  string
	Shared   bool
	Taken    []string
	Title    string
	Who      string
	Idle     bool
	Active   int64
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
		sessions := seen.sessionsOf(openCode)
		outside := seen.outsideSessions(ours)
		for _, p := range openCode {
			if p.Path == "" || p.Created.IsZero() {
				continue
			}
			dir := realDir(p.Path)
			shared := folders[dir] != 1 || seen.outsider(dir, ours)
			session := sessions[p.Name]
			title := seen.titles[p.PaneID]
			if shared && session == "" && !tokens.OpenCodeShowsSession(title) {
				continue
			}
			out = append(out, programTarget{Key: oc.RowKey(p.Name), DB: tokens.OpenCodeDB(home), Dir: p.Path, Since: p.Created, OpenCode: true,
				Session: session, Shared: shared, Taken: seen.takenFrom(p.Name, sessions, outside), Title: title})
		}
	}
	agy := agycli.Home(home)
	for _, p := range basic {
		k := programs.ByRuntime(p.Runtime)
		if k.IsGrok() && conversationOf != nil {
			if id := conversationOf(p.Name); tmuxdesk.NamedSessionID(k, id) {
				out = append(out, programTarget{Key: k.RowKey(p.Name), DB: tokens.GrokUsageFile(home, id), Grok: true, Who: p.who(), Idle: p.State != CodexWorking, Active: p.Active})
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
		out = append(out, programTarget{Key: k.RowKey(p.Name), DB: filepath.Join(agy, "conversations", id+".db"), Who: p.who(), Idle: p.State != CodexWorking, Active: p.Active})
	}
	return out
}

type programRead struct {
	key, stamp string
	rows       []string
	agents     []tokens.OpenCodeAgent
	want       tokens.Want
	read       func() map[int]tokens.Figure
}

func oneFigure(read func(string) (tokens.Figure, bool), path string) func() map[int]tokens.Figure {
	return func() map[int]tokens.Figure {
		if fig, ok := read(path); ok {
			return map[int]tokens.Figure{0: fig}
		}
		return nil
	}
}

func readPrograms(cache *tokens.Cache, targets []programTarget) map[string]tokens.Figure {
	figs, _ := readProgramsInTurn(cache, targets)
	return figs
}

func readProgramsInTurn(cache *tokens.Cache, targets []programTarget) (map[string]tokens.Figure, map[string]bool) {
	later := map[string]bool{}
	var reads []*programRead
	byDB := map[string]*programRead{}
	for _, t := range targets {
		if t.Grok {
			reads = append(reads, &programRead{key: "grok\x00" + t.DB, stamp: grokStamp(t.DB), rows: []string{t.Key}, want: tokens.Want{Who: t.Who, Idle: t.Idle, Active: t.Active}, read: oneFigure(tokens.ReadGrokSession, t.DB)})
			continue
		}
		if !t.OpenCode {
			reads = append(reads, &programRead{key: "agy\x00" + t.DB, stamp: sqlread.Stamp(t.DB), rows: []string{t.Key}, want: tokens.Want{Who: t.Who, Idle: t.Idle, Active: t.Active}, read: oneFigure(tokens.ReadAntigravity, t.DB)})
			continue
		}
		g := byDB[t.DB]
		if g == nil {
			g = &programRead{key: "opencode\x00" + t.DB, stamp: sqlread.Stamp(t.DB), want: tokens.Want{Always: true}}
			g.read = func() map[int]tokens.Figure { return tokens.ReadOpenCode(t.DB, g.agents) }
			byDB[t.DB] = g
			reads = append(reads, g)
		}
		a := tokens.OpenCodeAgent{Dir: t.Dir, Since: t.Since, Session: t.Session, Shared: t.Shared, Taken: t.Taken, Title: t.Title}
		g.rows, g.agents = append(g.rows, t.Key), append(g.agents, a)
		if g.stamp != "" {
			g.stamp = strings.Join([]string{g.stamp, a.Dir, a.Since.UTC().Format(time.RFC3339Nano), a.Session, strconv.FormatBool(a.Shared), strings.Join(a.Taken, " "), a.Title}, "\x00")
		}
	}
	keys := map[string]bool{}
	wants := make([]tokens.Want, len(reads))
	for i, r := range reads {
		keys[r.key] = true
		wants[i] = r.want
		wants[i].Key, wants[i].New = r.key, cache.NewStamp(r.key, r.stamp)
	}
	places := cache.Turns(turnPrograms, wants, min(maxTokenReads, maxAllReads-cache.Used(turnTranscripts)))
	out := map[string]tokens.Figure{}
	for _, r := range reads {
		var figs map[int]tokens.Figure
		if p := places[r.key]; p.Due {
			figs = cache.Stored(r.key, r.stamp, r.read)
		} else if p.Had {
			figs = cache.LastStored(r.key)
		} else {
			for _, row := range r.rows {
				later[row] = true
			}
		}
		for i, row := range r.rows {
			if fig, ok := figs[i]; ok {
				out[row] = fig
			}
		}
	}
	cache.KeepStored(keys)
	return out, later
}

func grokStamp(usage string) string {
	used, said := sqlread.Stamp(usage), sqlread.Stamp(tokens.GrokSessionFile(usage))
	if used == "" && said == "" {
		return ""
	}
	return used + "\x00" + said
}

func mergePrograms(figs, into map[string]tokens.Figure, models map[string]string) {
	for key, fig := range figs {
		if fig.Tokens <= 0 && fig.Spent == (tokens.Spent{}) {
			continue
		}
		into[key] = fig
		if fig.Model != "" {
			models[key] = fig.Model
		}
	}
}

type seenSize struct {
	who, session, shown, size string
	turn                      time.Time
}

type sizeMemo struct {
	mu   sync.Mutex
	seen map[string]seenSize
}

func (m *sizeMemo) keep(panes []CodexPane, conversationOf func(string) string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := map[string]seenSize{}
	for i, p := range panes {
		k := programs.ByRuntime(p.Runtime)
		if !k.ScreenSize {
			continue
		}
		key := k.RowKey(p.Name)
		now := seenSize{who: p.who(), session: conversationOf(p.Name), shown: p.shown, size: p.size, turn: p.turn}
		was := m.seen[key]
		same := was.who == now.who && was.session == now.session && (was.shown == "" || now.shown == "" || was.shown == now.shown)
		if same && now.size == "" && !now.turn.After(was.turn) {
			now.size, panes[i].size = was.size, was.size
		}
		if same {
			now.shown = cmp.Or(now.shown, was.shown)
			if was.turn.After(now.turn) {
				now.turn = was.turn
			}
		}
		if now.size != "" {
			next[key] = now
		}
	}
	m.seen = next
}

func markTurns(panes []CodexPane, figs map[string]tokens.Figure) {
	for i, p := range panes {
		panes[i].turn = figs[programs.ByRuntime(p.Runtime).RowKey(p.Name)].LastActive
	}
}

func mergeScreenSizes(panes []CodexPane, into map[string]tokens.Figure) {
	for _, p := range panes {
		if used, ok := tokens.ParseCount(p.size); ok {
			key := programs.ByRuntime(p.Runtime).RowKey(p.Name)
			fig := into[key]
			fig.Tokens = used
			into[key] = fig
		}
	}
}

func mergeProgramTimes(figs map[string]tokens.Figure, into map[string]time.Time) {
	for key, fig := range figs {
		if fig.Model != "" && !fig.LastActive.IsZero() {
			into[key] = fig.LastActive
			if !fig.ModelAt.IsZero() {
				into[key] = fig.ModelAt
			}
		}
	}
}

func mergeProgramOf(figs map[string]tokens.Figure, targets []programTarget, into map[string]modelOf, read time.Time) {
	for _, t := range targets {
		if t.OpenCode {
			into[t.Key] = modelOf{conversation: figs[t.Key].Conversation, began: figs[t.Key].Began, read: read}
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

func lastTimes(cache *tokens.Cache, targets []tokenTarget, last map[string]string, figs map[string]tokens.Figure) map[string]time.Time {
	out := map[string]time.Time{}
	for _, t := range targets {
		path := t.Last
		if !t.Later {
			path = t.path(cache)
		}
		if at := cache.LastSaidAt(path); last[t.Key] != "" && !at.IsZero() {
			out[t.Key] = at
		}
	}
	for key, fig := range figs {
		if last[key] != "" && !fig.LastAt.IsZero() {
			out[key] = fig.LastAt
		}
	}
	return out
}

func (m *State) UsageOf(key string) string {
	return m.agents.Tokens[key].Spent.Text()
}
