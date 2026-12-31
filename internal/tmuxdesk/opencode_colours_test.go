package tmuxdesk

import (
	"regexp"
	"strings"
	"testing"
)

func TestOpenCodeWithoutColoursSaysSoAndThatDEndsIt(t *testing.T) {
	look := realOpenCode(t, "home-empty-120")
	if why := openCodeQuitReady(look); why != "" {
		t.Fatalf("with its colours: %q", why)
	}
	plain := look
	plain.cells = openCodeCells(regexp.MustCompile("\x1b\\[[0-9;:]*m").ReplaceAllString(look.styled, ""))
	why := openCodeQuitReady(plain)
	if why != openCodeHint {
		t.Errorf("without colours: %q", why)
	}
	for _, why := range []string{why, openCodeHalfKey} {
		if got := openCodeStopWords(why); !strings.Contains(got, "like typed text") || !strings.Contains(got, "d still ends it") || len(got) > 100 {
			t.Errorf("%q: %q", why, got)
		}
	}
}

func TestTheRowOfOpenCodesBoxIsComparedToItsEndBesideASidebar(t *testing.T) {
	look := realOpenCode(t, "exit-typed-picked-120")
	q := openCodeQuit
	r := quitReaderOf(q)
	alone, ok := findQuitRow(r, quitSeen{look: look}, q)
	if !ok || !strings.Contains(alone.same, "/exit$") {
		t.Fatalf("alone: %+v %v", alone, ok)
	}
	line, at, _, _ := look.lastRow(q.Typed)
	box, _ := look.box()
	wide := look
	wide.rows = append([]string(nil), look.rows...)
	wide.rows[at] = line + strings.Repeat(" ", box.col+1+box.width-len([]rune(line))) + " sidebar"
	beside, ok := findQuitRow(r, quitSeen{look: wide}, q)
	if !ok || strings.Contains(beside.same, "sidebar") || !strings.Contains(beside.same, "/exit"+strings.Repeat(" ", 60)) {
		t.Errorf("beside a sidebar: %+v %v", beside, ok)
	}
}

func TestTheRowOfOpenCodesBoxIsReadByWhatIsTypedInIt(t *testing.T) {
	look := realOpenCode(t, "home-empty-120")
	box, _ := look.box()
	_, base, _ := look.metaColours(box)
	for i, r := range openCodeQuit.Typed {
		look.cells[box.top][box.col+openCodeTextIndent+i] = openCodeCell{r: r, fg: base}
	}
	row := []rune(look.rows[box.top])
	copy(row[box.col+openCodeTextIndent:], []rune(openCodeQuit.Typed))
	look.rows[box.top] = string(row)
	if typed, read := look.notHint(); !read || typed != openCodeQuit.Typed {
		t.Fatalf("typed %q %v", typed, read)
	}
	if got, ok := findQuitRow(quitReaderOf(openCodeQuit), quitSeen{look: look}, openCodeQuit); !ok {
		t.Errorf("/exit drawn over the hint has no row: %+v", got)
	}
}
