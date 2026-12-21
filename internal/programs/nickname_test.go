package programs

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

func TestModelNickname(t *testing.T) {
	for _, c := range []struct{ id, want string }{
		{"claude-opus-5-5", "opus"},
		{"claude-sonnet-4-5-20250929", "sonnet"},
		{"claude-haiku-4-5", "haiku"},
		{"claude-3-5-sonnet-20241022", "sonnet"},
		{"opus", "opus"},
		{"sonnet[1m]", "sonnet"},
		{"anthropic/claude-opus-4-1", "opus"},
		{"fable", "fable"},
		{"claude-3-7-sonnet-latest", "sonnet"},
		{"gpt-6-luna", "luna"},
		{"gpt-6-astra", "astra"},
		{"gpt-6.1-terra", "terra"},
		{"gpt-6.1-sol", "sol"},
		{"gpt-5", "gpt-5"},
		{"gpt-5.2", "gpt-5.2"},
		{"Gemini 4 Hydrogen", "hydrogen"},
		{"Gemini 4 Hydrogen (High)", "hydrogen"},
		{"gemini-3-pro", "pro"},
		{"google/gemini-3-pro-preview", "pro"},
		{"grok-4", "grok-4"},
		{"gpt-5.1-codex-max", "gpt-5.…"},
		{"gpt-5-mini", "gpt-5-…"},
		{"opencode/big-pickle", "big-pi…"},
		{"my-custom-model-v2", "my-cus…"},
		{"grok-code-fast-1", "grok-c…"},
		{"gemini-2.5-flash-lite", "gemini…"},
		{"qwen3-coder-480b-a35b-instruct", "qwen3-…"},
		{"o3", "o3"},
		{"mistral", "mistral"},
		{"supercalifragilistic", "superc…"},
		{"default", ""},
		{"", ""},
		{"  ", ""},
		{"[1m]", ""},
		{"模型名字很长的模型", "模型名…"},
	} {
		got := ModelNickname(c.id)
		if got != c.want {
			t.Errorf("ModelNickname(%q) = %q, want %q", c.id, got, c.want)
		}
		east := runewidth.NewCondition()
		east.EastAsianWidth = true
		if ansi.StringWidth(got) > MaxNickname || runewidth.StringWidth(got) > MaxNickname || east.StringWidth(got) > MaxNickname {
			t.Errorf("ModelNickname(%q) = %q is wider than %d cells", c.id, got, MaxNickname)
		}
	}
}

func TestEveryKnownProgramHasAOneCellMarkAndALetter(t *testing.T) {
	east := runewidth.NewCondition()
	east.EastAsianWidth = true
	letters := map[string]string{}
	for _, k := range kinds {
		if k.Mark == "" || len([]rune(k.Mark)) != 1 {
			t.Errorf("%s: mark %q is not one character", k.ID, k.Mark)
		}
		if w := ansi.StringWidth(k.Mark); w != 1 {
			t.Errorf("%s: mark %q is %d cells wide by the screen's measure", k.ID, k.Mark, w)
		}
		if w := runewidth.StringWidth(k.Mark); w != 1 {
			t.Errorf("%s: mark %q is %d cells wide by runewidth", k.ID, k.Mark, w)
		}
		if w := east.StringWidth(k.Mark); w != 1 {
			t.Errorf("%s: mark %q is %d cells wide in an East Asian terminal", k.ID, k.Mark, w)
		}
		if len(k.Letter) != 1 || k.Letter[0] < 'A' || k.Letter[0] > 'Z' {
			t.Errorf("%s: letter %q is not one capital letter", k.ID, k.Letter)
		}
		if other, ok := letters[k.Letter]; ok {
			t.Errorf("%s and %s share the letter %q", other, k.ID, k.Letter)
		}
		letters[k.Letter] = k.ID
	}
	if unknown.Mark != "" || unknown.Letter != "" {
		t.Errorf("the unknown program has a mark: %q %q", unknown.Mark, unknown.Letter)
	}
}
