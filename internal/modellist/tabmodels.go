package modellist

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/keys"
)

const maxTabLines = 500

const maxSettingsRead = 1 << 20

var effortWords = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"}

var parenWord = regexp.MustCompile(`^(.*\S)\s+\(([A-Za-z]+)\)$`)

type tabLine struct {
	slug, display, base, effort string
}

// ParseTabLines reads a program's model list written one model per line as
// the name its model flag takes, a tab and the name the program shows. Lines
// without both, a name the flag can't take and a name already read are
// skipped. Lines whose display names share a base and end in a parenthesized
// effort word (and whose names are the same stem and that word) are one
// model with those efforts, lowest first, named by the name of the level it
// starts on; any other line is a model of its
// own with no efforts. saved is the display name the person's own settings
// hold: its model, or else the first line's, is the one whose effort a model
// starts on when none is chosen.
func ParseTabLines(out, saved string) []Model {
	var lines []tabLine
	seen := map[string]bool{}
	for _, raw := range strings.Split(out, "\n") {
		slug, display, ok := strings.Cut(strings.TrimRight(raw, "\r"), "\t")
		slug, display = strings.TrimSpace(slug), strings.TrimSpace(display)
		if !ok || slug == "" || display == "" || seen[slug] || !keys.ValidAgentModelName(slug) {
			continue
		}
		seen[slug] = true
		l := tabLine{slug: slug, display: display, base: display}
		if m := parenWord.FindStringSubmatch(display); m != nil && slices.Contains(effortWords, strings.ToLower(m[2])) {
			l.base, l.effort = m[1], strings.ToLower(m[2])
		}
		lines = append(lines, l)
		if len(lines) == maxTabLines {
			break
		}
	}
	groups := map[string][]tabLine{}
	for _, l := range lines {
		if l.effort != "" {
			groups[l.base] = append(groups[l.base], l)
		}
	}
	var models []Model
	done := map[string]bool{}
	for _, l := range lines {
		g := groups[l.base]
		folds := foldable(g)
		switch {
		case l.effort == "" || !folds:
			models = append(models, Model{Name: l.slug, Display: l.display, Saved: saved != "" && l.display == saved})
		case !done[l.base]:
			done[l.base] = true
			models = append(models, folded(l.base, g, saved))
		}
	}
	return models
}

func foldable(g []tabLine) bool {
	if len(g) < 2 {
		return false
	}
	stem, ok := strings.CutSuffix(g[0].slug, "-"+g[0].effort)
	if !ok || stem == "" {
		return false
	}
	for _, l := range g {
		if l.slug != stem+"-"+l.effort {
			return false
		}
	}
	return true
}

func folded(base string, g []tabLine, saved string) Model {
	m := Model{Display: base, Variants: map[string]string{}, DefaultEffort: g[0].effort}
	for _, l := range g {
		m.Variants[l.effort] = l.slug
		if saved != "" && l.display == saved {
			m.DefaultEffort, m.Saved = l.effort, true
		}
	}
	m.Name = m.Variants[m.DefaultEffort]
	for _, e := range effortWords {
		if _, ok := m.Variants[e]; ok {
			m.Efforts = append(m.Efforts, e)
		}
	}
	return m
}

func savedAntigravityModel() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	f, err := os.Open(filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"))
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSettingsRead))
	if err != nil {
		return ""
	}
	var s struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(data, &s) != nil {
		return ""
	}
	return strings.TrimSpace(s.Model)
}
