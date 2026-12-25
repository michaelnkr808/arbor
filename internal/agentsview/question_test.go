package agentsview

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestEveryProgramHasAQuestionReader(t *testing.T) {
	for _, k := range programs.All() {
		if screenQuestions[k.ID] == nil {
			t.Errorf("%s has none", k.Name)
		}
	}
}

func TestOpenCodesQuestionIsReadFromItsBox(t *testing.T) {
	permission := tmuxdesk.Question{About: "Permission required\n$ go test ./...", Choices: "Allow once\nAlways allow\nReject"}
	side := func(row, words string) string {
		return row + strings.Repeat(" ", 104-len([]rune(row))) + words + "\n"
	}
	wide := ocConversation + side("┃", "") + side("┃  △ Permission required", "Getting started") + side("┃", "") + side("┃  $ go test ./...", "Old words here") +
		side("┃", "") + side("┃", "") + side("┃   Allow once   Always allow   Reject                ctrl+f fullscreen  ⇆ select  enter confirm", "~/code/app") + "┃\n"
	for name, c := range map[string]struct {
		screen string
		want   tmuxdesk.Question
	}{
		"permission":                  {ocPermissionScreen, permission},
		"permission, narrow":          {ocNarrowPermissionScreen, permission},
		"permission beside a sidebar": {wide, permission},
		"rejecting":                   {ocRejectScreen, tmuxdesk.Question{About: "Reject permission\nTell OpenCode what to do differently"}},
		"form": {ocFormScreen, tmuxdesk.Question{About: "Database\nThe app needs one to store its data.\nWhich database should it use?",
			Choices: "1. Postgres\n2. SQLite\n3. Type your own answer"}},
		"idle":    {ocIdleScreen, tmuxdesk.Question{}},
		"working": {ocWorkingScreen, tmuxdesk.Question{}},
	} {
		if got := ScreenQuestion(programs.ByID(programs.IDOpenCode).Program, c.screen); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}

func TestAntigravitysQuestionIsReadWithItsChoices(t *testing.T) {
	for file, want := range map[string]tmuxdesk.Question{
		"01-start.txt": {About: "Do you trust the contents of this project?\n/private/tmp/agyprobe.N7H2dg/proj\nAntigravity CLI requires permission to read, edit, and execute files here.", Choices: "Yes, I trust this folder\nNo, exit"},
		"04-perm-later.txt": {About: "Run this command?\nls", Choices: "1. Yes, run command\n2. Yes, and always allow in this conversation for commands that start with 'ls'\n" +
			"3. Yes, and always allow for commands that start with 'ls' (Persist to settings.json)\n4. No, cancel"},
		"01b-after-trust.txt": {},
	} {
		b, err := os.ReadFile("testdata/antigravity/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if got := ScreenQuestion(programs.ByID(programs.IDAntigravity).Program, string(b)); got != want {
			t.Errorf("%s:\n got %q\nwant %q", file, got, want)
		}
	}
}

func ocAsks(options string, body ...string) string {
	out := ocConversation + "┃\n┃  △ Permission required\n┃\n"
	for _, l := range body {
		out += "┃  " + l + "\n"
	}
	return out + "┃\n┃\n" + options
}

func TestAnOpenCodeCommandIsWholeOrNotRead(t *testing.T) {
	const (
		oneRow  = "┃   Allow once   Always allow   Reject                ctrl+f fullscreen  ⇆ select  enter confirm\n┃\n"
		twoRows = "┃   Allow once   Always allow   Reject\n┃\n┃  ctrl+f fullscreen  ⇆ select  enter confirm\n┃\n"
		command = `$ psql -c "select 1" --file scratch/one.sql  &&  rm -rf ~/data`
	)
	edge := len([]rune(strings.Split(oneRow, "\n")[0]))
	full := "$ " + strings.Repeat("x", edge-7) + "  rm"
	tall := []string{"$ cat <<E"}
	for range 9 {
		tall = append(tall, "a line")
	}
	for name, c := range map[string]struct{ screen, about string }{
		"narrow, a double space":                    {ocAsks(twoRows, command), "Permission required\n" + command},
		"wide, a double space":                      {ocAsks(oneRow, command), "Permission required\n" + command},
		"a command of two rows":                     {ocAsks(twoRows, "$ cd /tmp/x", "git push --force"), "Permission required\n$ cd /tmp/x\ngit push --force"},
		"a row that passes the edge":                {ocAsks(oneRow, full), ""},
		"a box at its full height":                  {ocAsks(oneRow, tall...), ""},
		"full height, narrow":                       {ocAsks(twoRows, tall[:8]...), ""},
		"no room under the command":                 {strings.Replace(ocAsks(oneRow, "$ go test"), "┃\n┃\n┃   Allow", "┃\n┃   Allow", 1), ""},
		"the top of the box is the top of the pane": {strings.TrimPrefix(ocAsks(oneRow, "$ go test"), ocConversation), ""},
		"a form with a gap in a row":                {ocConversation + "┃\n┃  Pick      one\n┃\n┃  1. A\n┃  2. B\n┃\n┃  ↑↓ select  enter submit  esc dismiss\n┃\n", ""},
	} {
		if state, _ := OpenCodeScreen(c.screen); state != CodexNeedsYou {
			t.Errorf("%s: the screen does not ask: %s", name, state)
		}
		if got := openCodeQuestion(c.screen).About; got != c.about {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.about)
		}
	}
}

func TestAnAntigravityCommandWithoutItsHeadIsNotRead(t *testing.T) {
	screen := "Requesting permission for:\n   old\n────────────────────\n   rm -rf ~/data\n\nRun this command?\n> 1. Yes, run command\n  2. No, cancel\n\n  ↑/↓ Navigate · tab Amend\nesc to cancel      accept-edits · Gemini 4 Hydrogen · high\n"
	if AntigravityAsks(screen) == "" {
		t.Fatal("the screen does not ask")
	}
	if got := antigravityQuestion(screen); got.Read() {
		t.Errorf("got %q", got)
	}
}

func TestAQuestionTheProgramShortenedIsNotRead(t *testing.T) {
	agy, err := os.ReadFile("testdata/antigravity/04-perm-later.txt")
	if err != nil {
		t.Fatal(err)
	}
	screens := map[string]func(command string) string{
		programs.IDClaudeCode: func(c string) string {
			return strings.Repeat("─", 40) + "\n Bash command\n │ " + c + "\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n Esc to cancel · Tab to amend\n"
		},
		programs.IDCodex: func(c string) string {
			return "  Would you like to run the following command?\n  $ " + c + "\n› 1. Yes, proceed (y)\n  2. No (esc)\n  Press enter to confirm or esc to cancel\n"
		},
		programs.IDOpenCode: func(c string) string {
			return strings.Replace(ocPermissionScreen, "go test ./...", c, 1)
		},
		programs.IDAntigravity: func(c string) string {
			return strings.Replace(string(agy), "   ls\n", "   "+c+"\n", 1)
		},
		programs.IDGrok: func(c string) string {
			b, err := os.ReadFile("../tmuxdesk/testdata/grok/trust-question.txt")
			if err != nil {
				t.Fatal(err)
			}
			return strings.Replace(string(b), "/private/tmp/work/grokproj2", c, 1)
		},
		programs.IDMuse: func(c string) string {
			b, err := os.ReadFile("../tmuxdesk/testdata/muse/trust-120.txt")
			if err != nil {
				t.Fatal(err)
			}
			return strings.Replace(string(b), "/private/tmp/claude-501/s/904020542473/scratchpad/musehome/work2", c, 1)
		},
	}
	for _, k := range programs.All() {
		screen := screens[k.ID]
		if got := ScreenQuestion(k.Program, screen("go test ./...")); !strings.Contains(got.About, "go test ./...") {
			t.Errorf("%s: a whole command is not read: %q", k.Name, got)
		}
		for _, c := range []string{"make all…", "make all...", "make ... (14 more lines)", "… +14 lines", "[… 40 lines] ctrl + a view all", "make (+3 lines)"} {
			if got := ScreenQuestion(k.Program, screen(c)); got.Read() {
				t.Errorf("%s: %q was read as whole: %q", k.Name, c, got)
			}
		}
	}
}

func TestTwoListsOfChoicesAreNotRead(t *testing.T) {
	form := strings.Replace(ocFormScreen, "┃  Which database", "┃  1. first\n┃  Which database", 1)
	if got := ScreenQuestion(programs.ByID(programs.IDOpenCode).Program, form); got.Read() {
		t.Errorf("got %q", got)
	}
}
