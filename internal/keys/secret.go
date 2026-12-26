package keys

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

var secretQuery = regexp.MustCompile(`(?i)key|token|secret|password|passwd|pwd|pass|auth|bearer|sig|cred|session`)

var keyPrefixes = []string{"sk-", "ghp_", "github_pat_", "xox", "glpat-", "AKIA"}

func KeyPrefixes() []string { return slices.Clone(keyPrefixes) }

func SecretQueryName(name string) bool { return secretQuery.MatchString(name) }

func KeyLike(s string) bool {
	for _, p := range keyPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	if strings.HasPrefix(s, "eyJ") && strings.Count(s, ".") == 2 {
		return true
	}
	if len(s) <= 32 || strings.ContainsAny(s, " /\\:") {
		return false
	}
	var digit, letter bool
	counts := map[rune]int{}
	for _, r := range s {
		counts[r]++
		digit = digit || (r >= '0' && r <= '9')
		letter = letter || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	if !digit || !letter {
		return false
	}
	var h float64
	for _, n := range counts {
		p := float64(n) / float64(len(s))
		h -= p * math.Log2(p)
	}
	return h >= 4.0
}
