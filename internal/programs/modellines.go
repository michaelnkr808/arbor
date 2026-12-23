package programs

import (
	"regexp"
	"strings"
)

var listedName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._:@-]*(/[A-Za-z0-9_][A-Za-z0-9._:@-]*)*$`)

func ValidListedName(name string) bool {
	return len(name) <= MaxModelName && listedName.MatchString(name)
}

const bulletHeading = "Available models:"

func ParseListed(format CatalogFormat, output string) (names []string, leftOut int) {
	if len(output) > MaxModelsOutput {
		output = output[:MaxModelsOutput]
		output = output[:strings.LastIndexByte(output, '\n')+1]
	}
	under := format != CatalogBulletLines
	seen := map[string]bool{}
	for line := range strings.SplitSeq(output, "\n") {
		if len(line) > maxModelLine {
			continue
		}
		name := strings.TrimSpace(ansiCode.ReplaceAllString(line, ""))
		if !under {
			under = name == bulletHeading
			continue
		}
		marked := false
		if format == CatalogBulletLines {
			name = strings.TrimSuffix(name, " (default)")
			for _, mark := range []string{"* ", "- "} {
				rest, had := strings.CutPrefix(name, mark)
				name, marked = rest, marked || had
			}
			name = strings.TrimSpace(name)
		}
		if name == "" || seen[name] || !marked && strings.ContainsAny(name, " \t") {
			continue
		}
		seen[name] = true
		switch {
		case !ValidListedName(name):
			leftOut++
		case len(names) < MaxModels:
			names = append(names, name)
		}
	}
	return names, leftOut
}

func (k Kind) ModelList() (ok bool, reason string) {
	if _, listed := k.ModelCatalog(); listed || len(k.launch.Models.Fixed) > 0 {
		return true, ""
	}
	return false, k.noModelList
}
