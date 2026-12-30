package agentops

import (
	"errors"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type OutcomeKind int

const (
	NoOutcome OutcomeKind = iota
	CameBack
	CameBackFresh
	CameBackUnsure
	StartUnclear
	NotBack
	WasPaused
	NotPaused
)

type Refusal int

const (
	NoRefusal Refusal = iota
	ClaimedHere
	ClaimedElsewhere
	ConversationRuns
	ConversationUnclear
	RunsAgain
)

const (
	notResumedLead = "Not resumed: "
	notPausedLead  = "Not paused: "
)

type Outcome struct {
	Kind    OutcomeKind
	Refusal Refusal
	Lead    string
	Name    string
	Reason  string
	Tail    string
	Moved   string
}

func (o Outcome) recordAt(asked string, n *tree.Node) Outcome {
	if n.ID != asked {
		o.Moved = n.ID
	}
	return o
}

func (o Outcome) Sentence() string { return o.Lead + o.named() + o.Tail }

func (o Outcome) claimed() bool { return o.Refusal == ClaimedHere || o.Refusal == ClaimedElsewhere }

func (o Outcome) named() string {
	switch {
	case o.Name == "" || o.Reason == "":
		return o.Name + o.Reason
	case o.claimed():
		return o.Name + " " + o.Reason
	}
	return o.Name + ": " + o.Reason
}

func (o Outcome) Claim() string {
	if o.claimed() {
		return o.Reason
	}
	return o.named()
}

func (o Outcome) WhyFor(name string) string {
	switch {
	case o.Refusal == ClaimedElsewhere:
		return "it " + o.Reason
	case o.claimed() || o.Name == "":
		return o.named()
	case o.Name == name:
		return o.Reason
	}
	who := o.Name + ": "
	if first, rest, _ := strings.Cut(who, ": "); o.Lead == notResumedLead && !strings.Contains(first, " ") {
		who = rest
	}
	return who + o.Reason
}

type Answer struct{ outcome Outcome }

func (a *Answer) Outcome() Outcome {
	if a == nil {
		return Outcome{}
	}
	return a.outcome
}

func (a *Answer) Give(o Outcome) {
	if a != nil && a.outcome.Kind == NoOutcome {
		a.outcome = o
	}
}

func (m *State) Answering(act func()) *Answer {
	was, a := m.asked, &Answer{}
	m.asked = a
	defer func() { m.asked = was }()
	act()
	return a
}

func (m *State) tell(a *Answer, o Outcome) {
	a.Give(o)
	m.host.SetNotice(o.Sentence())
}

func (m *State) refuse(o Outcome) { m.tell(m.asked, o) }

func notBack(why string) Outcome { return Outcome{Kind: NotBack, Reason: why} }

func notPaused(why string) Outcome { return Outcome{Kind: NotPaused, Reason: why} }

func notPausedNamed(name, why string) Outcome {
	return Outcome{Kind: NotPaused, Lead: notPausedLead, Name: common.CleanLine(name, common.MaxTitleRunes), Reason: why}
}

func cameBack(kind OutcomeKind, name, how string) Outcome {
	return Outcome{Kind: kind, Lead: "Resumed ", Name: name, Tail: how}
}

func startOutcome(lead, name string, err error, most int, more, tail string) Outcome {
	o := Outcome{Kind: NotBack, Refusal: refusalIn(err), Lead: lead, Name: name, Reason: common.CleanLine(err.Error(), most)}
	switch {
	case tmuxdesk.StartUnsure(err):
		o.Kind, o.Lead = StartUnclear, ""
	case startSaysItself(err):
	default:
		o.Reason, o.Tail = o.Reason+more, tail
	}
	return o
}

type refusedError struct {
	why     string
	refusal Refusal
}

func (e *refusedError) Error() string { return e.why }

func refusalIn(err error) Refusal {
	var r *refusedError
	if errors.As(err, &r) {
		return r.refusal
	}
	return NoRefusal
}
