package agentops

import "strings"

// This file is the shape of every summary Arbor asks a model for (decision
// 108, audit friction 7): agent fold, finish and ship.
//
// The idea in plain words: a summary you must read before pressing y is a
// summary you will skip. So the prompt asks for what changed and why in two or
// three sentences, with no open questions, and whatever comes back is cut to a
// fixed length anyway, because a model does not always obey. The pull request
// body is the same text, so there is only one short note to read.

// MaxSummaryRunes is the longest summary Arbor keeps.
const MaxSummaryRunes = 500

// summaryAsk is the instruction every summary prompt ends with.
const summaryAsk = "Write two or three sentences: what you changed and why. " +
	"Do not ask questions, and do not list worries, loose ends or things to check. " +
	"Plain text only: no markdown, no bullets, no headings. Do not use tools."

// capSummary joins the lines of a summary into one and cuts it to
// MaxSummaryRunes, at the end of a sentence when one falls in the last half,
// else at a word with an ellipsis.
func capSummary(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	r := []rune(text)
	if len(r) <= MaxSummaryRunes {
		return text
	}
	cut := string(r[:MaxSummaryRunes])
	if i := strings.LastIndexAny(cut, ".!?"); i >= len(cut)/2 {
		return cut[:i+1]
	}
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:") + "…"
}
