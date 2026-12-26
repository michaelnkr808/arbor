package tmuxdesk

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func grokWithout(t *testing.T, name string, rows ...string) string {
	t.Helper()
	lines := strings.Split(grokScreen(t, name), "\n")
	for _, row := range rows {
		at := slices.IndexFunc(lines, func(l string) bool { return strings.TrimRight(l, " ") == row })
		if at < 0 {
			t.Fatalf("%s has no row %q", name, row)
		}
		lines = slices.Delete(lines, at, at+1)
	}
	return strings.Join(lines, "\n")
}

func grokSwapped(t *testing.T, name, old, next string) string {
	t.Helper()
	screen := grokScreen(t, name)
	out := strings.Replace(screen, old, next, 1)
	if out == screen {
		t.Fatalf("%s has no %q", name, old)
	}
	return out
}

func refusedAsCut(t *testing.T, cards map[string]string) {
	t.Helper()
	want := grokPromptOf(grokScreen(t, "approval-command-captured-130x42"))
	for name, screen := range cards {
		p := grokPromptOf(screen)
		if p.Kind != PromptRefused || p.Refusal != RefusalGrokCut || p.Answerable() {
			t.Errorf("%s: read %+v", name, p)
		}
		d, log := grokAnswerDesk(t, screen)
		if _, err := d.AnswerChoice(context.Background(), grokTarget, want, 3); !errors.Is(err, ErrScreenChanged) || len(typed(t, log)) != 0 {
			t.Errorf("%s: %v, typed %q", name, err, typed(t, log))
		}
	}
}

const grokToolCard = "approval-tool-of-a-subagent-composed-from-source"

func TestAGrokCardMissingWhatWouldHappenTakesNoDigit(t *testing.T) {
	const command = "approval-command-from-dashboard-composed-from-source"
	refusedAsCut(t, map[string]string{
		"a command card without its command":           grokWithout(t, command, "  ┃  rm -r hello-arbor"),
		"a captured command card without its command":  grokWithout(t, "approval-command-captured-80x24", "  ┃  │ touch approval-test.txt"),
		"only the rule's sentence after the title":     grokSwapped(t, command, "┃  rm -r hello-arbor", "┃  A permission rule asks before this action."),
		"a subagent's command card with only a title":  grokSwapped(t, command, "┃  Remove the hello-arbor folder\n  ┃  rm -r hello-arbor", "┃  Subagent \"find callers\" (explore):\n  ┃  Remove the hello-arbor folder"),
		"a tool card without its arguments":            grokWithout(t, grokToolCard, "  ┃  {", "  ┃    \"team\": \"ARB\"", "  ┃  }"),
		"a tool card without the end of its arguments": grokWithout(t, grokToolCard, "  ┃  }"),
		"a tool card without its tool":                 grokWithout(t, grokToolCard, "  ┃  (Linear) List Issues"),
		"an edit card without its file":                grokWithout(t, "approval-edit-captured-130x42", "  ┃  ›  Allow Edit to /p/work/proj/notes.txt?"),
		"a card about a web page":                      grokSwapped(t, "approval-edit-captured-130x42", "3 (●) Yes\n", "3 (●) Yes, allow once\n"),
		"a card whose kind Arbor can't place":          grokSwapped(t, "approval-command-captured-130x42", "Yes, proceed", "Yes, send once"),
	})
}

func TestAGrokCardWithItsPartsIsStillAnswered(t *testing.T) {
	for name, subject := range map[string][]string{
		"approval-command-captured-130x42":                     {"touch approval-test.txt", "A permission rule asks before this action.", "← widen scope · e edit pattern"},
		"approval-command-captured-80x24":                      {"touch approval-test.txt", "A permission rule asks before this action.", "← widen scope · e edit pattern"},
		"approval-command-from-dashboard-composed-from-source": {"rm -r hello-arbor", "← → narrow scope  ·  e edit pattern"},
		"approval-command-80x24-composed-from-source":          {"rm -r hello-arbor", "← → narrow scope  ·  e edit pattern"},
		"approval-edit-captured-130x42":                        {"Allow Edit to /p/work/proj/notes.txt?"},
		"approval-edit-composed-from-source":                   {"Allow Edit to /private/tmp/work/grokproj/notes.txt?"},
		grokToolCard:                                           {"(Linear) List Issues", "{", "\"team\": \"ARB\"", "}", "→ narrow scope"},
	} {
		p := grokPromptOf(grokScreen(t, name))
		if !p.Answerable() || p.Subject() != len(subject) || !slices.Equal(p.Above()[len(p.Above())-p.Subject():], subject) {
			t.Errorf("%s: read %+v", name, p)
		}
	}
}

func TestEveryRowOfAGrokCommandIsWhatWouldHappen(t *testing.T) {
	const captured, composed = "approval-command-captured-130x42", "approval-command-from-dashboard-composed-from-source"
	const hint = "  ┃  ← → narrow scope  ·  e edit pattern"
	for name, c := range map[string]struct {
		screen string
		rows   []string
	}{
		"a row with no bar after one with a bar": {
			grokSwapped(t, captured, "│ touch approval-test.txt", "│ make build test lint docs\n  ┃    && rm -rf src"),
			[]string{"make build test lint docs", "&& rm -rf src", grokRuleAsks, "← widen scope · e edit pattern"},
		},
		"a last row that looks like the key hint": {
			strings.Replace(grokWithout(t, composed, hint), "┃  rm -r hello-arbor", "┃  make build\n  ┃  → || rm -rf work #scope", 1),
			[]string{"make build", "→ || rm -rf work #scope"},
		},
		"the rule's sentence inside the command": {
			grokSwapped(t, composed, "┃  rm -r hello-arbor", "┃  make build\n  ┃  "+grokRuleAsks+"\n  ┃  rm -rf work"),
			[]string{"make build", grokRuleAsks, "rm -rf work", "← → narrow scope  ·  e edit pattern"},
		},
		"a row after a tool's arguments": {
			grokSwapped(t, grokToolCard, "┃  }\n", "┃  }\n  ┃  and one more row\n"),
			[]string{"(Linear) List Issues", "{", "\"team\": \"ARB\"", "}", "and one more row", "→ narrow scope"},
		},
	} {
		p := grokPromptOf(c.screen)
		if !p.Answerable() || p.Subject() != len(c.rows) || !slices.Equal(p.Above()[len(p.Above())-p.Subject():], c.rows) {
			t.Errorf("%s: read %+v", name, p)
		}
	}
}

func grokRowEndingAt(t *testing.T, name string, old, start string, column int) string {
	t.Helper()
	at := strings.Index(old, start)
	if at < 0 {
		t.Fatalf("%q has no %q", old, start)
	}
	fill := column - grokWidth("  "+old)
	return grokSwapped(t, name, old, old+strings.Repeat("x", fill))
}

func TestAGrokRowThatReachesTheCardsEdgeTakesNoDigit(t *testing.T) {
	const wide, narrow = "approval-command-captured-130x42", "approval-command-captured-80x24"
	const row = "┃  │ touch approval-test.txt"
	refusedAsCut(t, map[string]string{
		"a command at the edge of 130 columns":      grokRowEndingAt(t, wide, row, "touch", 126),
		"a command at the edge of 80 columns":       grokRowEndingAt(t, narrow, row, "touch", 76),
		"one column short, for a wide letter":       grokRowEndingAt(t, narrow, row, "touch", 75),
		"a title at the edge":                       grokRowEndingAt(t, narrow, "┃  ›  Create approval-test.txt empty file", "Create", 76),
		"a choice at the edge":                      grokRowEndingAt(t, narrow, "┃  5 (○) Never allow: touch approval-test.txt", "Never", 76),
		"wide letters":                              grokSwapped(t, narrow, row, row+strings.Repeat("字", 23)),
		"a tool's title cut with no mark":           grokSwapped(t, grokToolCard, "Allow (Linear) List Issues?", "Allow (Linear) List Is"),
		"a card drawn for 80 columns, pane now 130": grokRowEndingAt(t, narrow, row, "touch", 76) + strings.Repeat(" ", 50),
	})
	for column, name := range map[int]string{124: wide, 74: narrow} {
		if p := grokPromptOf(grokRowEndingAt(t, name, row, "touch", column)); !p.Answerable() {
			t.Errorf("%s: a row that ends at column %d: %+v", name, column, p)
		}
	}
}

func TestAGrokCardsWidthIsReadFromItsStatusRowToo(t *testing.T) {
	const name = "approval-edit-captured-130x42"
	short := grokSwapped(t, name, "[unified]", "")
	if p := grokPromptOf(short); !p.Answerable() {
		t.Errorf("a short footer under a full status row: %+v", p)
	}
	const file = "Allow Edit to /p/work/proj/notes.txt?"
	atEdge := file + strings.Repeat("?", 126-7-len(file))
	marks := strings.Repeat(string(rune(0x301)), 8)
	refusedAsCut(t, map[string]string{
		"at the edge the status row gives":  strings.Replace(short, file, atEdge, 1),
		"no row that gives the width":       strings.Replace(short, "[stop]", "", 1),
		"combining marks in the status row": strings.NewReplacer("[stop]", marks+"[stop]", file, atEdge).Replace(short),
		"combining marks in the footer":     strings.NewReplacer("[unified]", marks+"[unified]", file, atEdge).Replace(grokScreen(t, name)),
	})
}

func TestAGrokCommandWithAHeredocTakesNoDigit(t *testing.T) {
	const at = "approval-command-from-dashboard-composed-from-source"
	const start = "┃  cat <<'EOF' > run.sh && sh run.sh\n  ┃  "
	const body = "echo building the project for you, please wait while this runs; rm -rf work"
	refusedAsCut(t, map[string]string{
		"clipped in its body":             grokSwapped(t, at, "┃  rm -r hello-arbor", start+strings.TrimSuffix(body, "; rm -rf work")+"\n  ┃  EOF"),
		"clipped after a run of spaces":   grokSwapped(t, at, "┃  rm -r hello-arbor", start+"echo building\n  ┃  EOF"),
		"captured, with bars on its rows": grokSwapped(t, "approval-command-captured-80x24", "│ touch approval-test.txt", "│ sh <<-EOF\n  ┃  │ echo building\n  ┃  │ EOF"),
	})
	if p := grokPromptOf(grokSwapped(t, at, "┃  rm -r hello-arbor", "┃  wc -c <<< hello")); !p.Answerable() {
		t.Errorf("a here-string: %+v", p)
	}
}

func TestOnlyAGrokPaneIsReadForAGrokCard(t *testing.T) {
	var card []string
	for _, l := range strings.Split(grokScreen(t, "approval-command-captured-80x24"), "\n") {
		if strings.HasPrefix(l, "  ┃") {
			card = append(card, l)
		}
	}
	rule := strings.Repeat("─", 80)
	quoted := strings.Join(card, "\n") + "\n" + rule + "\n❯ \n" + rule + "\n  git:main │ ctx:29k\n"
	asking := grokScreen(t, "approval-command-captured-80x24")
	for _, k := range programs.All() {
		for _, screen := range []string{quoted, asking} {
			p := ParsePromptFor(k.Program, screen)
			if got := p.Kind != PromptNone; got != (k.ID == programs.IDGrok) {
				t.Errorf("%s: read %+v", k.Name, p)
			}
		}
	}
	if ready, why := ReplyReadiness(quoted, ProgramClaude); ready != Ready {
		t.Errorf("Claude Code at rest under a card in its text: %v %q", ready, why)
	}
}
