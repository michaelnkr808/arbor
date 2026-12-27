package docs

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"os"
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
