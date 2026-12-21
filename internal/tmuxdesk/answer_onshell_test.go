package tmuxdesk

import "testing"

func TestOnShellLineLooksAtTheShellsOwnLine(t *testing.T) {
	long := "please run the whole test suite again and tell me which of the tests in the scenario package failed this time"
	for _, c := range []struct {
		name, screen, text string
		want               bool
	}{
		{"on the prompt", "⏺ Done.\nKilled: 9  claude\nwrapped$ run it again\n", "run it again", true},
		{"garbled brackets", "Killed: 9  claude\nwrapped$ 00~run it again01~\n\n\n", "run it again", true},
		{"the last line of several", "wrapped$ one\nbash: one: command not found\nwrapped$ three\n", "one\ntwo\nthree", true},
		{"wrapped over two rows", "Killed: 9  claude\nwrapped$ " + long[:70] + "\n" + long[70:] + "\n", long, true},
		{"only in the conversation above", "> run it again\n⏺ I ran it again.\n❯ \nKilled: 9  claude\nwrapped$ \n", "run it again", false},
		{"nowhere", "Killed: 9  claude\nwrapped$ \n", "run it again", false},
	} {
		if got := onShellLine(c.screen, c.text); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
