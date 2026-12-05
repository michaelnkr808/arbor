package claudecode

import (
	"context"
	"strings"
)

// Version asks the claude program for its version number, such as "2.1.322"
// (it prints "2.1.322 (Claude Code)"). The Agents view shows it next to a note
// that Arbor can't read a lead's workers, since those files are Claude Code's
// own and may change between versions.
func (c *Client) Version(ctx context.Context) (string, error) {
	out, err := c.run(ctx, c.Timeout, "", "--version")
	if err != nil {
		return "", err
	}
	// Only the first word is the number; the rest is decoration.
	fields := strings.Fields(cleanLine(out))
	if len(fields) == 0 || fields[0][0] < '0' || fields[0][0] > '9' {
		return "", nil // not a version number (an error message, say): leave it out
	}
	return fields[0], nil
}
