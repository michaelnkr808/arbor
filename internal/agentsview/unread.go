package agentsview

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

type UnreadWhy int

const (
	UnreadNone UnreadWhy = iota
	UnreadLater
	UnreadLost
)

func unreadRows(cache *tokens.Cache, sessions []claudecode.Session, targets []tokenTarget, codex, others []CodexPane, ofPrograms []programTarget, figs map[string]tokens.Figure, later map[string]bool) map[string]UnreadWhy {
	out := map[string]UnreadWhy{}
	for _, s := range sessions {
		out[programs.ClaudeKey(s.ID)] = UnreadLost
	}
	for _, p := range codex {
		out[programs.CodexKey(p.Name)] = UnreadLost
	}
	for _, p := range others {
		out[programs.ByRuntime(p.Runtime).RowKey(p.Name)] = UnreadLost
	}
	for _, t := range targets {
		switch {
		case t.Later && !t.Had:
			out[t.Key] = UnreadLater
		case !t.Later && t.Many != nil && t.path(cache) == "" && t.Many():
		default:
			delete(out, t.Key)
		}
	}
	for _, t := range ofPrograms {
		_, read := figs[t.Key]
		switch {
		case later[t.Key]:
			out[t.Key] = UnreadLater
		case t.OpenCode && t.Shared && t.Session == "" && !read:
		default:
			delete(out, t.Key)
		}
	}
	return out
}

type seenWords struct {
	text string
	at   time.Time
}

func (a *agentsState) seeWords() {
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	for key, text := range a.Last {
		if a.lastSeen[key].text == text {
			continue
		}
		if a.lastSeen == nil {
			a.lastSeen = map[string]seenWords{}
		}
		a.lastSeen[key] = seenWords{text: text, at: now()}
	}
}
