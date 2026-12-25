package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func pairScene(t *testing.T, k programs.Kind) *Model {
	t.Helper()
	e := notesFor(t, k)
	e.m.remote.drafts = []remoteDraft{{who: alphaThere, name: "alpha", text: "for alpha"}}
	inPlace(e.m)
	return e.m
}

func pairFiled(t *testing.T, m *Model, said string) []string {
	t.Helper()
	got := undelivered(t, m)
	if len(got) != 2 {
		t.Fatalf("%d files, want one for the message and one for the notes: %q", len(got), got)
	}
	all := strings.Join(got, "\n")
	for _, text := range []string{"for alpha", "say why this file is new", "keep it lowercase"} {
		if n := strings.Count(all, text); n != 1 {
			t.Errorf("%q is filed %d times", text, n)
		}
	}
	dirs := map[string]bool{}
	var paths []string
	for _, path := range m.quitFiled {
		dirs[filepath.Dir(path)] = true
		paths = append(paths, path)
	}
	if len(dirs) != 1 || len(paths) != 2 || strings.Contains(said, "lost") {
		t.Errorf("filed in %v, said %q", paths, said)
	}
	for dir := range dirs {
		if !strings.Contains(said, dir) {
			t.Errorf("%q does not name %s", said, dir)
		}
	}
	slices.Sort(paths)
	return paths
}

func pairTexts(t *testing.T, m *Model) []string {
	t.Helper()
	var texts []string
	for _, file := range undelivered(t, m) {
		_, text, _ := strings.Cut(file, "\n\n")
		texts = append(texts, text)
	}
	slices.Sort(texts)
	return texts
}

func TestQuittingAndReopeningFileTheSameTextsOnce(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		quits := pairScene(t, k)
		quits.closeOverlay()
		qAsks(t, quits, "are not sent; their text is in ")
		pairFiled(t, quits, quits.quitQuestion())
		if !isQuit(pressCmd(quits, "y")) {
			t.Fatalf("y did not quit: %q", quits.notice)
		}
		quits.Shutdown()
		pairFiled(t, quits, quits.QuitNote())

		reopens := pairScene(t, k)
		reopens.quitOrAsk()
		byQ := pairTexts(t, reopens)
		reopens.quitAnswer(keyMsg("n"))
		if cmd := reopens.updateAnswer(true); cmd != nil || reopens.Reopen() {
			t.Fatal("the first y reopened with text not sent")
		}
		before := pairFiled(t, reopens, reopens.home.update.why)
		if n := strings.Count(reopens.home.update.why, filepath.Dir(before[0])); n != 1 {
			t.Errorf("%d places named: %q", n, reopens.home.update.why)
		}
		reopens.updateWait(false)
		if cmd := reopens.updateAnswer(true); !isQuit(cmd) || !reopens.Reopen() {
			t.Fatalf("the second y did not reopen: %q", reopens.home.update.why)
		}
		reopens.Shutdown()
		if after := pairFiled(t, reopens, reopens.QuitNote()); !slices.Equal(before, after) {
			t.Errorf("the files moved from %v to %v", before, after)
		}
		if got := pairTexts(t, reopens); !slices.Equal(byQ, got) {
			t.Errorf("q filed %q, the reopen %q", byQ, got)
		}
	})
}

func TestQWhileTheReopenAsksKeepsTheSameFiles(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		m := pairScene(t, k)
		m.updateAnswer(true)
		before := pairFiled(t, m, m.home.update.why)
		m.quitOrAsk()
		m.updateWait(false)
		if after := pairFiled(t, m, m.quitQuestion()); !m.quitAsk || !slices.Equal(before, after) {
			t.Fatalf("asks %v, files %v, before %v", m.quitAsk, after, before)
		}
		if !isQuit(m.quitAnswer(keyMsg("y"))) || m.Reopen() {
			t.Fatal("y to q did not just quit")
		}
		m.Shutdown()
		if after := pairFiled(t, m, m.QuitNote()); !slices.Equal(before, after) {
			t.Errorf("the files moved from %v to %v", before, after)
		}
	})
}

func TestNTakesTheFilesAwayForBothAndWhatIsUnderWayHoldsTheReopen(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		m := pairScene(t, k)
		kept := func(what string) {
			t.Helper()
			if n, _ := m.agents.UnsentNotes(); n != 2 || len(m.remote.drafts) != 1 || len(undelivered(t, m)) != 0 || m.Reopen() {
				t.Fatalf("%s: %d notes, %d drafts, files %q, reopens %v", what, n, len(m.remote.drafts), undelivered(t, m), m.Reopen())
			}
		}
		m.quitOrAsk()
		pairFiled(t, m, m.quitQuestion())
		m.quitAnswer(keyMsg("n"))
		kept("n to q")
		m.agents.Inner().Answer.Busy = true
		if cmd := m.updateAnswer(true); cmd != nil || m.home.update.why != "a message is being typed into an agent" {
			t.Fatalf("not held: %q", m.home.update.why)
		}
		kept("while a message is typed")
		m.agents.Inner().Answer.Busy = false
		m.updateWait(false)
		pairFiled(t, m, m.home.update.why)
		m.updateAnswer(false)
		kept("n to the reopen")
	})
}
