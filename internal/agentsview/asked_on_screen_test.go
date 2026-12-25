package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func deskScreen(t *testing.T, program, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "tmuxdesk", "testdata", program, name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAnIdleAgentWhoseAnswerOnScreenAsksSaysSoAndWStopsThere(t *testing.T) {
	const agy = "\n> look at the plan\n\n● Read(plan.md)\n\nI read it.\nANSWER\n\nNOTICE" +
		"────────────────────────────────────────\n> Accept-edits mode: file edits auto-approved (shift+tab to cycle)\n────────────────────────────────────────\n? for shortcuts      auto · Gemini 4 Hydrogen · high\n"
	longAgy := func(end string) string {
		_, rest, _ := strings.Cut(agy, "I read it.\n")
		return strings.Repeat("a line of a long answer\n", 100) + strings.NewReplacer("ANSWER", end, "NOTICE", "").Replace(rest)
	}
	grok := deskScreen(t, "grok", "turn-finished")
	muse := deskScreen(t, "muse", "answered-idle-120")
	resumed := deskScreen(t, "muse", "resumed-120")
	long := func(name, end string) string {
		_, rest, _ := strings.Cut(deskScreen(t, "muse", name), "◆ echo: please work on this")
		return strings.Repeat("  a line of a long answer\n", 100) + "  " + end + rest
	}
	for name, c := range map[string]struct {
		id, screen string
		asked      bool
	}{
		"Grok Build asks":                       {programs.IDGrok, strings.Replace(grok, "     OK. ", "     Shall I go on? ", 1), true},
		"Grok Build says":                       {programs.IDGrok, grok, false},
		"Grok Build shows no answer":            {programs.IDGrok, deskScreen(t, "grok", "idle-empty"), false},
		"Grok Build works":                      {programs.IDGrok, strings.Replace(deskScreen(t, "grok", "turn-thinking"), "OK.", "Shall I go on?", 1), false},
		"Antigravity asks":                      {programs.IDAntigravity, strings.NewReplacer("ANSWER", "Shall I go on?", "NOTICE", "").Replace(agy), true},
		"Antigravity asks over a tip":           {programs.IDAntigravity, strings.NewReplacer("ANSWER", "Shall I go on?", "NOTICE", " ┃ Auto is now the default agent mode\n ┃ esc to dismiss\n").Replace(agy), true},
		"Antigravity says":                      {programs.IDAntigravity, strings.NewReplacer("ANSWER", "Done.", "NOTICE", "").Replace(agy), false},
		"Antigravity asks after a long turn":    {programs.IDAntigravity, longAgy("Shall I go on?"), true},
		"Antigravity says so after a long turn": {programs.IDAntigravity, longAgy("Done."), false},
		"Muse Code asks":                        {programs.IDMuse, strings.Replace(muse, "echo: please work on this", "Shall I go on?", 1), true},
		"Muse Code says":                        {programs.IDMuse, muse, false},
		"Muse Code asked, was resumed":          {programs.IDMuse, strings.Replace(resumed, "echo: hello fork test", "Shall I go on?", 1), true},
		"Muse Code asks after a long turn":      {programs.IDMuse, long("answered-idle-120", "Shall I go on?"), true},
		"Muse Code asks above its recap":        {programs.IDMuse, long("recap-hint-120", "Shall I go on?"), true},
		"Muse Code says so after a long turn":   {programs.IDMuse, long("answered-idle-120", "Done."), false},
		"Muse Code was only asked":              {programs.IDMuse, strings.Replace(muse, "❯ please work on this", "❯ can you work on this?", 1), false},
	} {
		t.Run(name, func(t *testing.T) {
			k := programs.ByID(c.id)
			m, _, _, _ := newState(t)
			pane := CodexPane{Name: "a", PaneID: "%5", Path: "/p", Runtime: k.Runtime}
			pane.takeNote(k.Program, screenLook(k.Program)(c.screen))
			m.agents.BasicPanes = []CodexPane{pane}
			row := m.basicRow(pane)
			if row.Asked != c.asked || (row.State == "asked?") != c.asked || m.AskedYou(row.Key) != c.asked {
				t.Errorf("row %q asked %v", row.State, row.Asked)
			}
			if got := len(m.nextUpRows()) == 1; got != c.asked {
				t.Errorf("W stops there: %v", got)
			}
		})
	}
}

func agyStart(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "antigravity", "01b-after-trust.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAnAnswerThatCantBeReadIsNotTakenForOneThatAsksNothing(t *testing.T) {
	for name, c := range map[string]struct {
		id, screen string
		read       bool
	}{
		"Grok Build, an answer":     {programs.IDGrok, deskScreen(t, "grok", "turn-finished"), true},
		"Grok Build, none":          {programs.IDGrok, deskScreen(t, "grok", "idle-empty"), false},
		"Muse Code, an answer":      {programs.IDMuse, deskScreen(t, "muse", "recap-hint-120"), true},
		"Muse Code, none":           {programs.IDMuse, deskScreen(t, "muse", "home-empty-120"), false},
		"Antigravity, none":         {programs.IDAntigravity, deskScreen(t, "antigravity", "05-reply-pasted-not-sent"), false},
		"Antigravity, just started": {programs.IDAntigravity, agyStart(t), false},
		"a program without this":    {programs.IDCodex, "Shall I go on?\n", false},
	} {
		if _, read := LastAnswer(c.id, c.screen, ""); read != c.read {
			t.Errorf("%s: read %v", name, read)
		}
	}
}

func saidIn(t *testing.T, fixture, to, words, instead string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "tokens", "testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(words) != len(instead) || !strings.Contains(string(data), words) {
		t.Fatalf("%s does not say %q", fixture, words)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte(strings.ReplaceAll(string(data), words, instead)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAnAgentWhoseFileEndsInAQuestionSaysSoHoweverLongItsTurnWas(t *testing.T) {
	const grokID = "5b6c7d8e-4444-4abc-9def-0123456789ab"
	for name, c := range map[string]struct {
		id, words, asks string
		file            func(home string) string
		fixture         string
	}{
		"Grok Build": {programs.IDGrok, "Next I test the discount.", "Shall I test the refunds?", func(home string) string {
			return tokens.GrokSessionFile(tokens.GrokUsageFile(home, grokID))
		}, "grok-session.sqlite"},
		"Antigravity": {programs.IDAntigravity, "The tests pass.", "Shall I commit?", func(home string) string {
			return filepath.Join(agycli.Home(home), "conversations", agyConvID+".db")
		}, "antigravity_said.db"},
	} {
		for instead, asked := range map[string]bool{c.words: false, c.asks: true} {
			k, home := programs.ByID(c.id), t.TempDir()
			saidIn(t, c.fixture, c.file(home), c.words, instead)
			agyLast(t, home, map[string]string{"/work/d": agyConvID})
			panes := []CodexPane{{Name: "a", Path: "/work/d", Runtime: k.Runtime, State: CodexIdle}}
			conv := agyConvID
			if k.IsGrok() {
				conv = grokID
			}
			targets := programTargets(home, nil, panes, func(string) string { return conv }, nil)
			markAskedInFiles(panes, readPrograms(&tokens.Cache{}, targets))
			m, _, _, _ := newState(t)
			m.agents.BasicPanes, m.agents.AnswerIn = panes, answerFiles(targets)
			row := m.basicRow(panes[0])
			if row.Asked != asked || m.AskedYou(row.Key) != asked {
				t.Errorf("%s, %q: the row says %q", name, instead, row.State)
			}
			if asks, read := LastAnswer(c.id, "a line far down a long answer\n", m.AnswerFile(row.Key)); !read || asks != asked {
				t.Errorf("%s, %q: read %v, asks %v", name, instead, read, asks)
			}
			panes[0].State, panes[0].Asked = CodexWorking, false
			if markAskedInFiles(panes, readPrograms(&tokens.Cache{}, targets)); panes[0].Asked {
				t.Errorf("%s: a working agent was marked", name)
			}
		}
	}
}

func TestAGrokBuildAgentInAnotherSessionIsJudgedByItsScreen(t *testing.T) {
	const id, was, asks = "5b6c7d8e-4444-4abc-9def-0123456789ab", "Next I test the discount.", "Shall I test the refunds?"
	finished := deskScreen(t, "grok", "turn-finished")
	says := func(lines ...string) string {
		return strings.Replace(finished, "     OK. ", "     "+strings.Join(lines, "\n     ")+" ", 1)
	}
	k := programs.ByID(programs.IDGrok)
	for name, c := range map[string]struct {
		file, screen string
		asked        bool
	}{
		"another session, which says":    {asks, says("OK."), false},
		"another session, which asks":    {was, says("Shall I go on?"), true},
		"the same session, wrapped":      {asks, says("The basket page adds up again. Shall I", "test the **refunds**?", "Saved."), true},
		"the same session, a line below": {asks, says("The basket page adds up again.", "Shall I test the refunds?", "Saved."), true},
		"the same session, which says":   {was, says("The basket page adds up again.", "Next I test the discount."), false},
		"no answer on screen, file asks": {asks, deskScreen(t, "grok", "idle-empty"), true},
	} {
		home := t.TempDir()
		saidIn(t, "grok-session.sqlite", tokens.GrokSessionFile(tokens.GrokUsageFile(home, id)), was, c.file)
		pane := CodexPane{Name: "a", Path: "/work/g", Runtime: k.Runtime}
		pane.takeNote(k.Program, screenLook(k.Program)(c.screen))
		panes := []CodexPane{pane}
		targets := programTargets(home, nil, panes, func(string) string { return id }, nil)
		markAskedInFiles(panes, readPrograms(&tokens.Cache{}, targets))
		if panes[0].Asked != c.asked {
			t.Errorf("%s: the row's mark %v", name, panes[0].Asked)
		}
		if asked, read := LastAnswer(k.ID, c.screen, answerFiles(targets)[k.RowKey("a")]); !read || asked != c.asked {
			t.Errorf("%s: asks %v, read %v", name, asked, read)
		}
	}
}
