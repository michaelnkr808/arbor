package agentsview

import (
	"path/filepath"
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

// maxTokenTargets caps how many files are read per poll.
const maxTokenTargets = 32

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
		out = append(out, tokenTarget{Key: programs.ClaudeKey(s.ID), Path: func() string { return path }, TextOnly: textOnly})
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
		t := tokenTarget{Key: programs.CodexKey(p.Name), Codex: true}
		switch {
		case id != "":
			t.Conv = id
			t.Path = func() string { return codexcli.ThreadFile(codex, id, p.Path) }
		case inFolder[realDir(p.Path)] == 1:
			t.Conv = p.PaneID + " " + p.Created.String()
			t.Fresh = true
			t.Path = sync.OnceValue(func() string { return codexOnlyThread(codex, p.Path, p.Created).Path })
		default:
			continue
		}
		out = append(out, t)
	}
	if len(out) > maxTokenTargets {
		out = out[:maxTokenTargets]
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
		readText := tokens.LastClaudeText
		if t.Codex {
			readText = tokens.LastCodexText
		}
		if text, ok := cache.Text(path, readText); ok {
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
	if fig.Asked && row.Rank == RankIdle && !row.Dim && !row.Warn {
		row.Asked, row.State = true, "asked?"
	}
}
