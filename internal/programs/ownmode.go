package programs

import "strings"

const AsksFirst = "asks first"

func (k Kind) OwnModeWords() string {
	if k.OwnMode == "" {
		return "the program's own mode"
	}
	return k.OwnMode
}

func (k Kind) PermissionWord(skip bool) string {
	switch {
	case skip:
		return "skip"
	case k.OwnMode == AsksFirst:
		return "ask"
	}
	return k.OwnModeWords()
}

func (k Kind) PermissionSwitch() string {
	if k.OwnMode == AsksFirst {
		return "ask/skip"
	}
	return "own mode/skip"
}

func OwnModes() string {
	var order []string
	names := map[string][]string{}
	for _, k := range kinds {
		words := k.OwnModeWords()
		if k.OwnModeMore != "" {
			words += ", " + k.OwnModeMore
		}
		if names[words] == nil {
			order = append(order, words)
		}
		names[words] = append(names[words], k.Name)
	}
	out := make([]string, len(order))
	for i, words := range order {
		out[i] = JoinNames(names[words], "and") + ": " + words + "."
	}
	for _, k := range kinds {
		if k.OwnModeExcept != "" {
			out = append(out, k.OwnModeExcept)
		}
	}
	return strings.Join(out, " ")
}
