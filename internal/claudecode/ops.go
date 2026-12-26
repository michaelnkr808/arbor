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
// terminals the user is using. A session claude reports as "background" is
// left out (ListWithBackground gives those too).
func (c *Client) List(ctx context.Context, opts ListOptions) ([]Session, error) {
	out, err := c.listed(ctx, opts)
	if err != nil {
		return nil, err
	}
	return parseSessions(out)
}

func (c *Client) listed(ctx context.Context, opts ListOptions) (string, error) {
	args := []string{"agents", "--json"}
	if opts.All {
		args = append(args, "--all")
	}
	if opts.Cwd != "" {
		if !filepath.IsAbs(opts.Cwd) {
			return "", errors.New("the cwd filter must be an absolute path")
		}
		// "--cwd=<path>" in one argument, so the path can never be read as a flag.
		args = append(args, "--cwd="+opts.Cwd)
	}
	return c.run(ctx, c.Timeout, "", args...)
}
