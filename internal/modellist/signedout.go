package modellist

import (
	"fmt"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type SignedOutError struct {
	Program, SignIn string
}

func (e *SignedOutError) Error() string {
	return fmt.Sprintf("%s is signed out: sign in with %q to see its models", e.Program, e.SignIn)
}

func signedOut(kind programs.Kind, cat programs.ModelCatalog, said string) error {
	for line := range strings.SplitSeq(ansiCode.ReplaceAllString(said, ""), "\n") {
		text := strings.TrimSpace(line)
		if slices.ContainsFunc(cat.SignedOut, func(p string) bool { return strings.HasPrefix(text, p) }) {
			return &SignedOutError{Program: kind.Name, SignIn: cat.SignIn}
		}
	}
	return nil
}
