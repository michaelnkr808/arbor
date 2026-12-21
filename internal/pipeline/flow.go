package pipeline

import (
	"sort"
	"time"
)

const (
	InReview    BlockID = "review"
	InFix       BlockID = "fix"
	InTest      BlockID = "test"
	InCheck     BlockID = "check"
	YourWord    BlockID = "your word"
	MergedToday BlockID = "merged today"
)

const (
	NoteNoTester = "not observed: no test seen here"
	StaleAfter   = 15 * time.Minute
	PullCap      = 100
)

type Known int

const (
	Seen Known = iota
	Reported
	Guessed
)

type EvidenceKind int

const (
	EvidenceCommit EvidenceKind = iota
	EvidenceReview
	EvidenceTest
	EvidenceChecks
	EvidenceReady
	EvidenceMerged
	EvidenceQuestion
	EvidenceReviewHelper
	EvidenceTestHelper
	EvidenceUnreadable
)

type Evidence struct {
	Kind    EvidenceKind
	Commit  string
	Outcome Outcome
	At      time.Time
	Known   Known
	Use     Use
	Why     Why
	OnHead  bool
}

type GHRef struct {
	Oid string `json:"oid"`
}

type GHReview struct {
	AuthorAssociation string    `json:"authorAssociation"`
	State             string    `json:"state"`
	SubmittedAt       time.Time `json:"submittedAt"`
	Commit            GHRef     `json:"commit"`
}

type GHCommit struct {
	Oid           string    `json:"oid"`
	CommittedDate time.Time `json:"committedDate"`
}

type GHCheck struct {
	Typename   string `json:"__typename"`
	Name       string `json:"name"`
	Context    string `json:"context"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"`
}

type GHPull struct {
	Number            int         `json:"number"`
	IsDraft           bool        `json:"isDraft"`
	HeadRefOid        string      `json:"headRefOid"`
	MergedAt          time.Time   `json:"mergedAt"`
	Commits           []GHCommit  `json:"commits"`
	Comments          []GHComment `json:"comments"`
	Reviews           []GHReview  `json:"reviews"`
	StatusCheckRollup []GHCheck   `json:"statusCheckRollup"`
}

type Helper struct {
	Test  bool
	Since time.Time
}

type Work struct {
	Pull       *GHPull
	GitHead    string
	Helpers    []Helper
	LeadAsks   bool
	LeadAsksAt time.Time
	NeedsYou   bool
}

type FlowFacts struct {
	GH   GH
	Now  time.Time
	Work []Work
}

type Verdict int

const (
	VerdictNone Verdict = iota
	VerdictDone
	VerdictFindings
	VerdictMixed
	VerdictNoOutcome
)

type KindVerdict struct {
	Verdict  Verdict
	Outcome  Outcome
	Reported bool
}

type Placement struct {
	Number      int
	Blocks      []BlockID
	From        []BlockID
	Reported    bool
	Guessed     bool
	Review      KindVerdict
	Test        KindVerdict
	Checks      KindVerdict
	ChecksSeen  bool
	R, T        int
	RReported   bool
	TReported   bool
	Capped      bool
	Loops       int
	HeadMoved   bool
	FromOldRead bool
	PRUnknown   bool
	Untested    bool
	History     []Evidence
}

type FlowBoard struct {
	Items       []Placement
	Tested      bool
	TestBox     string
	GitHubKnown bool
	Header      string
	Stale       bool
}

func PlaceFlow(f FlowFacts) FlowBoard {
	out := FlowBoard{GitHubKnown: ghKnown(f.GH)}
	out.Header, out.Stale = ghHeader(f.GH, f.Now)
	reads := make([]*pullRead, len(f.Work))
	for i, w := range f.Work {
		if out.GitHubKnown && w.Pull != nil {
			reads[i] = readPull(*w.Pull, w.GitHead)
			out.Tested = out.Tested || reads[i].tested
		}
	}
	for i, w := range f.Work {
		out.Items = append(out.Items, place(w, reads[i], out.Tested, f.GH))
	}
	if !out.Tested {
		out.TestBox = NoteNoTester
	}
	return out
}

func ghKnown(g GH) bool {
	switch g.Status {
	case GHOK:
		return true
	case GHUnreachable:
		return !g.GoodAt.IsZero()
	case GHNotRead, GHMissing, GHNotLogged:
	}
	return false
}

func ghHeader(g GH, now time.Time) (string, bool) {
	switch g.Status {
	case GHMissing:
		return "gh not installed", false
	case GHNotLogged:
		return "gh not logged in (gh auth login)", false
	case GHNotRead:
		return "not read yet", false
	case GHOK, GHUnreachable:
	}
	if g.GoodAt.IsZero() {
		return "not read yet", false
	}
	if now.Sub(g.GoodAt) > StaleAfter {
		return "GitHub " + Age(now, g.GoodAt) + " old", true
	}
	if a := Ago(now, g.GoodAt); a != "now" {
		return "GitHub read " + a, false
	}
	return "GitHub read just now", false
}

type pullRead struct {
	head     string
	moved    bool
	last     int
	index    map[string]int
	ev       []Evidence
	checks   []GHCheck
	approved bool
	tested   bool
	capped   bool
	merged   bool
}

func readPull(p GHPull, gitHead string) *pullRead {
	r := &pullRead{head: asciiLower(p.HeadRefOid), index: map[string]int{}, last: len(p.Commits) - 1}
	inPull := map[string]bool{}
	for i, c := range p.Commits {
		oid := asciiLower(c.Oid)
		inPull[oid] = true
		r.index[oid] = i
		r.ev = append(r.ev, Evidence{Kind: EvidenceCommit, Commit: oid, At: c.CommittedDate, Known: Seen})
	}
	if g := asciiLower(gitHead); g != "" && g != r.head && !inPull[g] {
		r.head, r.moved = g, true
	} else {
		r.checks = p.StatusCheckRollup
	}
	if !p.MergedAt.IsZero() {
		r.merged = true
		r.ev = append(r.ev, Evidence{Kind: EvidenceMerged, At: p.MergedAt, Known: Seen})
	}
	for _, rv := range p.Reviews {
		e := Evidence{Kind: EvidenceReview, Commit: asciiLower(rv.Commit.Oid), At: rv.SubmittedAt, Known: Seen}
		switch rv.State {
		case "APPROVED":
			e.Outcome = OutcomeClean
		case "CHANGES_REQUESTED":
			e.Outcome = OutcomeFindings
		case "COMMENTED":
		default:
			continue
		}
		switch {
		case !Trusted(rv.AuthorAssociation):
			e.Use, e.Why = CannotPlace, WhyOutsideAuthor
		case !inPull[e.Commit]:
			e.Use, e.Why = CannotPlace, WhyNotInPull
		}
		r.ev = append(r.ev, e)
	}
	for _, c := range p.Comments {
		rep := ReadComment(c, p.Number, inPull)
		e := Evidence{Commit: rep.Commit, Outcome: rep.Outcome, At: rep.At, Known: Reported, Use: rep.Use, Why: rep.Why}
		switch rep.Kind {
		case StampReview:
			e.Kind = EvidenceReview
		case StampTest:
			e.Kind = EvidenceTest
		case StampChecks:
			e.Kind = EvidenceChecks
		case StampReady:
			e.Kind = EvidenceReady
		default:
			e.Kind, e.Commit = EvidenceUnreadable, ""
		}
		r.ev = append(r.ev, e)
	}
	sort.SliceStable(r.ev, func(i, j int) bool { return r.ev[i].At.Before(r.ev[j].At) })
	for i := range r.ev {
		e := &r.ev[i]
		e.OnHead = e.Use == Placed && e.Commit != "" && e.Commit == r.head
		if e.Use == Placed && e.Kind == EvidenceTest {
			r.tested = true
		}
		if e.OnHead && e.Kind == EvidenceReview && e.Known == Seen && e.Outcome == OutcomeClean {
			r.approved = true
		}
	}
	r.capped = len(p.Commits) >= PullCap || len(p.Comments) >= PullCap
	return r
}

func place(w Work, r *pullRead, projectTested bool, g GH) Placement {
	var pl Placement
	var extra []Evidence
	for _, h := range w.Helpers {
		k := EvidenceReviewHelper
		if h.Test {
			k = EvidenceTestHelper
		}
		extra = append(extra, Evidence{Kind: k, At: h.Since, Known: Guessed})
	}
	if r == nil {
		pl.Blocks = []BlockID{Working}
		pl.PRUnknown = !ghKnown(g)
		pl.History = sortedHistory(nil, extra)
		return needsYou(w, pl)
	}
	p := w.Pull
	pl.Number = p.Number
	pl.HeadMoved = r.moved
	pl.FromOldRead = g.Status == GHUnreachable
	pl.Capped = r.capped
	if w.LeadAsks {
		extra = append(extra, Evidence{Kind: EvidenceQuestion, At: w.LeadAsksAt, Known: Guessed})
	}
	pl.History = sortedHistory(r.ev, extra)
	pl.Review = verdictOf(r.ev, EvidenceReview, side{})
	pl.Test = verdictOf(r.ev, EvidenceTest, side{})
	pl.Checks = verdictOf(r.ev, EvidenceChecks, seenChecks(r.checks))
	pl.ChecksSeen = len(r.checks) > 0
	pl.R, pl.RReported = rounds(r.ev, EvidenceReview)
	pl.T, pl.TReported = rounds(r.ev, EvidenceTest)
	pl.Loops = loops(r)
	testHelper := false
	for _, h := range w.Helpers {
		testHelper = testHelper || h.Test
	}
	open := func(v KindVerdict) bool { return v.Verdict != VerdictDone && v.Verdict != VerdictFindings }
	if ok, reported, guessed := ready(r, w.LeadAsks); r.merged {
		pl.Blocks = []BlockID{MergedToday}
	} else if ok {
		pl.Blocks, pl.Reported, pl.Guessed = []BlockID{YourWord}, reported, guessed
	} else if pl.Review.Verdict == VerdictFindings || pl.Test.Verdict == VerdictFindings {
		pl.Blocks = []BlockID{InFix}
		pl.Reported = !(pl.Review.Verdict == VerdictFindings && !pl.Review.Reported) && !(pl.Test.Verdict == VerdictFindings && !pl.Test.Reported)
	} else if pl.ChecksSeen && pl.Review.Verdict == VerdictDone && (pl.Test.Verdict == VerdictDone || !projectTested || (!r.tested && !testHelper)) {
		pl.Blocks = []BlockID{InCheck}
		pl.Reported = pl.Review.Reported || (pl.Test.Verdict == VerdictDone && pl.Test.Reported)
	} else if !p.IsDraft {
		inR := open(pl.Review)
		inT := projectTested && open(pl.Test) && (r.tested || testHelper)
		if !inR && !inT {
			inR = true
		}
		if inR {
			pl.Blocks = append(pl.Blocks, InReview)
		}
		if inT {
			pl.Blocks = append(pl.Blocks, InTest)
		}
		pl.Reported = pl.Review.Reported || (inT && pl.Test.Reported)
		pl.Guessed = inT && !r.tested
	} else {
		pl.Blocks = []BlockID{Working}
	}
	switch pl.Blocks[0] {
	case InCheck, YourWord, MergedToday:
		pl.Untested = !r.tested
	default:
	}
	return needsYou(w, pl)
}

func needsYou(w Work, pl Placement) Placement {
	if w.NeedsYou {
		pl.From, pl.Blocks = pl.Blocks, []BlockID{NeedsYou}
	}
	return pl
}

func sortedHistory(ev, extra []Evidence) []Evidence {
	h := append(append([]Evidence(nil), ev...), extra...)
	sort.SliceStable(h, func(i, j int) bool { return h[i].At.Before(h[j].At) })
	return h
}

type side struct {
	has, said bool
	out       Outcome
}

func bad(o Outcome) bool { return o == OutcomeFindings || o == OutcomeFailed }

func (s side) verdict(reported bool) KindVerdict {
	v := KindVerdict{Verdict: VerdictDone, Outcome: s.out, Reported: reported}
	switch {
	case !s.said:
		v.Verdict = VerdictNoOutcome
	case bad(s.out):
		v.Verdict = VerdictFindings
	}
	return v
}

func verdictOf(ev []Evidence, kind EvidenceKind, seen side) KindVerdict {
	var rep side
	for _, e := range ev {
		if !e.OnHead || e.Kind != kind {
			continue
		}
		s := &rep
		if e.Known == Seen {
			s = &seen
		}
		s.has = true
		if e.Outcome != OutcomeNotSaid {
			s.said, s.out = true, e.Outcome
		}
	}
	switch {
	case !seen.has && !rep.has:
		return KindVerdict{}
	case seen.said && rep.said && bad(seen.out) != bad(rep.out):
		return KindVerdict{Verdict: VerdictMixed, Reported: true}
	case seen.said || (seen.has && !rep.said):
		return seen.verdict(false)
	}
	return rep.verdict(true)
}

func seenChecks(checks []GHCheck) side {
	if len(checks) == 0 {
		return side{}
	}
	if checksFailed(checks) {
		return side{has: true, said: true, out: OutcomeFailed}
	}
	if checksPassed(checks) {
		return side{has: true, said: true, out: OutcomePassed}
	}
	return side{}
}

func checkResult(c GHCheck) string {
	if c.Typename == "StatusContext" {
		return c.State
	}
	return c.Conclusion
}

func checksPassed(checks []GHCheck) bool {
	for _, c := range checks {
		if checkResult(c) != "SUCCESS" {
			return false
		}
	}
	return len(checks) > 0
}

func checksFailed(checks []GHCheck) bool {
	for _, c := range checks {
		switch checkResult(c) {
		case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE":
			return true
		}
	}
	return false
}

func ready(r *pullRead, leadAsks bool) (ok, reported, guessed bool) {
	last := -1
	for i, e := range r.ev {
		if e.OnHead && (e.Kind == EvidenceReady || (e.Kind == EvidenceReview && e.Known == Seen && e.Outcome == OutcomeClean)) {
			last = i
		}
	}
	if last < 0 {
		return false, false, false
	}
	for _, e := range r.ev[last+1:] {
		if e.OnHead && bad(e.Outcome) {
			return false, false, false
		}
	}
	passed := checksPassed(r.checks)
	if len(r.checks) > 0 && !passed || !passed && !r.approved && !leadAsks {
		return false, false, false
	}
	return true, r.ev[last].Known == Reported && !r.approved, !passed && !r.approved
}

func rounds(ev []Evidence, kind EvidenceKind) (int, bool) {
	seen, all := map[string]bool{}, map[string]bool{}
	for _, e := range ev {
		if e.Use != Placed || e.Kind != kind {
			continue
		}
		all[e.Commit] = true
		if e.Known == Seen {
			seen[e.Commit] = true
		}
	}
	reported := false
	for c := range all {
		reported = reported || !seen[c]
	}
	return len(all), reported
}

func loops(r *pullRead) int {
	found := map[string]bool{}
	for _, e := range r.ev {
		if e.Use != Placed || e.Outcome != OutcomeFindings || (e.Kind != EvidenceReview && e.Kind != EvidenceTest) {
			continue
		}
		if i, ok := r.index[e.Commit]; ok && (i < r.last || r.moved) {
			found[e.Commit] = true
		}
	}
	return len(found)
}
