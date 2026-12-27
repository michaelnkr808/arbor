package app

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is w on a project's heading when the project is paused: bring
// every paused agent of it back, after one question.
//
// The idea in plain words: w on a heading pauses the project; pressing it
// again once everything is paused undoes that. Which one w does is decided
// from the agents w could act on (pauseProjectCommand): when any running
// agent could be paused, w pauses (the paused ones stay paused, and the pane
// says so); when none could and at least one is paused, w brings them back.
// Agents w can't act on either way (another window's close holds them, Arbor
// did not start them, a restart stopped them) never tip the choice; they
// are listed as skipped, with the reason.
//
// Each agent is brought back exactly the way w on its own paused row brings
// it back (agentops PauseOrResume: the same checks, the same start, the same
// record), never by a path of its own. It is the pause's run (pause_project.go)
// with resume set: the same pane, the same one-at-a-time pacing, the same
// look again right before each agent's turn, Esc stopping what has not
// started, q asking first, and a last notice that counts who came back and
// names who did not, and why.
//
// Pacing: one at a time, the way :restart starts its agents (agentops
// restartall.go). w's resume works in the one pane agentops has (a second
// would be refused as "A pane is already open"), so one at a time is also
// the only pace that path allows.
//
// Order: the lead first, then the others in the list's order. The lead was
// paused last so its team stopped before it did; coming back the other way
// round, the lead is running again before any of its team, so whatever they
// say on their way back reaches a lead that is there to hear it.

// Seams for the tests: the resume of one agent (a single w on its paused row).
var resumeAllOne = (*Model).resumeAllOneReal

// resumeStepLimit is how long one agent's resume may take: a single w's own
// resume allows three times agentops' foldTimeout (two minutes each).
const resumeStepLimit = 7 * time.Minute

// resumeAllExplain is the pane's line on what bringing back does.
const resumeAllExplain = "Each one is resumed the way w on its row resumes it: started again in its own folder, continuing its own conversation; nothing is committed. " +
	"One at a time, the lead first, so it is there when its team comes back. w on the heading pauses them again."

// runName is the run as the bottom line names it ("The pause of x").
func (b *pauseBatch) runName() string {
	if b.resume {
		return "Bringing back " + b.project
	}
	return "The pause of " + b.project
}

// runningWords starts the line that says what the run is doing now.
func (b *pauseBatch) runningWords() string {
	if b.resume {
		return "Bringing back"
	}
	return "Pausing"
}

// logWord starts the run's lines in the project's log.
func (b *pauseBatch) logWord() string {
	if b.resume {
		return "Resume"
	}
	return "Pause"
}

// pluralVerb is one or many's form of a verb.
func pluralVerb(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// resumeProjectCommand plans bringing back every paused agent of the
// heading's project and opens the pane (pauseProjectCommand decided that
// nothing there can be paused and something is paused).
func (m *Model) resumeProjectCommand(row agentsview.Row) tea.Cmd {
	b := &pauseBatch{projectID: row.ProjectID, project: common.CleanLine(row.Name, 30), confirm: true, resume: true}
	lead := m.agents.LeadOf(row.ProjectID)
	var leadItem *pauseItem
	rows := m.agents.RestartRows()
	for _, rr := range rows {
		if rr.ProjectID != row.ProjectID {
			continue
		}
		if rr.Worker {
			b.workers++
			continue
		}
		if m.ghostRow(rr, rows) {
			continue // its paused record's own row stands for it
		}
		label := common.CleanLine(rr.Name, common.MaxTitleRunes)
		why, id, project := m.resumeLook(m.pauseRowOf(rr))
		if why != "" {
			b.skipped = append(b.skipped, pauseSkip{label, why})
			continue
		}
		isLead := lead != "" && (workspace.SameAgentName(lead, leadName(rr)) || workspace.SameAgentName(lead, rr.Name))
		it := &pauseItem{key: rr.Key, name: label, lead: isLead, node: id, project: project, left: m.leftOf(project, id, label)}
		if isLead {
			leadItem = it
			continue
		}
		b.items = append(b.items, it)
	}
	if leadItem != nil {
		b.items = append([]*pauseItem{leadItem}, b.items...) // the lead first
	}
	if len(b.items) == 0 {
		var full, names []string
		for _, s := range b.skipped {
			full = append(full, s.name+": "+s.why)
			names = append(names, s.name)
		}
		head := "No agent of " + b.project + " can be brought back right now"
		m.notice = head + "; skipped: " + strings.Join(full, "; ")
		if ansi.StringWidth(m.notice) > 2*pauseLineWidth {
			project := m.nameOfProject(b.projectID)
			for _, f := range full {
				_ = m.logEventIn(project, "Resume of "+common.Quoted(b.project)+": skipped "+f)
			}
			m.notice = pauseAllShort(head, names, "")
		}
		return nil
	}
	m.pauseAll = b
	return m.openOverlay(ovPauseAll)
}

func (m *Model) leftOf(project, id, name string) tracking.Left {
	var left tracking.Left
	_ = m.keysIn(project, func() {
		if n := m.keyStore().tree.Get(id); n != nil {
			left = m.tv.LeftOut(n, name)
		}
	})
	return left
}

// resumeRefusalOf is why w on this agent's row would not bring it back as a
// paused agent, "" when it would: it has no record, Arbor did not start it,
// a restart stopped it (w restores that one, R all of them: not this run's
// business), or it is not paused (it runs, or it ended).
func resumeRefusalOf(n *tree.Node) agentops.Outcome {
	switch {
	case n == nil:
		return notResumed("Arbor has no paused record of it")
	case n.Outside:
		return notResumed("Arbor did not start it (w on its row asks first)")
	case n.StoppedByRestart:
		return notResumed("a restart stopped it (R or w on its row brings it back)")
	case tracking.FollowsNothing(n) && !n.Paused:
		return notResumed(programs.ByRuntime(n.AgentRuntime).Rule(programs.BringBack).Reason)
	case !n.Paused && n.Status == tree.StatusKilled:
		return notResumed("it has ended")
	case !n.Paused && n.Status == tree.StatusFolded:
		return notResumed("it was folded")
	case !n.Paused && n.Status == tree.StatusCompleted:
		return notResumed("it has finished")
	case !n.Paused:
		return agentops.Outcome{Kind: agentops.NotBack, Refusal: agentops.RunsAgain, Reason: "it is running"}
	}
	return agentops.Outcome{}
}

func notResumed(why string) agentops.Outcome {
	if why == "" {
		return agentops.Outcome{}
	}
	return agentops.Outcome{Kind: agentops.NotBack, Reason: why}
}

// resumeLook is why the agent of this row can't be brought back now ("" when
// it can), with its record and the project that holds it. It looks in the
// agent's own project, the way pauseLook does.
func (m *Model) resumeLook(row agentsview.Row) (why, id, project string) {
	refused, id, project := m.resumeLookNow(row)
	return refused.Reason, id, project
}

func (m *Model) resumeLookNow(row agentsview.Row) (refused agentops.Outcome, id, project string) {
	if busy := m.closeBusyOn(row.Key); busy != "" {
		return notResumed(busy), "", ""
	}
	project = m.rowProject(row)
	locked := m.keysIn(project, func() {
		id = m.recordedNodeFor(row.Key)
		if listID, ok := programs.ClaudeKeyID(row.Key); id == "" && ok && m.trackIndex().Undecided(listID) {
			refused = notResumed(tracking.UnknownIdentityWords)
			return
		}
		var n *tree.Node
		if id != "" {
			n = m.keyStore().tree.Get(id)
		}
		_, nodeID, nodeRow := agentsview.NodeRowOf(row.Key)
		if n == nil && strings.HasPrefix(row.Key, "tmux:") {
			refused = notResumed("it is still starting") // a row no poll has listed yet (the tester's rerun: "has no record of it")
			return
		}
		if n == nil && !nodeRow {
			refused = notResumed("it is running, and Arbor has no record of it")
			return
		}
		if n == nil { // its paused row, not listed again yet: its record may run again already
			if r := m.keyStore().tree.Get(nodeID); recordRunsAgain(r) {
				refused = runsAgain()
				return
			}
		}
		refused = resumeRefusalOf(n)
	})
	if locked != "" {
		return notResumed(locked), "", ""
	}
	return refused, id, project
}

// resumeAllOneReal is the resume of one agent the way w on its paused row
// resumes it: oneOnAgent (the close check, the project's lock, the record),
// then, in that one turn of the lock, the record is looked at once more and
// w's own PauseOrResume runs. The look is what keeps it a resume and nothing
// else: PauseOrResume on an agent that runs would ask to pause it, so an
// agent another window brought back (or a restart stopped) a moment ago is
// refused here, never started twice. It returns the resume's command, or why
// it did not start (a single w's words).
func (m *Model) resumeAllOneReal(row agentsview.Row) (tea.Cmd, string) {
	var cmd tea.Cmd
	answer := &agentops.Answer{}
	m.oneOnAgent(row, "w", func() {
		if refused := resumeRefusalOf(m.keyStore().tree.Get(m.recordedNodeFor(row.Key))); refused.Kind != agentops.NoOutcome {
			answer.Give(refused)
			return
		}
		answer = m.tv.Answering(func() { cmd = m.tv.PauseOrResume() })
	})
	return m.runStarted(answer, cmd, cmd != nil, agentops.NotBack, "its resume did not start")
}

func (m *Model) runStarted(answer *agentops.Answer, cmd tea.Cmd, started bool, not agentops.OutcomeKind, silent string) (tea.Cmd, string) {
	if b := m.pauseAll; b != nil {
		b.answer = answer
	}
	if started {
		return cmd, ""
	}
	why := silent
	if m.notice != "" {
		why = m.notice
	}
	answer.Give(agentops.Outcome{Kind: not, Reason: why})
	return nil, answer.Outcome().Sentence()
}

// resumeAllSettled reports whether the resume under way has ended. One that
// opened w's pane has ended when the pane closed (agentops handleResumeDone
// closes it with the answer, whatever it was). An adopted agent's resume
// opens none: it has ended when its record runs again, or is gone, or when
// its answer said it was not resumed.
func (m *Model) resumeAllSettled(it *pauseItem) bool {
	if it.folded {
		return pauseAllSettled(m)
	}
	if m.runAnswer(it).Kind == agentops.NotBack {
		return true
	}
	gone, paused, known := m.resumeAllRecord(it)
	return known && (gone || !paused) // a record that can't be read now settles nothing
}

// resumeAllIsBack reports whether the agent's resume ended with it running:
// its record is no longer paused. known is false when the record can't be
// read now (another window holds the project's lock for a moment): the run
// then looks again on its next tick, and never calls it "not back" on that.
func (m *Model) resumeAllIsBack(it *pauseItem) (back, known bool) {
	gone, paused, known := m.resumeAllRecord(it)
	return !gone && !paused, known
}

// resumeAllRecord reads the agent's record in its project; known is false
// when the project's lock could not be had.
func (m *Model) resumeAllRecord(it *pauseItem) (gone, paused, known bool) {
	gone = true
	why := m.keysIn(it.project, func() {
		if n := m.keyStore().tree.Get(it.node); n != nil {
			gone, paused = false, n.Paused
		}
	})
	return gone, paused, why == ""
}

// resumeSkips reports whether a reason not to bring an agent back leaves
// it to someone else rather than failing: another window brings it back
// (its start claim, agentops startclaim.go), or its conversation already
// runs. Such an agent is named as skipped, never as not back.
func resumeSkips(r agentops.Refusal) bool {
	switch r {
	case agentops.ClaimedElsewhere, agentops.ConversationRuns, agentops.ConversationUnclear, agentops.RunsAgain:
		return true
	case agentops.NoRefusal, agentops.ClaimedHere:
	}
	return false
}

// runsAgainWords is resumeLook's reason for an agent brought back meanwhile.
const runsAgainWords = "it runs again already (brought back meanwhile, maybe in another window)"

func runsAgain() agentops.Outcome {
	return agentops.Outcome{Kind: agentops.NotBack, Refusal: agentops.RunsAgain, Reason: runsAgainWords}
}

func (it *pauseItem) notBack(o agentops.Outcome, now time.Time) {
	it.why, it.refusal = resumeWhy(o, it.name), o.Refusal
	it.skip = resumeSkips(o.Refusal)
	it.again, it.lastTry = resumeLooksAgain(o.Refusal), now
}

func resumeWhy(o agentops.Outcome, name string) string {
	if o.Kind != agentops.NotBack && o.Kind != agentops.StartUnclear {
		return "it did not come back"
	}
	if o.Refusal == agentops.RunsAgain {
		return runsAgainWords
	}
	why := strings.TrimSpace(o.WhyFor(name))
	if o.Tail == "" {
		why = strings.TrimSpace(strings.TrimSuffix(why, "."))
	}
	return common.CleanLine(why, 200)
}

func resumeLooksAgain(r agentops.Refusal) bool {
	return r == agentops.ClaimedElsewhere || r == agentops.ConversationUnclear
}

func (m *Model) runAnswer(it *pauseItem) agentops.Outcome {
	if it.answer != nil {
		return it.answer.Outcome()
	}
	return outcomeFromText(m, it, "")
}

func (m *Model) runRefused(it *pauseItem, why string) agentops.Outcome {
	if it.answer != nil {
		return it.answer.Outcome()
	}
	return outcomeFromText(m, it, why)
}

var outcomeFromText = func(m *Model, it *pauseItem, refused string) agentops.Outcome {
	resume := m.pauseAll == nil || m.pauseAll.resume
	said := refused
	if said == "" {
		said = m.notice
	}
	if !resume {
		return agentops.Outcome{Kind: agentops.NotPaused, Reason: pauseNotPausedWhy(said, it.name)}
	}
	switch {
	case refused == "" && strings.HasPrefix(m.notice, "Resumed "+it.name+" ") && strings.Contains(m.notice, "started fresh"):
		return agentops.Outcome{Kind: agentops.CameBackFresh}
	case refused == "" && !strings.HasPrefix(m.notice, "Not resumed: "+it.name+": "):
		return agentops.Outcome{}
	}
	o := agentops.Outcome{Kind: agentops.NotBack, Reason: resumeNotBackWhy(said, it.name)}
	switch {
	case strings.Contains(said, agentops.BeingBroughtBackElsewhere):
		o.Refusal, o.Reason = agentops.ClaimedElsewhere, agentops.BeingBroughtBackElsewhere
	case resumeRetryable(said):
		o.Refusal = agentops.ConversationUnclear
	case strings.Contains(said, agentops.ConversationAlreadyRuns):
		o.Refusal = agentops.ConversationRuns
	}
	return o
}

// resumeRetryable reports whether an agent the run skipped is looked at
// again before the run ends (resumeAllRetry): another window was bringing
// it back, or a Claude process that could not be ruled out yet (one just
// starting, with no session file) stood in the way. A process that has the
// conversation is not: it holds it.
func resumeRetryable(why string) bool {
	return strings.Contains(why, agentops.BeingBroughtBackElsewhere) || strings.Contains(why, conversationCantRuleOut) && strings.Contains(why, conversationAskAgain)
}

// The heading run's second look at the agents it skipped for a reason that
// passes (resumeRetryable): for up to resumeRetryFor after its queue ran
// out, each such agent is looked at again (one another window was bringing
// back, each time that window let it go; one a process stood in the way of,
// once more). So two windows never both end with an agent neither brought
// back.
var resumeRetryFor = time.Minute

// resumeRetryGap is how long the run leaves a skipped agent before it looks
// again (another window may still be bringing it back; a claude just
// starting writes its session file).
const resumeRetryGap = 2 * time.Second

// resumeAwaits reports whether a skipped agent still gets a second look
// (resumeAllRetry): its reason passes, and it was not looked at again
// already when a process stood in its way.
func resumeAwaits(it *pauseItem) bool {
	if !it.done || it.paused || !it.skip || !it.again {
		return false
	}
	return it.refusal == agentops.ClaimedElsewhere || it.retries == 0
}

// resumeAllRetry runs when the queue is done: it puts back in the queue the
// skipped agents worth another look whose moment has come (again), and
// names the ones that wait for theirs (waiting).
func (m *Model) resumeAllRetry(now time.Time) (again bool, waiting []*pauseItem) {
	b := m.pauseAll
	if b == nil || !b.resume || b.stopped {
		return false, nil
	}
	if b.retryUntil.IsZero() {
		b.retryUntil = now.Add(resumeRetryFor)
	}
	if !now.Before(b.retryUntil) {
		return false, nil
	}
	for _, it := range b.items {
		if !resumeAwaits(it) {
			continue
		}
		if now.Sub(it.lastTry) < resumeRetryGap { // skipped a moment ago: give it a moment
			waiting = append(waiting, it)
			continue
		}
		it.done, it.why, it.skip, it.again, it.refusal, it.answer = false, "", false, false, agentops.NoRefusal, nil
		it.retries++
		it.lastTry = now
		again = true
	}
	return again, waiting
}

// resumeWaitWords is the bottom line while the run waits to look again at
// the agents it skipped: each named, with what it waits for.
func resumeWaitWords(b *pauseBatch, waiting []*pauseItem) string {
	var parts []string
	for _, it := range waiting {
		if it.refusal == agentops.ClaimedElsewhere {
			parts = append(parts, it.name+" (another window is bringing it back)")
		} else {
			parts = append(parts, it.name+" (a Claude process just starting could not be ruled out yet)")
		}
	}
	return "Bringing back the agents of " + b.project + ": looking again in a moment at " + strings.Join(parts, ", ") + " · Esc stops"
}

// resumeNotBackWhy is the reason a single w gave for not bringing the agent
// back, without the words the summary already says ("Not resumed: NAME: "
// and "It stays paused").
func resumeNotBackWhy(notice, name string) string {
	why, failed := strings.CutPrefix(notice, "Not resumed: ")
	if cut, ok := strings.CutPrefix(why, name+": "); ok {
		why = cut
	} else if i := strings.Index(why, ": "); failed && i > 0 && !strings.ContainsAny(why[:i], " ") {
		why = why[i+2:] // w names the agent as its record does, which may differ from the list
	}
	for _, tail := range []string{" It stays paused", " It stays stopped", agentops.ResumeMayHaveStarted} {
		if i := strings.LastIndex(why, tail); i >= 0 {
			why = why[:i]
		}
	}
	why = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(why), "."))
	if strings.Contains(why, agentops.BeingBroughtBackElsewhere) {
		return "it " + agentops.BeingBroughtBackElsewhere // "NAME is being ...": the summary names it already
	}
	if why == "" || strings.HasPrefix(why, "Resum") || strings.HasPrefix(why, "Bringing back") {
		return "it did not come back"
	}
	return common.CleanLine(why, 200)
}

// recordRunsAgain reports whether a record the bring-back planned as paused
// runs now: not paused, not stopped by a restart, and not ended, closed or
// folded. Only such an agent counts as back when another window brought it
// back (resumeBackElsewhere).
func recordRunsAgain(n *tree.Node) bool {
	if n == nil || n.Paused || n.StoppedByRestart {
		return false
	}
	return n.Status != tree.StatusKilled && n.Status != tree.StatusFolded && n.Status != tree.StatusCompleted
}

// recordEndedWhy says what happened to a planned agent's record that is
// neither paused nor running any more: ended (or closed), folded, finished.
func recordEndedWhy(n *tree.Node) string {
	if n.Status == tree.StatusFolded {
		return "it was folded meanwhile (maybe in another window)"
	}
	if n.Status == tree.StatusCompleted {
		return "it finished meanwhile"
	}
	return "it ended or was closed meanwhile (maybe in another window)"
}
