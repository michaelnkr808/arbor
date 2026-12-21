package logview

import (
	"regexp"
	"slices"
	"unicode"
)

// This file hides anything that looks like a secret before a line reaches the
// daily log. The log holds titles (which the model writes) and notes (which
// the user types), so a key could end up in one by accident. This is a
// best-effort mask for common key shapes, not a guarantee: the log is not a
// secure store.

const hidden = "[hidden]"

// secretShapes are the well-known key formats, most specific first.
var secretShapes = []*regexp.Regexp{
	regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]+`),        // Anthropic
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{8,}`),       // OpenAI style
	regexp.MustCompile(`AIza[A-Za-z0-9_-]{20,}`),       // Google
	regexp.MustCompile(`\bgh[posur]_[A-Za-z0-9]{16,}`), // GitHub tokens
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{16,}`), // GitHub fine-grained
	regexp.MustCompile(`xox[bp]-[A-Za-z0-9-]{10,}`),    // Slack
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),             // AWS
	regexp.MustCompile(`-----BEGIN [A-Z ]*KEY-----`),   // PEM private key header
}

// longToken is any unbroken run of 32 or more letters, digits, - or _.
var longToken = regexp.MustCompile(`[A-Za-z0-9_-]{32,}`)

// MaskSecrets replaces anything in text that looks like a key with "[hidden]".
// A long run is only hidden when it mixes letters and digits, so a long plain
// word or a row of dashes is left alone.
func MaskSecrets(text string) string { return MaskSecretsExcept(text) }

// MaskSecretsExcept is MaskSecrets, except that a run that is exactly one of
// ids is left as it is.
func MaskSecretsExcept(text string, ids ...string) string {
	for _, shape := range secretShapes {
		text = shape.ReplaceAllString(text, hidden)
	}
	return longToken.ReplaceAllStringFunc(text, func(run string) string {
		if mixesLettersAndDigits(run) && !slices.Contains(ids, run) {
			return hidden
		}
		return run
	})
}

// mixesLettersAndDigits reports whether s has at least one letter and one digit.
func mixesLettersAndDigits(s string) bool {
	var letter, digit bool
	for _, r := range s {
		letter = letter || unicode.IsLetter(r)
		digit = digit || unicode.IsDigit(r)
	}
	return letter && digit
}
