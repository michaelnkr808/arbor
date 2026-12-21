package programs

import (
	"slices"
	"testing"
)

func TestReportWordsAreOneTOMLListOfTheCommand(t *testing.T) {
	l := ByProgram("codex").Launch()
	got := l.ReportWords([]string{"/opt/my tools/arbor", "codex-turn", "--config-dir", "/h/x\"y\\z\n\t'#{x}$HOME"})
	want := []string{"-c", `notify=["/opt/my tools/arbor","codex-turn","--config-dir","/h/x\"y\\z\u000A\u0009'#{x}$HOME"]`}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if got := l.ReportWords([]string{"/bin/arbor\xff"}); got != nil {
		t.Errorf("a word that is not UTF-8: %q", got)
	}
	if got := l.ReportWords(nil); got != nil {
		t.Errorf("no command: %q", got)
	}
	for _, k := range All() {
		if !k.Learns(ConversationReported) && k.Launch().ReportWords([]string{"x"}) != nil {
			t.Errorf("%s takes report words but does not learn its conversation from them", k.Name)
		}
		if k.Learns(ConversationReported) && k.Launch().ReportWords([]string{"x"}) == nil {
			t.Errorf("%s learns its conversation from a report it can't be given", k.Name)
		}
	}
}
