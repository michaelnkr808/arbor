package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestAShortPaneKeepsTheRowTheCursorIsOn(t *testing.T) {
	d := IdentityDetail{Keys: []string{"Esc back"}}
	for i := range 20 {
		d.Lines = append(d.Lines, PageLine{Text: fmt.Sprintf("a row that takes two lines, %02d", i)})
	}
	for _, at := range []int{0, 7, 19} {
		d.Focus = at
		shown := ansi.Strip(RenderIdentityDetail(d, 20, 12))
		if !strings.Contains(shown, fmt.Sprintf("%02d", at)) || !strings.Contains(shown, "Esc back") || strings.Count(shown, "\n") != 11 {
			t.Errorf("row %d:\n%s", at, shown)
		}
	}
}
