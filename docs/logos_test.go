package docs

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestEveryProgramHasItsLogoInANormalBuild(t *testing.T) {
	ui.SetProgramLogos(true)
	t.Cleanup(func() { ui.SetProgramLogos(false) })
	sent := string(ui.LogoTransmit(false))
	for _, k := range programs.All() {
		if ui.ProgramLogo(k.ID) == "" {
			t.Errorf("%s has no logo in this build", k.ID)
			continue
		}
		data, err := os.ReadFile("logos/" + k.ID + ".png")
		if err != nil {
			t.Error(err)
			continue
		}
		pic, err := png.Decode(bytes.NewReader(data))
		if err != nil || pic.Bounds().Dx() != 64 || pic.Bounds().Dy() != 64 {
			t.Errorf("%s: not a 64 by 64 picture: %v", k.ID, err)
		}
		enc := base64.StdEncoding.EncodeToString(data)
		if !strings.Contains(sent, enc[:min(4096, len(enc))]) {
			t.Errorf("%s: its picture is not what a terminal is sent", k.ID)
		}
	}
}

func TestALightLogoIsTheSameShapeInBlack(t *testing.T) {
	names, err := filepath.Glob("logos/*-light.png")
	if err != nil || !slices.Contains(names, "logos/codex-light.png") {
		t.Fatalf("light logos %v, %v", names, err)
	}
	sent := string(ui.LogoTransmit(false))
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		enc := base64.StdEncoding.EncodeToString(data)
		if !strings.Contains(sent, enc[:min(4096, len(enc))]) {
			t.Errorf("%s is not sent to the terminal", name)
		}
		light, dark := picture(t, name), picture(t, strings.Replace(name, "-light", "", 1))
		if light.Bounds() != dark.Bounds() {
			t.Fatalf("%s: %v, the other %v", name, light.Bounds(), dark.Bounds())
		}
		for y := range light.Bounds().Dy() {
			for x := range light.Bounds().Dx() {
				r, g, b, a := light.At(x, y).RGBA()
				if _, _, _, was := dark.At(x, y).RGBA(); r+g+b != 0 || a != was {
					t.Fatalf("%s at %d,%d: ink %d %d %d, alpha %d, was %d", name, x, y, r, g, b, a, was)
				}
			}
		}
	}
}

func picture(t *testing.T, name string) image.Image {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	pic, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return pic
}

func TestTheDocsSayWhatArborSetsInTmux(t *testing.T) {
	for _, name := range []string{"reference/settings.md", "reference/views-and-keys.md"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Contains(text, "changes no setting of tmux") || strings.Contains(text, "In a build that carries the programs' logos") {
			t.Errorf("%s still has the old words", name)
		}
		if !strings.Contains(text, "allow-passthrough") || !strings.Contains(text, "its own pane") {
			t.Errorf("%s does not say what Arbor sets on its own pane", name)
		}
	}
}
