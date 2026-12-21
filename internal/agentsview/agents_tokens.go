package agentsview

import (
	"path/filepath"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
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
	Path  func() string
	Codex bool
	// TextOnly reads the last message and no figure: the row of a terminal
	// session carries no token mark, as before.
	TextOnly bool
}

// tokenTargets picks the agents to read: Claude sessions that are Arbor's (in
// tmux or background) with figure and message, the user's own terminal sessions
// for their last message only (read-only, nothing marked on the row), and the
// Codex agents in tmux.
func tokenTargets(home, codex string, sessions []claudecode.Session, names map[string]string, panes []CodexPane) []tokenTarget {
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
	for _, p := range panes {
		if p.Path == "" {
			continue
		}
		out = append(out, tokenTarget{Key: programs.CodexKey(p.Name), Codex: true, Path: func() string {
			_, path := CodexThread(codex, p.Path)
			return path
		}})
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
		keys[t.Key] = true
		path := cache.Path(t.Key, t.Path)
		if path == "" {
			continue
		}
		paths[path] = true
		read := tokens.ReadClaude
		if t.Codex {
			read = tokens.ReadCodex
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
	row.Context = fig.Text()
	row.Compacted = fig.Compacted
	row.Cold = fig.Cold(m.QuietNow(time.Time{}))
	// An idle agent whose last message asked something probably waits for you.
	// It is a guess, so it is shown as "asked?" and never as "needs you".
	if fig.Asked && row.Rank == RankIdle && !row.Dim && !row.Warn && programs.IsClaudeKey(row.Key) {
		row.Asked, row.State = true, "asked?"
	}
}
