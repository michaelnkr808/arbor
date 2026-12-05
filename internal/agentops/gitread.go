package agentops

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// commitRe is what a commit id from rev-parse looks like.
var commitRe = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// revParse reads the commit id a ref names in dir, for the undo line a fold
// shows (agentfold.go). It only reads: rev-parse runs no hook, filter or
// fsmonitor program, and those are switched off besides. The environment has
// every GIT_* and AI key variable removed, like the rest of Arbor's git.
func revParse(ctx context.Context, dir, ref string) (string, error) {
	if strings.HasPrefix(ref, "-") {
		return "", errors.New("bad ref")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null",
		"-C", dir, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	cmd.Env = keys.Environ(func(name string) bool { return strings.HasPrefix(strings.ToUpper(name), "GIT_") })
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", errors.New("git could not read " + ref)
	}
	id := strings.TrimSpace(out.String())
	if !commitRe.MatchString(id) {
		return "", errors.New("git printed something unexpected")
	}
	return id, nil
}

// branchCreatedAt is the commit a branch was created at, the oldest entry of
// its reflog in repoDir, "" when git keeps none (or can't say). It only
// reads, like revParse.
func branchCreatedAt(ctx context.Context, repoDir, branch string) string {
	if strings.HasPrefix(branch, "-") {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null",
		"-C", repoDir, "reflog", "show", "--format=%H", "--end-of-options", "refs/heads/"+branch)
	cmd.Env = keys.Environ(func(name string) bool { return strings.HasPrefix(strings.ToUpper(name), "GIT_") })
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	lines := strings.Fields(out.String())
	if len(lines) == 0 || !commitRe.MatchString(lines[len(lines)-1]) {
		return ""
	}
	return lines[len(lines)-1]
}
