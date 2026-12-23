package ui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func lightColours(t *testing.T, p termenv.Profile) {
	t.Helper()
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(p)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
}

var lightPalettes = map[string]Palette{
	"arbor":    ArborPalette,
	"light":    {BG: "#ffffff", Border: "#cccccc", Text: "#222222", Dim: "#666666", Accent: "#885500", Needs: "#b04a10", Working: "#2255bb", Selected: "#eeeeee", Done: "#2a7a2a", Killed: "#aa2222"},
	"terminal": {BG: "", Border: "8", Text: "", Dim: "8", Accent: "3", Needs: "3", Working: "4", Selected: "", Done: "2", Killed: "1"},
}

var lightKinds = map[string][]pipeline.Light{
	"work": {{Kind: pipeline.LightWork, Route: []string{"k-lead", "k-tester"}, At: 0.5}},
	"pass": {{Kind: pipeline.LightPass, Route: []string{"k-tester", "k-lead", "k-web"}, At: 0.6}},
	"need": {{Kind: pipeline.LightNeed, Route: []string{"k-web", pipeline.YouID}, At: 0.4}},
	"move": {{Kind: pipeline.LightPass, Route: []string{pipeline.StepID(pipeline.InReview), pipeline.StepID(pipeline.YourWord)}, At: 0.5}},
}

func litView(lights []pipeline.Light, fade float64) TeamView {
	return TeamView{Team: pipeline.BuildTeam(teamBusyFacts(teamNow)), Selected: "k-tester", Now: teamNow, Status: teamStatus(teamNow), Keys: "↵ open", Lights: lights, Fade: fade}
}

func TestLightsChangeOnlyColour(t *testing.T) {
	was := basePalette
	t.Cleanup(func() { ApplyTheme(was) })
	for name, p := range lightPalettes {
		ApplyTheme(p)
		for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI} {
			lightColours(t, profile)
			for _, sz := range [][2]int{{170, 50}, {120, 34}, {80, 24}} {
				still := RenderTeam(litView(nil, 0), sz[0], sz[1])
				for kind, lights := range lightKinds {
					lit := false
					v := litView(lights, 0)
					v.Lit = &lit
					got := RenderTeam(v, sz[0], sz[1])
					if !reflect.DeepEqual(stripAll(got), stripAll(still)) {
						t.Errorf("%s %v %v %s: the text changed", name, profile, sz, kind)
					}
					if changed := !reflect.DeepEqual(got, still); changed != lit && !lit {
						t.Errorf("%s %v %v %s: drawn %v, said %v", name, profile, sz, kind, changed, lit)
					}
					if kind != "move" && !lit {
						t.Errorf("%s %v %v: no %s light on screen", name, profile, sz, kind)
					}
				}
			}
		}
	}
}

func TestInAPlainTerminalALightIsOneMarkOfTheSameWidth(t *testing.T) {
	lightColours(t, termenv.Ascii)
	for _, sz := range [][2]int{{170, 50}, {120, 34}, {80, 24}} {
		still := RenderTeam(litView(nil, 0), sz[0], sz[1])
		marks := 0
		for i := range 20 {
			lights := []pipeline.Light{{Kind: pipeline.LightPass, Route: []string{"k-lead", "k-tester"}, At: float64(i) / 20}}
			got := RenderTeam(litView(lights, 1), sz[0], sz[1])
			for row := range got {
				if ansi.StringWidth(got[row]) != sz[0] {
					t.Fatalf("%v: row %d is %d wide", sz, row, ansi.StringWidth(got[row]))
				}
				a, b := []rune(got[row]), []rune(still[row])
				if len(a) != len(b) {
					t.Fatalf("%v: row %d has %d runes, want %d", sz, row, len(a), len(b))
				}
				for c := range a {
					if a[c] == b[c] {
						continue
					}
					marks++
					if a[c] != plainLight || !wireRune(b[c]) || arrowRune(b[c]) {
						t.Errorf("%v: %q became %q", sz, b[c], a[c])
					}
				}
			}
		}
		if marks == 0 {
			t.Errorf("%v: no mark moved", sz)
		}
	}
}

func TestEveryProgramsLightIsTheSame(t *testing.T) {
	lightColours(t, termenv.TrueColor)
	var first []string
	for _, k := range programs.All() {
		f := teamBusyFacts(teamNow)
		for i := range f.Members {
			f.Members[i].Agent.Program = k.ID
		}
		draw := func(l []pipeline.Light) []string {
			return RenderTeam(TeamView{Team: pipeline.BuildTeam(f), Now: teamNow, Status: teamStatus(teamNow), Lights: l}, 170, 50)
		}
		still, lit := draw(nil), draw(lightKinds["work"])
		var changed []string
		for i := range lit {
			if lit[i] != still[i] {
				changed = append(changed, ansi.Strip(lit[i]))
			}
		}
		if len(changed) == 0 {
			t.Errorf("%s: no light", k.Name)
		}
		if first == nil {
			first = changed
		}
		if len(changed) != len(first) {
			t.Errorf("%s: %d rows lit, want %d", k.Name, len(changed), len(first))
		}
	}
}

func TestTheOwnersBoxFadesOnlyWhileSomethingNeedsYou(t *testing.T) {
	lightColours(t, termenv.TrueColor)
	for _, sz := range [][2]int{{170, 50}, {80, 24}} {
		still, low := RenderTeam(litView(nil, 0), sz[0], sz[1]), RenderTeam(litView(nil, 1), sz[0], sz[1])
		if reflect.DeepEqual(still, low) || !reflect.DeepEqual(stripAll(still), stripAll(low)) {
			t.Errorf("%v: the owner's box does not fade by colour alone", sz)
		}
		if still[0] != low[0] {
			t.Errorf("%v: the count line moves", sz)
		}
		v := litView(nil, 1)
		f := teamBusyFacts(teamNow)
		f.Needs = nil
		v.Team = pipeline.BuildTeam(f)
		calm := v
		calm.Fade = 0
		if !reflect.DeepEqual(RenderTeam(v, sz[0], sz[1]), RenderTeam(calm, sz[0], sz[1])) {
			t.Errorf("%v: the box fades with nothing waiting", sz)
		}
	}
}

func TestTheFadeStaysReadableOnEveryPalette(t *testing.T) {
	was := basePalette
	t.Cleanup(func() { ApplyTheme(was) })
	for name, p := range lightPalettes {
		ApplyTheme(p)
		c := FadeColour(ThemeNeeds, 1)
		if c == "" {
			t.Errorf("%s: no colour", name)
		}
		fg, ok1 := parseHex(string(c))
		bg, ok2 := parseHex(string(ThemeBG))
		if ok1 && ok2 && contrast(fg, bg) < minFadeContrast {
			t.Errorf("%s: contrast %.2f at the lowest point", name, contrast(fg, bg))
		}
		if c == ThemeNeeds {
			t.Errorf("%s: nothing fades", name)
		}
	}
}

func TestTheNeedsYouHeadingFadesAndNothingElseOnTheListDoes(t *testing.T) {
	lightColours(t, termenv.TrueColor)
	draw := func(kind OneKind, fade float64) string {
		return renderOneRow(OneRow{Kind: kind, Name: "needs you · 2", Fade: fade}, 40)
	}
	if a, b := draw(OneNeedsHead, 0), draw(OneNeedsHead, 1); a == b || ansi.Strip(a) != ansi.Strip(b) {
		t.Error("the heading does not fade by colour alone")
	}
	if a, b := draw(OneAgent, 0), draw(OneAgent, 1); a != b {
		t.Error("an agent's row fades")
	}
}

func TestThePictureStaysStill(t *testing.T) {
	lightColours(t, termenv.TrueColor)
	still := strings.Join(TeamPicture(litView(nil, 0), 170), "\n")
	if still != ansi.Strip(still) {
		t.Fatal("the picture has colours")
	}
	for kind, lights := range lightKinds {
		if got := strings.Join(TeamPicture(litView(lights, 1), 170), "\n"); got != still {
			t.Errorf("a %s light is in the picture", kind)
		}
	}
	lightColours(t, termenv.Ascii)
	if got := strings.Join(TeamPicture(litView(lightKinds["pass"], 1), 170), "\n"); got != still {
		t.Error("a mark is in the picture")
	}
}

func TestTheFadeStaysReadableInTheColoursATerminalReallyShows(t *testing.T) {
	was := basePalette
	t.Cleanup(func() { ApplyTheme(was) })
	palettes := map[string]Palette{"arbor": ArborPalette, "light": lightPalettes["light"]}
	for _, conf := range []string{"kitty-ayu.conf", "kitty-gruvbox-light.conf", "kitty-solarized-light.conf", "kitty-black-grey.conf"} {
		p, err := LoadKittyPalette("testdata/" + conf)
		if err != nil {
			t.Fatal(err)
		}
		palettes[conf] = p
	}
	for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256} {
		lightColours(t, profile)
		for name, p := range palettes {
			ApplyTheme(p)
			bg := mustHex(t, string(ThemeBG))
			shown := func(c lipgloss.Color) rgb {
				return mustHex(t, termenv.ConvertToRGB(profile.Color(string(c))).Hex())
			}
			if FadeColour(ThemeNeeds, 1) == ThemeNeeds {
				t.Errorf("%s, profile %v: nothing fades", name, profile)
			}
			for i := range 21 {
				c := shown(FadeColour(ThemeNeeds, float64(i)/20))
				for _, back := range []rgb{bg, shown(ThemeBG)} {
					if got := contrast(c, back); got < minFadeContrast {
						t.Errorf("%s, profile %v, level %d: contrast %.2f", name, profile, i, got)
					}
				}
			}
		}
	}
}
