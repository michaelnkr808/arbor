package claudecode

import (
	"context"
	"errors"
	"path/filepath"
)

// ListOptions chooses which sessions List returns.
type ListOptions struct {
	All bool   // also include finished sessions
	Cwd string // only sessions started under this absolute folder; empty means all
}

// List returns the sessions claude knows about, in the order claude gives.
// It includes interactive sessions (kind "interactive") that belong to
// terminals the user is using. A session claude reports as "background" (one
// started outside Arbor) is left out: Arbor does not manage
// those.
func (c *Client) List(ctx context.Context, opts ListOptions) ([]Session, error) {
	args := []string{"agents", "--json"}
	if opts.All {
		args = append(args, "--all")
	}
	if opts.Cwd != "" {
		if !filepath.IsAbs(opts.Cwd) {
			return nil, errors.New("the cwd filter must be an absolute path")
		}
		// "--cwd=<path>" in one argument, so the path can never be read as a flag.
		args = append(args, "--cwd="+opts.Cwd)
	}
	out, err := c.run(ctx, c.Timeout, "", args...)
	if err != nil {
		return nil, err
	}
	return parseSessions(out)
}
