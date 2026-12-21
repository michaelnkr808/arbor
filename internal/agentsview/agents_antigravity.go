package agentsview

import (
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	antigravityIdleMark    = "? for shortcuts"
	antigravityBusyMark    = "esc to cancel"
	antigravitySpinner     = "Generating..."
	antigravitySpinnerRows = 6
	antigravityNavigate    = "↑/↓ Navigate"
	antigravitySelected    = "> "
	antigravityCommandHead = "Requesting permission for:"
	antigravityTrustHead   = "Do you trust"
	antigravityTrustAsk    = "Do you trust this folder?"
	antigravityBoxRows     = 14
	antigravityReasonRunes = 200
)

var screenReaders = map[string]func(string) (CodexState, string){programs.IDAntigravity: AntigravityScreen, programs.IDOpenCode: OpenCodeScreen, programs.IDGrok: GrokScreen, programs.IDMuse: MuseScreen}

var screenAsks = map[string]func(string) string{programs.IDAntigravity: AntigravityAsks, programs.IDGrok: GrokAsks, programs.IDMuse: MuseAsks}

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

func antigravityModel(last string) string {
	parts := strings.Split(last, " · ")
	if len(parts) != 3 {
		return ""
	}
	return strings.TrimSpace(parts[1])
}
