package gitwork

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// This file reads where a project's work would be pushed: the push remote's
// URL and the GitHub repository it names. It only reads; nothing here pushes
// or writes.

// RemoteURL is the URL a push to the named remote goes to (git remote
// get-url --push), read in the repository at repoDir.
func (g *Git) RemoteURL(ctx context.Context, repoDir, remote string) (string, error) {
	if !remoteRe.MatchString(remote) {
		return "", fmt.Errorf("%q is not a usable remote name", sanitize(remote, 40))
	}
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return "", err
	}
	r, err := s.run(ctx, nil, "remote", "get-url", "--push", remote)
	if err != nil {
		return "", err
	}
	url := strings.TrimSpace(string(r.out))
	if r.code != 0 || url == "" {
		return "", fmt.Errorf("there is no remote named %s", remote)
	}
	return url, nil
}

// The GitHub remote URLs git and gh write, with or without .git at the end:
// https (host github.com, any case), ssh:// (optional user and port) and
// scp-style (user@host:owner/name). For ssh the host may be an alias from
// the user's ssh config (git@github-work:owner/name.git, the usual setup for
// two accounts); it counts when ssh says the alias is github.com.
var (
	httpsRepoURL = regexp.MustCompile(`^https://(?:[^@/]+@)?([A-Za-z0-9.-]+)/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
	sshRepoURL   = regexp.MustCompile(`^ssh://(?:[A-Za-z0-9_.-]+@)?([A-Za-z0-9][A-Za-z0-9_.-]*)(?::[0-9]{1,5})?/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
	scpRepoURL   = regexp.MustCompile(`^(?:[A-Za-z0-9_.-]+@)?([A-Za-z0-9][A-Za-z0-9_.-]*):([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)
)

// sshHostTimeout bounds one ssh -G call.
var sshHostTimeout = 5 * time.Second

// sshConfig prints the configuration ssh would use for host (ssh -G: it
// reads the user's ssh config and connects to nothing). Tests replace it.
var sshConfig = func(host string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sshHostTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", "-G", host)
	cmd.Env = keys.Environ(func(name string) bool { return strings.HasPrefix(strings.ToUpper(name), "GIT_") })
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	return string(out), err
}

// sshHosts remembers what ssh said for each alias, so a poll does not run
// ssh again every time.
var (
	sshHostsMu sync.Mutex
	sshHosts   = map[string]bool{}
)

// sshHostIsGitHub reports whether ssh resolves host (an alias) to github.com.
// An error or any other host name is false.
func sshHostIsGitHub(host string) bool {
	if strings.EqualFold(host, "github.com") {
		return true
	}
	if strings.HasPrefix(host, "-") {
		return false
	}
	sshHostsMu.Lock()
	defer sshHostsMu.Unlock()
	if ok, seen := sshHosts[host]; seen {
		return ok
	}
	ok := false
	if out, err := sshConfig(host); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if k, v, cut := strings.Cut(strings.TrimSpace(line), " "); cut && strings.EqualFold(k, "hostname") {
				ok = strings.EqualFold(strings.TrimSpace(v), "github.com")
				break
			}
		}
	}
	sshHosts[host] = ok
	return ok
}

// GitHubRepo is the owner/name a GitHub remote URL names, "" when the URL is
// not a GitHub one. An ssh host alias is resolved with ssh -G (no
// connection); anything that does not come out as github.com is refused.
func GitHubRepo(url string) string {
	url = strings.TrimSpace(url)
	if m := httpsRepoURL.FindStringSubmatch(url); m != nil {
		if strings.EqualFold(m[1], "github.com") {
			return m[2] + "/" + m[3]
		}
		return ""
	}
	m := sshRepoURL.FindStringSubmatch(url)
	if m == nil {
		m = scpRepoURL.FindStringSubmatch(url)
	}
	if m == nil || !sshHostIsGitHub(m[1]) {
		return ""
	}
	return m[2] + "/" + m[3]
}
