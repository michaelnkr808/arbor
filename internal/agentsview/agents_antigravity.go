package agentsview

import (
	"slices"
	"strings"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

const (
	antigravityIdleMark    = "? for shortcuts"
	antigravityBusyMark    = "esc to cancel"
	antigravitySpinner     = "Generating..."
	antigravitySpinnerRows = 6
	antigravityNavigate    = "↑/↓ Navigate"
	antigravitySelected    = "> "
	antigravityCommandHead = "Requesting permission for:"
	antigravityFolderHead  = "Accessing workspace:"
	antigravityTrustHead   = "Do you trust"
	antigravityTrustAsk    = "Do you trust this folder?"
	antigravityBoxRows     = 14
	antigravityReasonRunes = 200
)

var screenReaders = map[string]func(string) (CodexState, string){programs.IDAntigravity: AntigravityScreen, programs.IDOpenCode: OpenCodeScreen, programs.IDGrok: GrokScreen, programs.IDMuse: MuseScreen}

var screenAsks = map[string]func(string) string{programs.IDAntigravity: AntigravityAsks, programs.IDGrok: GrokAsks, programs.IDMuse: MuseAsks}

var screenAnswers = map[string]func(string) string{programs.IDAntigravity: tmuxdesk.AntigravityLastAnswer, programs.IDGrok: tmuxdesk.GrokLastAnswer, programs.IDMuse: tmuxdesk.MuseLastAnswer}

var fileAnswers = map[string]func(string) (tokens.Figure, bool){programs.IDAntigravity: tokens.ReadAntigravity, programs.IDGrok: tokens.ReadGrokSession}

var screenSizes = map[string]func(string) string{programs.IDGrok: tokens.GrokContextShown}

var changesSession = map[string]bool{programs.IDGrok: true}

const endLetters = 40

func answerOnScreen(id, screen string) string {
	if answer := screenAnswers[id]; answer != nil {
		return answer(screen)
	}
	return ""
}

func LastAnswer(id, screen, path string) (asks, read bool) {
	said, words := answerOnScreen(id, screen), ""
	if in := fileAnswers[id]; in != nil && path != "" {
		if fig, ok := in(path); ok {
			words = fig.Last
		}
	}
	return askedIn(id, said, words), said != "" || words != ""
}

func askedIn(id, said, words string) bool {
	if changesSession[id] && said != "" && !strings.Contains(string(lettersOf(said)), endOf(words)) {
		return tokens.EndsAsking(said)
	}
	return tokens.EndsAsking(said) || tokens.EndsAsking(words)
}

func lettersOf(text string) []rune {
	var out []rune
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, r)
		}
	}
	return out
}

func endOf(words string) string {
	letters := lettersOf(words)
	return string(letters[max(0, len(letters)-endLetters):])
}

func answerFiles(targets []programTarget) map[string]string {
	out := map[string]string{}
	for _, t := range targets {
		if !t.OpenCode {
			out[t.Key] = t.DB
		}
	}
	return out
}

func markAskedInFiles(panes []CodexPane, figs map[string]tokens.Figure) {
	for i, p := range panes {
		k := programs.ByRuntime(p.Runtime)
		if words := figs[k.RowKey(p.Name)].Last; p.State == CodexIdle && words != "" {
			panes[i].Asked = askedIn(k.ID, p.said, words)
		}
	}
}

func (m *State) AnswerFile(key string) string { return m.agents.AnswerIn[key] }

func ReadsAnswerOnScreen(id string) bool { return screenAnswers[id] != nil }

func screenAsksOf(program string) func(string) string {
	return screenAsks[programs.ByProgram(program).ID]
}

func screenReaderOf(program string) func(string) (CodexState, string) {
	k := programs.ByProgram(program)
	if k.State != programs.StateFromScreen {
		return nil
	}
	return screenReaders[k.ID]
}

func AntigravityScreen(screen string) (CodexState, string) {
	lines := nonBlankTail(screen, codexTailLines)
	if len(lines) == 0 {
		return CodexStarting, ""
	}
	last := lines[len(lines)-1]
	switch {
	case antigravityAsking(lines) != "":
		return CodexNeedsYou, antigravityModel(last)
	case strings.HasPrefix(last, antigravityIdleMark):
		return CodexIdle, antigravityModel(last)
	case strings.HasPrefix(last, antigravityBusyMark) && anyContains(lines, antigravitySpinnerRows, antigravitySpinner):
		return CodexWorking, antigravityModel(last)
	}
	return CodexStarting, ""
}

func AntigravityAsks(screen string) string {
	return antigravityAsking(nonBlankTail(screen, codexTailLines))
}

func antigravityAsking(lines []string) string {
	n := len(lines)
	if n < 4 {
		return ""
	}
	last := lines[n-1]
	if strings.HasPrefix(last, antigravityIdleMark) || !strings.HasPrefix(last, antigravityBusyMark) && antigravityModel(last) == "" {
		return ""
	}
	if !strings.HasPrefix(lines[n-2], antigravityNavigate) {
		return ""
	}
	top := max(0, n-2-antigravityBoxRows)
	for q := n - 3; q >= top; q-- {
		if !strings.HasSuffix(lines[q], "?") {
			continue
		}
		if !slices.ContainsFunc(lines[q+1:n-2], func(l string) bool { return strings.HasPrefix(l, antigravitySelected) }) {
			return ""
		}
		return antigravityReason(lines[top : q+1])
	}
	return ""
}

func antigravityReason(upto []string) string {
	question := upto[len(upto)-1]
	if strings.HasPrefix(question, antigravityTrustHead) {
		return antigravityTrustAsk
	}
	for i := len(upto) - 2; i >= 0; i-- {
		if upto[i] == antigravityCommandHead {
			question += " " + strings.Join(upto[i+1:len(upto)-1], " ")
			break
		}
	}
	return common.CleanLine(question, antigravityReasonRunes)
}

func screenLevel(program, model, screen string) string {
	if model == "" || !programs.ByProgram(program).Launch().ListedEfforts {
		return ""
	}
	parts := strings.Split(strings.TrimSpace(screen[strings.LastIndex(strings.TrimRight(screen, "\n \t"), "\n")+1:]), " · ")
	return strings.TrimSpace(parts[len(parts)-1])
}

func antigravityModel(last string) string {
	parts := strings.Split(last, " · ")
	if len(parts) != 3 {
		return ""
	}
	return strings.TrimSpace(parts[1])
}
