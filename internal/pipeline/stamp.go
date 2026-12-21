package pipeline

import (
	"strconv"
	"strings"
	"time"
)

type StampKind int

const (
	StampReview StampKind = iota + 1
	StampTest
	StampChecks
	StampReady
)

type Outcome int

const (
	OutcomeNotSaid Outcome = iota
	OutcomeClean
	OutcomeFindings
	OutcomePassed
	OutcomeFailed
)

type Stamp struct {
	Kind    StampKind
	Number  int
	Commit  string
	Outcome Outcome
}

const (
	StampMaxLine  = 200
	FullCommitLen = 40
	shortCommit   = 4
)

func ParseStamp(body string) (Stamp, bool) {
	line := body
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSuffix(line, "\r")
	if len(line) > StampMaxLine {
		return Stamp{}, false
	}
	word, rest, ok := strings.Cut(line, " #")
	if !ok {
		return Stamp{}, false
	}
	var s Stamp
	switch asciiLower(word) {
	case "review":
		s.Kind = StampReview
	case "test":
		s.Kind = StampTest
	case "checks":
		s.Kind = StampChecks
	case "ready":
		s.Kind = StampReady
	default:
		return Stamp{}, false
	}
	num, rest, ok := strings.Cut(rest, " at ")
	if !ok || num == "" || len(num) > 9 || num[0] == '0' || !allIn(num, "0123456789") {
		return Stamp{}, false
	}
	s.Number, _ = strconv.Atoi(num)
	commit, said, hasOutcome := strings.Cut(rest, ": ")
	if len(commit) < shortCommit || len(commit) > FullCommitLen || !allIn(commit, "0123456789abcdefABCDEF") {
		return Stamp{}, false
	}
	s.Commit = asciiLower(commit)
	if !hasOutcome {
		return s, true
	}
	switch said = asciiLower(said); {
	case s.Kind == StampReview || s.Kind == StampTest:
		switch said {
		case "clean":
			s.Outcome = OutcomeClean
		case "findings":
			s.Outcome = OutcomeFindings
		default:
			return Stamp{}, false
		}
	case s.Kind == StampChecks:
		switch said {
		case "passed":
			s.Outcome = OutcomePassed
		case "failed":
			s.Outcome = OutcomeFailed
		default:
			return Stamp{}, false
		}
	default:
		return Stamp{}, false
	}
	return s, true
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

func allIn(s, set string) bool {
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(set, s[i]) < 0 {
			return false
		}
	}
	return true
}

type Use int

const (
	Placed Use = iota
	CannotPlace
	Unreadable
)

type Why int

const (
	WhyNone Why = iota
	WhyOutsideAuthor
	WhyWrongNumber
	WhyShortCommit
	WhyNotInPull
)

type Report struct {
	Stamp
	At  time.Time
	Use Use
	Why Why
}

type GHComment struct {
	AuthorAssociation string    `json:"authorAssociation"`
	Body              string    `json:"body"`
	CreatedAt         time.Time `json:"createdAt"`
}

func Trusted(association string) bool {
	switch association {
	case "OWNER", "MEMBER", "COLLABORATOR":
		return true
	}
	return false
}

func ReadComment(c GHComment, number int, inPull map[string]bool) Report {
	s, ok := ParseStamp(c.Body)
	if !ok {
		return Report{At: c.CreatedAt, Use: Unreadable}
	}
	r := Report{Stamp: s, At: c.CreatedAt, Use: CannotPlace}
	switch {
	case !Trusted(c.AuthorAssociation):
		r.Why = WhyOutsideAuthor
	case s.Number != number:
		r.Why = WhyWrongNumber
	case len(s.Commit) != FullCommitLen:
		r.Why = WhyShortCommit
	case !inPull[s.Commit]:
		r.Why = WhyNotInPull
	default:
		r.Use = Placed
	}
	return r
}
