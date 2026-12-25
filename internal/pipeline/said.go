package pipeline

import (
	"strings"
	"time"
)

type SaidKind int

const (
	SaidNothing SaidKind = iota
	SaidAsks
	SaidWords
	SaidTask
	SaidUnread
)

type Said struct {
	Kind    SaidKind
	Text    string
	At      time.Time
	From    string
	Exact   bool
	Choices int
}

type Ask struct {
	Text    string
	Choices int
}

func (a Ask) said(at time.Time) Said {
	return Said{Kind: SaidAsks, Text: a.Text, At: at, Exact: true, Choices: a.Choices}
}

func SaidBy(m TeamMember) Said {
	if m.Agent.State == StateNeedsYou && has(m.Asked.Text) {
		return m.Asked.said(m.AsksAt)
	}
	if m.Agent.State == StateNeedsYou && has(m.Asks) {
		return Said{Kind: SaidAsks, Text: m.Asks, At: m.AsksAt}
	}
	words := m.Last.At
	if m.Recap.At.After(words) {
		words = m.Recap.At
	}
	handed, spoke := newestHanded(m), has(m.Recap.Text) || has(m.Last.Text)
	if spoke && !words.IsZero() && handed.At.After(words) {
		return handed
	}
	recap := has(m.Recap.Text) && (!has(m.Last.Text) || !m.Last.At.After(m.Recap.At))
	switch {
	case recap:
		return Said{Kind: SaidWords, Text: m.Recap.Text, At: m.Recap.At}
	case has(m.Last.Text):
		return Said{Kind: SaidWords, Text: m.Last.Text, At: m.Last.At}
	case has(m.Task):
		return Said{Kind: SaidTask, Text: m.Task}
	case has(m.Given):
		return Said{Kind: SaidTask, Text: m.Given}
	}
	switch {
	case has(handed.Text):
		return handed
	case has(m.Unread):
		return Said{Kind: SaidUnread, Text: m.Unread}
	}
	return Said{}
}

const sameMessage = time.Minute

func GotBy(m TeamMember) TeamLine {
	said, since := SaidBy(m), time.Time{}
	switch said.Kind {
	case SaidAsks:
		return TeamLine{}
	case SaidWords:
		if since = said.At; since.IsZero() {
			since = m.LastSeen
		}
		if since.IsZero() {
			return TeamLine{}
		}
	case SaidTask:
		if !said.At.IsZero() {
			since = said.At.Add(sameMessage)
		}
	case SaidNothing, SaidUnread:
	}
	if !has(m.Got.Text) || !m.Got.At.After(since) {
		return TeamLine{}
	}
	return m.Got
}

func newestHanded(m TeamMember) Said {
	var given TeamHandoff
	for _, h := range m.Handoffs {
		if !h.Out && has(h.Text) && (given.Text == "" || h.At.After(given.At)) {
			given = h
		}
	}
	if given.Text == "" {
		return Said{}
	}
	s := Said{Kind: SaidTask, Text: given.Text, At: given.At}
	if m.Agent.Role == "lead" {
		s.From = given.Other
	}
	return s
}

func has(s string) bool { return strings.TrimSpace(s) != "" }
