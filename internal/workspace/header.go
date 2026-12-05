package workspace

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// validPermissions are the Claude Code permission modes a role may ask for.
// bypassPermissions is deliberately missing.
var validPermissions = []string{"acceptEdits", "plan", "manual", "dontAsk", "auto"}

// DefaultLeadPromptFile is the default of the "Lead prompt" setting. The
// built-in Lead role names it only when the file is there
// (StarterLeadPromptFile); otherwise its prompt is its body.
const DefaultLeadPromptFile = "~/.claude/lead-prompt.md"

// splitHeader separates the lines between the first two --- lines from the
// body. A separator is a line that is exactly --- (spaces around it are fine).
func splitHeader(text string) (header, body []string, err error) {
	text = strings.TrimPrefix(text, "\ufeff") // a byte-order mark some editors add
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return nil, nil, errors.New("the file must start with a --- header line")
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "---" {
			continue
		}
		header = lines[1:i]
		if !slices.ContainsFunc(header, func(l string) bool { return strings.TrimSpace(l) != "" }) {
			return nil, nil, errors.New("the header between the --- lines is empty (kind is required)")
		}
		return header, lines[i+1:], nil
	}
	return nil, nil, errors.New("the header is missing its closing --- line")
}

// parseBool reads "true" or "false" into *dest.
func parseBool(key, value string, dest *bool) error {
	switch value {
	case "true":
		*dest = true
	case "false":
		*dest = false
	default:
		return fmt.Errorf("%s must be true or false, not %q", key, value)
	}
	return nil
}

func checkPermission(mode string) error {
	if mode == "bypassPermissions" {
		return errors.New("permission bypassPermissions is not allowed")
	}
	if !slices.Contains(validPermissions, mode) {
		return fmt.Errorf("permission %q is not one of %s", mode, strings.Join(validPermissions, ", "))
	}
	return nil
}
