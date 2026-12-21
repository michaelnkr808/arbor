package scenario

import (
	"regexp"
	"strings"
)

func rowSaysAfterMark(rows, name, word string) bool {
	if strings.Contains(rows, name+" "+word) {
		return true
	}
	re := regexp.MustCompile("(^|[ /])" + regexp.QuoteMeta(name) + " \\S( [a-z0-9.-]{1,8})? " + regexp.QuoteMeta(word) + "( |$)")
	return re.MatchString(rows)
}
