package tmuxdesk

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheListNearestTheBottomSaysWhatIsPicked(t *testing.T) {
	q := programs.ByID(programs.IDGrok).Quit()
	picked := grokScreen(t, "exit-picked")
	other := strings.Replace(picked, "❯ /exit Quit the application", "❯ /exit-now Leave this way", 1)
	talk := "  ❯ /exit  Quit the application\n"
	if other == picked || quitPicked(talk+other, q) {
		t.Error("a line of the conversation was taken for the picked one")
	}
	if !quitPicked(talk+picked, q) {
		t.Error("the picked /exit is not seen below such a line")
	}
}

func TestTheRowOfTheBoxIsItsOwn(t *testing.T) {
	const line = "  Type /exit\n"
	rule := strings.Repeat("─", 60)
	muse := func(typed string) string {
		return "  Muse Code 1.4.28\n\n" + line + "\n" + rule + "\n❯ " + typed + "\n" + rule + "\n  echo · ~/exit · Auto-review\n"
	}
	agy := func(typed string) string {
		return line + rule + "\n> " + typed + "\n" + rule + "\n  auto · ~/exit\n"
	}
	grok := func(typed string) string {
		return line + "\n  ╭" + strings.Repeat("─", 40) + "╮\n  │ ❯ " + typed + strings.Repeat(" ", 37-len(typed)) + "│\n  ╰" + strings.Repeat("─", 20) + " Grok 4.7 · auto ─╯\n\n  Enter:send\n"
	}
	for id, screen := range map[string]func(string) string{programs.IDMuse: muse, programs.IDAntigravity: agy, programs.IDGrok: grok} {
		q := programs.ByID(id).Quit()
		r := quitReaderOf(q)
		if row, ok := findQuitRow(r, quitSeen{screen: screen("my draft/exit")}, q); !ok || !strings.Contains(row.same, "my draft/exit") {
			t.Errorf("%s: %+v %v", id, row, ok)
		}
		if row, ok := findQuitRow(r, quitSeen{screen: screen("my draft/exit and more")}, q); ok {
			t.Errorf("%s: another row was taken for the box's: %+v", id, row)
		}
	}
}
