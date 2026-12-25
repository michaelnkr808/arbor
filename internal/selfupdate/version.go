package selfupdate

import (
	"strconv"
	"strings"
)

type number [3]int

func parse(s string) (number, bool) {
	var n number
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) != len(n) {
		return number{}, false
	}
	for i, p := range parts {
		if p == "" || len(p) > 6 || len(p) > 1 && p[0] == '0' || strings.Trim(p, "0123456789") != "" {
			return number{}, false
		}
		v, err := strconv.Atoi(p)
		if err != nil {
			return number{}, false
		}
		n[i] = v
	}
	return n, true
}

func (n number) String() string {
	return strconv.Itoa(n[0]) + "." + strconv.Itoa(n[1]) + "." + strconv.Itoa(n[2])
}

func newer(a, b number) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func Newer(a, b string) bool {
	x, okX := parse(a)
	y, okY := parse(b)
	return okX && okY && newer(x, y)
}
