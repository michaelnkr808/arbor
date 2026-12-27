package docs

import (
	"embed"
	"strings"

	"github.com/michaelnkr808/arbor/internal/ui"
)

//go:embed logos/*.png
var logoFiles embed.FS

func init() {
	entries, err := logoFiles.ReadDir("logos")
	if err != nil {
		return
	}
	for _, e := range entries {
		data, err := logoFiles.ReadFile("logos/" + e.Name())
		if err == nil {
			ui.AddProgramLogo(strings.TrimSuffix(e.Name(), ".png"), data)
		}
	}
}
