package agentsview

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAMuseCodeRowSaysWhyItIsNotIdle(t *testing.T) {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("..", "tmuxdesk", "testdata", "muse", name+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for name, want := range map[string]string{
		"home-draft-120":      "a message is being written in its box",
		"working-120":         "it is working",
		"trust-120":           "it is asking a question",
		"shell-mode-120":      "its input box is not on screen",
		"short-turn-hint-120": "",
		"resumed-120":         "",
	} {
		if want != "" {
			want = "not idle: " + want
		}
		if got := screenNotIdle("muse", read(name)); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := unreadNotIdle("muse"); got != "not idle: "+tmuxdesk.MuseUnreadWhy {
		t.Errorf("unread: %q", got)
	}
}
