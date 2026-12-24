package main

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	unreadLife   = time.Minute
	unreadNoteID = "note:unread:" + claudeProgramWord
)

var claudeFirstTry, claudeSecondTry = 15 * time.Second, 2 * time.Second

type claudeUnread struct {
	why string
	at  time.Time
}

func (f *agentFinder) noteUnread(why string, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unread = claudeUnread{why, now}
}

func (f *agentFinder) lastUnread(now time.Time) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if now.Sub(f.unread.at) >= unreadLife {
		return ""
	}
	return f.unread.why
}

func (f *agentFinder) lookedSince(now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return now.Sub(f.unread.at) < unreadLife
}

func claudeUnreadText(why string) string {
	if why == "" {
		return ""
	}
	return "Claude Code's running agents couldn't be read: " + why
}

func claudeDoubt(h *agentsview.Headless) string {
	if why := h.ClaudeListErr(); why != "" || !h.ClaudeListEmpty() {
		return claudeUnreadText(why)
	}
	return guessedNoneText(agentPrograms.guessed())
}

func guessedNoneText(at string) string {
	if at == "" {
		return ""
	}
	return "Arbor can't tell whether Claude Code agents are running (your login shell gave no answer, so Arbor asked the claude it found at " + at + ", which listed none)"
}

func guessedDoubt() string {
	at, now := agentPrograms.guessed(), time.Now()
	if at == "" || agentPrograms.lookedSince(now) {
		return ""
	}
	c := claudecode.New()
	c.Timeout = claudeFirstTry
	sessions, err := c.List(context.Background(), claudecode.ListOptions{All: true})
	why := ""
	switch {
	case err != nil:
		why = claudeUnreadText(common.ClaudeErrorText(err))
	case len(sessions) == 0:
		why = guessedNoneText(at)
	}
	agentPrograms.noteUnread(why, time.Now())
	return why
}

func otherProgramHere(rows []agentsview.HeadlessRow) bool {
	for _, r := range rows {
		if a, ok := r.ListAgent(); ok && notClaudeCode(programs.ByProgram(a.Program)) {
			return true
		}
	}
	return slices.ContainsFunc(programs.All(), func(k programs.Kind) bool { return notClaudeCode(k) && k.OnPath(nil) })
}

func lookAtAgents(ctx context.Context, h *agentsview.Headless) (rows []agentsview.HeadlessRow, unseen string, err error) {
	h.HurryClaude(claudeFirstTry)
	if !h.Poll() {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, "", errors.New(couldNotListText)
	}
	select {
	case <-ctx.Done():
		return nil, "", ctx.Err()
	case <-time.After(reportSettle):
	}
	if h.ClaudeListErr() != "" {
		h.HurryClaude(claudeSecondTry)
	}
	h.Poll()
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	if err := panesUnknown(h); err != nil {
		return nil, "", err
	}
	rows = h.Rows()
	if why := h.PollErr(); why != "" && (h.ClaudeListErr() == "" || !h.PanesOK() || !otherProgramHere(rows)) {
		return nil, "", errors.New("could not list the Claude sessions: " + why)
	}
	agentPrograms.noteUnread(claudeDoubt(h), time.Now())
	return rows, programUnseen(claudeProgramWord), nil
}

func reportWithNote(s machines.Snapshot, why string) machines.Snapshot {
	if why == "" {
		return s
	}
	if slices.ContainsFunc(s.Rows, func(r machines.Row) bool { return r.Pane != "" && !notClaudeCode(programs.ByRuntime(r.Runtime)) }) {
		why += "; the ones listed are from the last time it answered"
	}
	note := machines.Row{ID: unreadNoteID, Header: true, Dim: true, Name: machines.Clean(why, machines.MaxString)}
	s.Rows = append([]machines.Row{note}, s.Rows[:min(len(s.Rows), machines.MaxRows-1)]...)
	return s
}
