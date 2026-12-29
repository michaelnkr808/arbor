package app

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// closeRitual is what :close types into an agent to end its stretch of work:
// the person's own /close command when they have one, typed as a command
// (closeSend), or else Arbor's own wrap-up message, pasted as one message
// through the same checked path (leadSend). codex is a Codex or Antigravity
// agent's: Arbor's short wrap-up, pasted through that program's own checked
// path (closeCodexSend; closeAgySend when agy, an Antigravity agent's).
type closeRitual struct {
	text    string
	command bool
	codex   bool
	agy     bool
	oc      bool
	gk      bool
	muse    bool
}

// closeRitualFor is the close message for an agent of program k, given
// whether the person has their own /close command there (own). A lead's
// wrap-up names its brief (briefPath, "" when Arbor has no path for it).
// ok is false for a program :close has no message for.
func closeRitualFor(k programs.Kind, own, lead bool, briefPath string) (c closeRitual, ok bool) {
	if closesByWrapUp(k) {
		return closeRitual{text: closeWrapUpCodex(lead, briefPath), codex: true, agy: k.IsAntigravity(), oc: k.IsOpenCode(), gk: k.IsGrok(), muse: k.IsMuse()}, true
	}
	if !k.IsClaudeCode() {
		return closeRitual{}, false
	}
	if own {
		return closeRitual{text: CloseText, command: true}, true
	}
	return closeRitual{text: closeWrapUp(lead, briefPath)}, true
}

func closesByWrapUp(k programs.Kind) bool {
	return k.IsCodex() || k.IsAntigravity() || k.IsOpenCode() || k.IsGrok() || k.IsMuse()
}

func (c *closeRitual) setProgram(k programs.Kind) {
	c.codex, c.agy, c.oc, c.gk, c.muse = closesByWrapUp(k), k.IsAntigravity(), k.IsOpenCode(), k.IsGrok(), k.IsMuse()
}

// shown is how the owner's lines name what the close types: "/close", or
// Arbor's wrap-up.
func (c closeRitual) shown() string {
	if c.command || c.text == "" {
		return CloseText
	}
	return closeWrapUpName
}

func (c closeRitual) went() string {
	if c.command || c.text == "" {
		return "typed"
	}
	return "pasted"
}

// its is what the owner's lines say of the close's own typing: "its /close"
// or Arbor's wrap-up; Its starts a sentence with it.
func (c closeRitual) its() string {
	if c.command || c.text == "" {
		return "its " + CloseText
	}
	return closeWrapUpName
}

func (c closeRitual) Its() string {
	if c.command || c.text == "" {
		return "Its " + CloseText
	}
	return closeWrapUpName
}

// closeRitualOf is what an earlier close noted in the close journal that it
// typed; only how it is named is known, not its text.
func closeRitualOf(e workspace.CloseJournalEntry) closeRitual {
	if e.WrapUp {
		return closeRitual{text: closeWrapUpName}
	}
	return closeRitual{text: CloseText, command: true}
}

// closeWrapUpMax is the most characters Arbor's wrap-up may have: one paste
// of the checked path (a var so tests can shorten it).
var closeWrapUpMax = tmuxdesk.MaxReplyRunes

// closeCodexWrapUpMax is the most characters Arbor's wrap-up for a Codex
// agent may have. Codex shows a paste of more than 1,000 characters as
// "[Pasted Content N chars]" in its box (LARGE_PASTE_CHAR_THRESHOLD in
// codex-rs/tui bottom_pane/chat_composer.rs), and the checked path presses
// Enter only once the box shows the start of the text itself.
const closeCodexWrapUpMax = 1000

// max is the most characters the wrap-up c may have.
func (c closeRitual) max() int {
	if c.codex {
		return closeCodexWrapUpMax
	}
	return closeWrapUpMax
}

// closeWrapUpName is what the owner's lines call Arbor's own wrap-up message.
const closeWrapUpName = "Arbor's wrap-up"

// closeWrapUpOpening is the first sentence of Arbor's wrap-up message, the same
// for every agent: a conversation that holds it was sent the wrap-up
// (closeCommandLine).
const closeWrapUpOpening = "Arbor's :close: wrap up this session so that a new conversation can pick it up. Work through these steps in order, and ask nothing unless a step really needs a decision from the user."

// closeWrapUpEnding is the last message the wrap-up asks for: one line per
// label, in this order, which closeSummary recognises as the end of a close.
var closeWrapUpEnding = []struct{ label, says string }{
	{"Memory:", "says what you saved in step 2, and where"},
	{"Git:", "names the commit you made, or says there was nothing to commit"},
	{"Open loops:", "says what is left, or says none"},
}

// closeWrapUp is Arbor's own wrap-up message for a Claude Code agent with no
// /close command of its own: look back, save the state and notes (a lead in
// its brief), commit on the current branch, and end with the labelled lines.
// It reaches the agent as one line (the checked path's paste), so no sentence
// of it depends on a line break.
func closeWrapUp(lead bool, briefPath string) string {
	notes := "2. Save the state and notes: add a short dated entry to the project's notes file (NOTES.md at the top of the repository, or the notes file the project already uses) with what was done, what was decided and what is left."
	if lead {
		brief := "your project's brief"
		if briefPath != "" {
			brief = "your brief (" + briefPath + ")"
		}
		notes = "2. Save the state and notes: you are the project's lead, so update " + brief + " with the goal, what is decided, what is in flight and the open questions."
	}
	lines := []string{
		closeWrapUpOpening,
		"1. Look back over this session: what was asked, what you changed, what was decided and why, and what is still open.",
		notes + " Keep it short and factual, and never write passwords, keys or tokens.",
		"3. Commit this session's work in progress on the current branch with a clear message. If the current branch is the main branch, ask the user before committing there. Never push, and never commit files that hold secrets (.env, key files). If there is nothing to commit, say so.",
		"4. End with a last message of exactly three lines and nothing else, and ask no question in it (no question mark anywhere in it).",
	}
	for i, e := range closeWrapUpEnding {
		lines = append(lines, "Its "+[]string{"first", "second", "third"}[i]+" line starts with \""+e.label+"\" and "+e.says+".")
	}
	return strings.Join(lines, " ")
}

// closeWrapUpCodex is Arbor's wrap-up message for a Codex agent: the same
// steps and the same labelled last lines as closeWrapUp, said in fewer words,
// so that it stays within closeCodexWrapUpMax and Codex's box shows it as it
// is. It is one line, as every message Arbor types into Codex.
func closeWrapUpCodex(lead bool, briefPath string) string {
	notes := "2. Add a short dated entry to the project's notes file (NOTES.md at the top of the repository, or the one it uses): what was done, decided and left."
	if lead {
		brief := "your project's brief"
		if briefPath != "" {
			brief = "your brief (" + briefPath + ")"
		}
		notes = "2. You are the project's lead: update " + brief + " with the goal, what is decided, in flight and open."
	}
	labels := make([]string, len(closeWrapUpEnding))
	for i, e := range closeWrapUpEnding {
		labels[i] = "\"" + e.label + "\""
	}
	return strings.Join([]string{
		closeWrapUpOpening,
		"1. Look back over this session: what was asked, changed and decided, and what is open.",
		notes + " Never write passwords, keys or tokens.",
		"3. Commit this session's work on the current branch with a clear message; on the main branch, ask the user first. Never push or commit secrets. If there is nothing to commit, say so.",
		"4. End with a last message of exactly three lines that asks no question (no question mark), starting " + strings.Join(labels, ", ") + ": what you saved and where; the commit, or that there was nothing to commit; what is left, or none.",
	}, " ")
}
