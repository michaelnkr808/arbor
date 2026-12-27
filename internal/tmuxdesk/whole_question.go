package tmuxdesk

import (
	"slices"
	"strings"
)

func WholeQuestion(block string, above []string) (lines []string, whole bool) {
	all := strings.Split(block, "\n")
	first, last := all[0], all[len(all)-1]
	asked := func(question string) int {
		for i := len(above) - 1; i >= 0; i-- {
			if strings.HasPrefix(above[i], question) {
				return i
			}
		}
		return -1
	}
	switch {
	case strings.Contains(last, claudeFooter) && strings.Contains(last, claudeAmend):
		return above, plainRule(first) && asked(claudeQuestion) >= 0
	case strings.Contains(last, codexFooter):
		i := asked(codexQuestion)
		return above[max(0, i):], i >= 0
	case choiceFooter(last):
		if described := choiceWithNotes(all[:len(all)-1]); described != nil {
			above = described
		}
		return above, plainRule(first) && len(all) > 1 && choiceHeader(all[1])
	case strings.Contains(last, trustFooter) && slices.ContainsFunc(all, func(l string) bool { return trustOption(l) != 0 }):
		return above, slices.ContainsFunc([]string{"Accessing workspace", trustAddHeader, "Do you trust the files in this folder"}, func(s string) bool { return strings.HasPrefix(first, s) })
	}
	return above, true
}

func choiceWithNotes(lines []string) []string {
	var out []string
	options, notes := false, false
	for _, l := range lines {
		number := optionNumber(l)
		options = options || number == 1
		notes = notes || options && number == 0 && l != "" && !boxRule(l)
		if !boxRule(l) {
			out = append(out, l)
		}
	}
	if !notes {
		return nil
	}
	return out
}
