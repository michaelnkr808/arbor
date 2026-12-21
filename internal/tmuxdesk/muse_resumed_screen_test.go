package tmuxdesk

import "testing"

func TestAResumedMuseCodeSessionReadsIdleAtItsEmptyBox(t *testing.T) {
	screen := museCapture(t, "resumed-120")
	if state, model := MuseScreen(screen); state != MuseIdle || model != "echo" {
		t.Errorf("state %d model %q", state, model)
	}
	if why := museQuitReady(screen); why != "" {
		t.Errorf("/exit is refused: %s", why)
	}
}

func TestMuseCodesAnswerLeavesOutItsLaterRecapAndItsHint(t *testing.T) {
	for _, name := range []string{"recap-hint-120", "long-turn-hint-120", "short-turn-hint-120"} {
		want := "echo: please work on this"
		if name == "short-turn-hint-120" {
			want = "echo: hello short turn"
		}
		if got := MuseAnswer(museCapture(t, name)); got != want {
			t.Errorf("%s: answer %q, want %q", name, got, want)
		}
	}
}
