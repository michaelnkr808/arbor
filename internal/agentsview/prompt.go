package agentsview

import "github.com/charmbracelet/bubbles/textinput"

// Prompt is the question that starts a tmux agent (its session name) or a
// branch (what it should do first). It has its own text input. The shell's
// host_tree.go runs the questions; the state lives here.
type Prompt struct {
	Stage    PromptStage
	Input    textinput.Model
	ParentID string       // the node the new session goes under
	agent    *AgentChoice // the tmux agent being named (StageAgentName)
	// Question is the whole text of a y/n question (StageWhere); such a
	// stage has no text box.
	Question string
	// Header, when set, is shown in the right pane while the question is open:
	// the whole sentence of what Enter will do (StageBranchInstruction).
	Header string
	branch *branchPlan // the agent branch being made (StageBranchInstruction)
	where  *wherePlan  // the start waiting for "where?" (StageWhere)
	swap   *leadSwap   // the lead change waiting for y (StageLeadSwap, agents_lead.go)
}

// PromptStage says which question is open.
type PromptStage int

const (
	StageNone              PromptStage = iota // no question is open
	StageAgentName                            // "what to call the tmux session?" (agents_picker.go)
	StageNewAgentName                         // "what to call the new identity?" (agents_newagent.go)
	StageBranchInstruction                    // "what should the branch do first?" (agents_branch.go)
	StageWhere                                // "where should it work?" (agents_branch.go)
	StageLeadSwap                             // "make X the lead and the old lead a specialist?" (agents_lead.go)
)

// IsQuestion reports whether the stage is a question with no text box, which
// is answered by a key (State.AnswerQuestion).
func (s PromptStage) IsQuestion() bool {
	return s == StageWhere || s == StageLeadSwap
}

// MissesToRemove is how many successful polls in a row must lack a session
// before it is called gone (a Claude node ends, an agent is recorded as
// vanished).
const MissesToRemove = 3
