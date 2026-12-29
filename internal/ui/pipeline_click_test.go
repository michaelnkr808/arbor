package ui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func clickFacts() pipeline.TeamFacts {
	f := teamBusyFacts(teamNow)
	kinds := programs.All()
	for i := range f.Members {
		f.Members[i].Agent.Program = kinds[i%len(kinds)].ID
	}
	return f
}

func clickDraw(f pipeline.TeamFacts, sel string, w, h int) (pipeline.Team, *LightPage, []string) {
	team := pipeline.BuildTeam(f)
	page := &LightPage{}
	lines := RenderTeam(TeamView{Team: team, Selected: sel, Now: f.Now, Status: teamStatus(f.Now), Page: page}, w, h)
	return team, page, stripAll(lines)
}

func clickCells(page *LightPage, lines []string, w int) map[string]string {
	got := map[string]string{}
	for y, l := range lines {
		row := map[string]string{}
		for x := 0; x < w; x++ {
			if id, ok := page.BoxAt(x, y); ok {
				row[id] += ansi.Cut(l, x, x+1)
			}
		}
		for id, s := range row {
			got[id] += s + "\n"
		}
	}
	return got
}

func clickColumn(t *testing.T, lines []string, part string) (int, int) {
	t.Helper()
	for y, l := range lines {
		if i := strings.Index(l, part); i >= 0 {
			return ansi.StringWidth(l[:i]), y
		}
	}
	t.Fatalf("no %q in\n%s", part, strings.Join(lines, "\n"))
	return 0, 0
}

func clickEveryBoxHoldsItsName(t *testing.T, team pipeline.Team, page *LightPage, lines []string, w int) {
	t.Helper()
	got := clickCells(page, lines, w)
	for _, n := range team.Nodes {
		name := n.Name
		if n.Kind == pipeline.NodeYou {
			name = "you"
		}
		if !strings.Contains(got[n.ID], string([]rune(name)[:min(4, len([]rune(name)))])) {
			t.Errorf("%d wide: the box of %q holds %q\n%s", w, name, got[n.ID], strings.Join(lines, "\n"))
		}
	}
}

func TestClickPlacesAreTheDrawnBoxesWideAndNarrow(t *testing.T) {
	for _, size := range [][2]int{{170, 50}, {120, 40}, {80, 40}, {60, 40}} {
		team, page, lines := clickDraw(clickFacts(), "k-tester", size[0], size[1])
		clickEveryBoxHoldsItsName(t, team, page, lines, size[0])
		for _, part := range []string{"══ ", "┄┄ "} {
			x, y := clickColumn(t, lines, part)
			if id, ok := page.BoxAt(x, y); ok && size[0] < 100 {
				t.Errorf("%v: %q belongs to the box %q", size, part, id)
			}
		}
	}
}

func TestClickOnAWideArrowOrChipHitsNoBox(t *testing.T) {
	_, page, lines := clickDraw(clickFacts(), "k-tester", 170, 50)
	for _, part := range []string{"Test #390 a", "asks · 6m", "no PR yet", "work ", "asked to:", "1 needs you"} {
		x, y := clickColumn(t, lines, part)
		if id, ok := page.BoxAt(x, y); ok && part != "1 needs you" {
			t.Errorf("%q at %d,%d belongs to the box %q\n%s", part, x, y, id, strings.Join(lines, "\n"))
		}
	}
	for _, at := range [][2]int{{-1, 5}, {5, -1}, {170, 5}, {5, 50}} {
		if id, ok := page.BoxAt(at[0], at[1]); ok {
			t.Errorf("outside the page at %v: %q", at, id)
		}
	}
}

func TestClickPlacesWithWideCharactersAndLogosInNames(t *testing.T) {
	f := clickFacts()
	for i := range f.Members {
		if f.Members[i].Agent.Key == "k-auditor" {
			f.Members[i].Agent.Name = "監査担当の人"
			f.Specialists[0] = "監査担当の人"
		}
	}
	was := ProgramLogosOn()
	SetProgramLogos(true)
	defer SetProgramLogos(was)
	for _, size := range [][2]int{{170, 50}, {90, 40}} {
		team, page, lines := clickDraw(f, "k-tester", size[0], size[1])
		got := clickCells(page, lines, size[0])
		found := false
		for _, n := range team.Nodes {
			if n.Name != "監査担当の人" {
				continue
			}
			found = strings.Contains(strings.ReplaceAll(got[n.ID], " ", ""), "監査")
			x, y := clickColumn(t, lines, "監査")
			for _, dx := range []int{0, 1, 2, 3} {
				if id, _ := page.BoxAt(x+dx, y); id != n.ID {
					t.Errorf("%v: cell %d of the name is %q, want %q", size, dx, id, n.ID)
				}
			}
		}
		if !found {
			t.Errorf("%v: the box of the wide name does not hold it: %v", size, got)
		}
	}
}

func clickCrowd() pipeline.TeamFacts {
	f := clickFacts()
	for i := range 14 {
		name := "crowd-" + strconv.Itoa(i)
		f.Members = append(f.Members, pipeline.TeamMember{Agent: teamAgent("k-"+name, name, "agent", pipeline.StateIdle), Specialist: true})
		f.Specialists = append(f.Specialists, name)
	}
	return f
}

func TestClickPlacesFollowAScrolledOrFoldedDiagram(t *testing.T) {
	for _, size := range [][2]int{{170, 44}, {80, 24}} {
		for _, sel := range []string{"k-tester", "k-crowd-13"} {
			team, page, lines := clickDraw(clickCrowd(), sel, size[0], size[1])
			if !strings.Contains(strings.Join(lines, "\n"), "more agents") {
				t.Fatalf("%v %s: nothing is folded away\n%s", size, sel, strings.Join(lines, "\n"))
			}
			got := clickCells(page, lines, size[0])
			shown := 0
			for _, n := range team.Nodes {
				if !strings.HasPrefix(n.Name, "crowd-") {
					continue
				}
				if cells := got[n.ID]; cells != "" {
					shown++
					if !strings.Contains(cells, "crowd-") {
						t.Errorf("%v %s: the box of %s holds %q", size, sel, n.Name, cells)
					}
				}
			}
			if shown == 0 || shown == 14 {
				t.Errorf("%v %s: %d of the crowd can be clicked", size, sel, shown)
			}
			if got[sel] == "" {
				t.Errorf("%v: the selected box %s cannot be clicked", size, sel)
			}
			x, y := clickColumn(t, lines, "more agents")
			if id, ok := page.BoxAt(x, y); ok {
				t.Errorf("%v: the fold line belongs to %q", size, id)
			}
		}
	}
}
