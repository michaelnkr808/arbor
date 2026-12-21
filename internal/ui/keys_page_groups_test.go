package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestKeysPageGroupsTheKeysUnderHeadings(t *testing.T) {
	v := HelpView{Title: "the one screen", Keys: HelpKeysForOne(true)}
	screen := ansi.Strip(RenderHelp(v, 120, 400))
	order := []string{"On the list", "In a diff (D)", "Everywhere"}
	at := []int{}
	for _, h := range order {
		i := strings.Index(screen, h)
		if i < 0 || len(at) > 0 && i < at[len(at)-1] {
			t.Fatalf("heading %q missing or out of order:\n%s", h, screen)
		}
		at = append(at, i)
	}
	at = append(at, len(screen))
	for g := range order {
		seen := map[string]bool{}
		for _, l := range strings.Split(screen[at[g]:at[g+1]], "\n") {
			f := strings.Fields(strings.Trim(strings.TrimSpace(l), "│"))
			if len(f) < 2 {
				continue
			}
			for _, key := range []string{"j/k", "Esc", "Tab", "D", "↵"} {
				if f[0] == key {
					if seen[key] {
						t.Errorf("%q is listed twice under %q:\n%s", key, order[g], screen[at[g]:at[g+1]])
					}
					seen[key] = true
				}
			}
		}
	}
}

func TestKeysPageLetterLineIsShort(t *testing.T) {
	for _, k := range HelpKeysForOne(true) {
		if !strings.Contains(k.Keys, "OF") {
			continue
		}
		rows, _ := helpLines(HelpView{Keys: []HelpKey{k}}, 80)
		var lines []string
		for _, r := range rows {
			if s := strings.TrimSpace(ansi.Strip(r)); s != "" && !strings.HasPrefix(s, "On ") {
				lines = append(lines, s)
			}
		}
		if len(lines) > 2 {
			t.Errorf("the agent letters take %d lines at 80 columns:\n%s", len(lines), strings.Join(lines, "\n"))
		}
	}
}

func TestKeysPageSaysWhereItIsScrolled(t *testing.T) {
	v := HelpView{Title: "x", Keys: HelpKeysForOne(true)}
	end := HelpMaxScroll(v, 120, 20)
	for _, c := range []struct {
		scroll int
		want   string
	}{{0, "top"}, {end / 2, "%"}, {end, "end"}} {
		v.Scroll = c.scroll
		foot := ""
		for _, l := range strings.Split(ansi.Strip(RenderHelp(v, 120, 20)), "\n") {
			if strings.Contains(l, "j/k scroll") {
				foot = l
			}
		}
		if !strings.Contains(foot, c.want) {
			t.Errorf("scrolled to %d of %d: the hint line %q does not say %q", c.scroll, end, foot, c.want)
		}
	}
}
