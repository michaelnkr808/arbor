package modellist

import (
	"regexp"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const planMode = "opusplan"

func ShortTitle(k programs.Kind, model string) string {
	if short := ShortName(k, model); short != "" && short != planMode {
		return strings.ToUpper(short[:1]) + short[1:]
	}
	return model
}

func ShortName(k programs.Kind, said string) string {
	said = strings.ToLower(said)
	if strings.Contains(strings.ReplaceAll(said, " ", ""), planMode) {
		return planMode
	}
	for _, name := range k.Launch().Models.Fixed {
		if strings.Contains(said, name) {
			return name
		}
	}
	return ""
}

func ShortCovers(short, model string) bool {
	model = strings.ToLower(model)
	if short == planMode {
		return strings.Contains(model, "opus") || strings.Contains(model, "sonnet")
	}
	return short != "" && strings.Contains(model, short)
}

func PickKept(short, recorded string) bool {
	return recorded == short || short != planMode && recorded != planMode && ShortCovers(short, recorded)
}

var (
	saidVersion = regexp.MustCompile(`\d+(?:[.-]\d+)*`)
	idVersion   = regexp.MustCompile(`(?:^|-)(\d{1,2}(?:[.-]\d{1,2})*)(?:-|\[|$)`)
)

func NamesModel(k programs.Kind, said, id string) bool {
	said, id = strings.ToLower(said), strings.ToLower(id)
	if said == "" || id == "" {
		return false
	}
	if strings.Contains(said, id) {
		return true
	}
	short := ShortName(k, said)
	if !ShortCovers(short, id) {
		return false
	}
	name, _, _ := strings.Cut(strings.ReplaceAll(said, "[", "("), "(")
	want, got := saidVersion.FindString(name), idVersion.FindStringSubmatch(id)
	return short == planMode || want == "" || got == nil || strings.ReplaceAll(want, ".", "-") == strings.ReplaceAll(got[1], ".", "-")
}

func SaysDefault(said string) bool {
	return strings.HasPrefix(strings.ToLower(said), "default")
}
