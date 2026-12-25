package agentsview

import (
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

// This file is the token figures of the Agents view: each
// agent's context size, and a mark when its prompt cache is probably cold.
//
// The idea in plain words: Claude Code and Codex already write the size of
// their last prompt into their own session files. Once per poll, in the poll's
// goroutine and never on the UI thread, Arbor reads the small tail of those
// files (internal/tokens), only for agents it lists by id, and the rows just
// show what came back. Nothing is written and no model is asked. A file that
// cannot be read reliably leaves the row without a figure.

const (
	maxTokenReads   = 32
	maxAllReads     = 40
	turnTranscripts = "transcripts"
	turnPrograms    = "programs"
)

// tokenTarget is one agent whose file is read: the row key, and how to find and
// read its file.
type tokenTarget struct {
	Key   string
	Conv  string
	Path  func() string
	Codex bool
	// TextOnly reads the last message and no figure: the row of a terminal
	// session carries no token mark, as before.
	TextOnly bool
	Fresh    bool
	Who      string
	Idle     bool
	Active   int64
	Later    bool
	Had      bool
	Last     string
	Many     func() bool
}

func inTurn(cache *tokens.Cache, targets []tokenTarget) []tokenTarget {
	out := slices.Clone(targets)
	wants := make([]tokens.Want, len(out))
	for i := range out {
		t := &out[i]
		looked, who := true, t.Who
		if t.Fresh {
			t.Last = t.Path()
			who += "\x00" + t.Last
		} else {
			t.Last, looked = cache.Found(t.cacheKey())
		}
		wants[i] = tokens.Want{Key: t.cacheKey(), Who: who, New: !looked || cache.NewAt(t.Last), Idle: t.Idle, Active: t.Active}
	}
	places := cache.Turns(turnTranscripts, wants, maxTokenReads)
	for i := range out {
		p := places[wants[i].Key]
		out[i].Later, out[i].Had = !p.Due, p.Had
	}
	return out
}

func withActivity(targets []tokenTarget, active map[string]int64) []tokenTarget {
	for i := range targets {
		if at := active[targets[i].Key]; at > 0 {
			targets[i].Active = at
		}
	}
	return targets
}

func claudeActivity(active map[string]int64) map[string]int64 {
	out := map[string]int64{}
	for id, at := range active {
		out[programs.ClaudeKey(id)] = at
	}
	return out
}

func waitingRows(targets []tokenTarget) map[string]bool {
	out := map[string]bool{}
	for _, t := range targets {
		if t.Later {
			out[t.Key] = true
		}
	}
	return out
}

func (t tokenTarget) path(cache *tokens.Cache) string {
	if t.Fresh {
		return t.Path()
	}
	return cache.Path(t.cacheKey(), t.Path)
}

func (t tokenTarget) cacheKey() string { return t.Key + "\x00" + t.Conv }

// tokenTargets picks the agents to read: Claude sessions that are Arbor's (in
// tmux or background) with figure and message, the user's own terminal sessions
// for their last message only (read-only, nothing marked on the row), and the
// Codex agents in tmux.
func tokenTargets(home, codex string, sessions []claudecode.Session, names map[string]string, panes []CodexPane, own ...map[string]string) []tokenTarget {
	var out []tokenTarget
	for _, s := range sessions {
		if s.SessionID == "" {
			continue
		}
		textOnly := names[s.ID] == ""
		dir := claudeSessionDir(home, s.Cwd)
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, s.SessionID+".jsonl")
		out = append(out, tokenTarget{Key: programs.ClaudeKey(s.ID), Path: func() string { return path }, TextOnly: textOnly, Who: s.SessionID + "\x00" + strconv.Itoa(s.PID), Idle: s.State != claudecode.StateWorking})
	}
	inFolder := map[string]int{}
	for _, p := range panes {
		if p.Path != "" {
			inFolder[realDir(p.Path)]++
		}
	}
	for _, p := range panes {
		if p.Path == "" {
			continue
		}
		id := ""
		if len(own) > 0 {
			id = own[0][p.Name]
		}
		t := tokenTarget{Key: programs.CodexKey(p.Name), Codex: true, Who: p.who(), Idle: p.State != CodexWorking, Active: p.Active}
		switch {
		case id != "":
			t.Conv = id
			t.Path = func() string { return codexcli.ThreadFile(codex, id, p.Path) }
		case !p.resumes && inFolder[realDir(p.Path)] == 1:
			t.Conv = p.who()
			t.Fresh = true
			t.Path = sync.OnceValue(func() string { return codexOnlyThread(codex, p.Path, p.conversationSince()).Path })
			t.Many = func() bool { return len(codexThreadsIn(codex, p.Path, p.conversationSince())) > 1 }
		default:
			continue
		}
		out = append(out, t)
	}
	return out
}

// readFiles reads the figure of every target, and its agent's last message from
// the same file (the tail only), through the cache so a file that has not
// changed is not read again. A message that cannot be read is left out. It
// runs in the poll's goroutine.
func readFiles(cache *tokens.Cache, targets []tokenTarget) (map[string]tokens.Figure, map[string]string) {
	out := map[string]tokens.Figure{}
	last := map[string]string{}
	paths, keys := map[string]bool{}, map[string]bool{}
	for _, t := range targets {
		keys[t.cacheKey()] = true
		if t.Later {
			paths[t.Last] = true
			if fig, ok := cache.LastFigure(t.Last); ok && t.Had && !t.TextOnly {
				out[t.Key] = fig
			}
			if text, ok := cache.LastText(t.Last); ok && t.Had {
				last[t.Key] = clipLast(text)
			}
			continue
		}
		path := t.path(cache)
		if path == "" {
			continue
		}
		paths[path] = true
		read := tokens.ReadClaude
		if t.Codex {
			read = readCodexAsked
		}
		if fig, ok := cache.Figure(path, read); ok && !t.TextOnly {
			out[t.Key] = fig
		}
		readText := tokens.LastClaudeSaid
		if t.Codex {
			readText = tokens.LastCodexSaid
		}
		if text, _, ok := cache.Said(path, readText); ok {
			last[t.Key] = clipLast(text)
		}
	}
	cache.Keep(paths, keys)
	return out, last
}

func readCodexAsked(path string) (tokens.Figure, bool) {
	fig, ok := tokens.ReadCodex(path)
	fig.Asked = tokens.CodexAsked(path)
	return fig, ok || fig.Asked
}

// markTokens puts an agent's figure on its row: the count or percentage, the
// "compacted" note, or the cold mark. No figure, nothing on the row.
func (m *State) markTokens(row *Row) {
	if name := m.agents.Models[row.Key]; name != "" {
		row.ShownModel = name
	}
	if said := m.agents.ModelsSaid[row.Key]; said != "" {
		row.ShownModel = said
	}
	fig, ok := m.agents.Tokens[row.Key]
	if !ok {
		return
	}
	if fig.Tokens > 0 || !fig.Asked {
		row.Context = fig.Text()
	}
	row.Compacted = fig.Compacted
	row.Cold = fig.Cold(m.QuietNow(time.Time{}))
	// An idle agent whose last message asked something probably waits for you.
	// It is a guess, so it is shown as "asked?" and never as "needs you".
	markAsked(row, fig.Asked)
}

func markAsked(row *Row, asked bool) {
	if asked && row.Rank == RankIdle && !row.Dim && !row.Warn {
		row.Asked, row.State = true, "asked?"
	}
}

func (m *State) AskedYou(key string) bool {
	if m.agents.Tokens[key].Asked {
		return true
	}
	return slices.ContainsFunc(m.agents.BasicPanes, func(p CodexPane) bool {
		return p.Asked && p.State == CodexIdle && programs.ByRuntime(p.Runtime).RowKey(p.Name) == key
	})
}
