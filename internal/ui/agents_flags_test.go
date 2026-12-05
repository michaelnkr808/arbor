package ui

import (
	"strings"
	"testing"
)

func TestTheDetailsShowExtraFlagsOnlyWhenThereAreSome(t *testing.T) {
	for _, slim := range []bool{false, true} {
		d := ClaudeDetail{Name: "a", Project: "p", State: "idle", Slim: slim, Hint: "h", ExtraFlags: "--add-dir /data --verbose"}
		if out := RenderClaudeDetail(d, 80, 20); !strings.Contains(out, "Extra flags: --add-dir /data --verbose") {
			t.Errorf("slim=%v: missing:\n%s", slim, out)
		}
		d.ExtraFlags = ""
		if out := RenderClaudeDetail(d, 80, 20); strings.Contains(out, "Extra flags") {
			t.Errorf("slim=%v: shown for none:\n%s", slim, out)
		}
	}
}

func TestThePickerLineDrawsTheTypedFlagsAfterTheCommand(t *testing.T) {
	line := pickerLine(PickerChoice{Name: "Command", Detail: "claude --model sonnet …", Tail: "--verbose"}, false, 100)
	for _, want := range []string{"Command", "claude --model sonnet", "--verbose"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q missing: %q", want, line)
		}
	}
}

// A refused flag's reason is shown whole in the narrow box, wrapped, never cut.
func TestThePickerBoxWrapsALongNoteAndPrompt(t *testing.T) {
	note := "--name can't be added here: Arbor names every agent itself, so an extra flag can never fight with it"
	mn := PickerMenu{Title: "Command", Typing: true, Prompt: "Extra flags for claude (quotes work), such as --add-dir ~/data --verbose", Input: "> --name x", Note: note}
	for _, w := range []int{80, 220} {
		out := strings.Join(strings.Fields(strings.NewReplacer("│", " ").Replace(renderPickerMenu(mn, w, 40))), " ")
		for _, want := range []string{"Arbor names every agent itself", "can never fight with it", "such as --add-dir ~/data --verbose"} {
			if !strings.Contains(out, want) {
				t.Errorf("width %d: %q is cut:\n%s", w, want, out)
			}
		}
	}
}
