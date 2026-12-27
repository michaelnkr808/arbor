package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func withLightLogo(t *testing.T) {
	t.Helper()
	withTestLogos(t, true)
	AddProgramLogo(programs.IDCodex+"-light", []byte("black ink"))
	saved := CurrentPalette()
	t.Cleanup(func() { ApplyTheme(saved) })
}

const (
	codexWhite = "\x1b[38;2;162;177;2m"
	codexBlack = "\x1b[38;2;162;177;18m"
)

func TestTheLightLogoIsDrawnOnLightBackgroundsOnly(t *testing.T) {
	withLightLogo(t)
	file := func(name string) Palette {
		p, err := LoadKittyPalette(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, c := range []struct {
		name string
		p    Palette
		want string
	}{
		{"Arbor's own", ArborPalette, codexWhite},
		{"ayu", file("kitty-ayu.conf"), codexWhite},
		{"gruvbox light", file("kitty-gruvbox-light.conf"), codexBlack},
		{"ayu again", file("kitty-ayu.conf"), codexWhite},
		{"solarized light", file("kitty-solarized-light.conf"), codexBlack},
		{"a light terminal that answered", TerminalPalette(TermColours{BG: "#ffffff"}), codexBlack},
		{"a dark terminal that answered", TerminalPalette(TermColours{BG: "#201c18"}), codexWhite},
		{"no answer", NoBackgroundPalette, codexWhite},
	} {
		ApplyTheme(c.p)
		if got := DrawLogos(ProgramLogo(programs.IDCodex)); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		for _, id := range logoOrder {
			if id == programs.IDCodex {
				continue
			}
			ApplyTheme(ArborPalette)
			was := DrawLogos(ProgramLogo(id))
			ApplyTheme(c.p)
			if got := DrawLogos(ProgramLogo(id)); got != was {
				t.Errorf("%s: %s has no light logo and changed from %q to %q", c.name, id, was, got)
			}
		}
	}
}

func TestTheChosenInkReadsOnTheSelectedRowToo(t *testing.T) {
	withLightLogo(t)
	for _, name := range []string{"kitty-ayu.conf", "kitty-gruvbox-light.conf", "kitty-solarized-light.conf", "kitty-black-grey.conf"} {
		p, err := LoadKittyPalette(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		ApplyTheme(p)
		ink := rgb{255, 255, 255}
		if logoOnLight() {
			ink = rgb{}
		}
		for where, c := range map[string]string{"background": string(p.BG), "selected row": string(p.Selected)} {
			if got := contrast(ink, mustHex(t, c)); got < 4.5 {
				t.Errorf("%s: contrast %.1f on the %s %s", name, got, where, c)
			}
		}
	}
}

func TestBothInksAreSentUnderTheirOwnNumbers(t *testing.T) {
	withLightLogo(t)
	sent := string(LogoTransmit(false))
	for _, id := range []string{"i=10662146,", "i=10662162,"} {
		if strings.Count(sent, id) != 1 {
			t.Errorf("%s sent %d times", id, strings.Count(sent, id))
		}
	}
	if n := strings.Count(sent, "a=T,"); n != len(logoOrder)+1 {
		t.Errorf("%d pictures", n)
	}
}
