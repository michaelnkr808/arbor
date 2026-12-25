package modellist

import (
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
