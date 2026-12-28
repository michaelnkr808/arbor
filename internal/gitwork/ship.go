package gitwork

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// Push pushes one arbor/* branch from an Arbor worktree to the named remote
// (for example "origin"): a plain push of refs/heads/<branch> to the same name,
// never forced and never creating other refs. It refuses if the worktree is
// not on that branch. Git may run the credential helper or ssh program the
// user configured for the remote; that is how a push proves who you are.
func (g *Git) Push(ctx context.Context, worktree, remote, branch string) error {
	if err := checkBranch(branch); err != nil {
		return err
	}
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return err
	}
	if !remoteRe.MatchString(remote) {
		return fmt.Errorf("%q is not a usable remote name", sanitize(remote, 40))
	}
	s, err := g.open(ctx, worktree)
	if err != nil {
		return err
	}
	cur, err := s.requireArborBranch(ctx)
	if err != nil {
		return err
	}
	if cur != branch {
		return errors.New("the worktree is not on that branch")
	}
	if r, err := s.run(ctx, nil, "remote", "get-url", remote); err != nil {
		return err
	} else if r.code != 0 {
		return fmt.Errorf("there is no remote named %s", remote)
	}
	if err := s.refuseRepoPrograms(ctx); err != nil {
		return err
	}
	ref := "refs/heads/" + branch
	r, err := s.runLimit(ctx, pushTimeout, maxOutput, nil,
		"-c", "push.followTags=false", "-c", "push.recurseSubmodules=no",
		"push", "--no-verify", "--no-recurse-submodules", "--no-follow-tags", remote, ref+":"+ref)
	if err != nil {
		return err
	}
	if r.code != 0 {
		return gitFailed("push", r)
	}
	return nil
}

// repoProgramKeys matches repository-local settings that make git run a
// program or tunnel through one during a push: the remote's receive-pack and
// upload-pack commands, a remote helper, ssh and proxy commands, and the
// askpass program. Keys are lower-case except the remote name in the middle.
const repoProgramKeys = `^(remote\..*\.(receivepack|uploadpack|proxy|proxyauthmethod|vcs)|core\.(sshcommand|gitproxy|askpass)|http\..*proxy.*|http\.proxy)$`

// refuseRepoPrograms refuses a push when the repository's own configuration
// (.git/config or the worktree's config, not the user's global file) names
// such a program. A repository may come from somewhere untrusted, and these
// settings run a command of the repository's choosing.
func (s *session) refuseRepoPrograms(ctx context.Context) error {
	for _, scope := range []string{"--local", "--worktree"} {
		r, err := s.run(ctx, nil, "config", scope, "--includes", "--name-only", "--get-regexp", repoProgramKeys)
		if err != nil {
			return err
		}
		if r.code == 0 && strings.TrimSpace(string(r.out)) != "" {
			first, _, _ := strings.Cut(strings.TrimSpace(string(r.out)), "\n")
			return fmt.Errorf("the repository's own settings name a program for pushing (%s); Arbor will not run it", sanitize(first, 80))
		}
	}
	return nil
}

// ghTimeout bounds one gh call.
var ghTimeout = 120 * time.Second

const (
	maxPRTitle = 250
	maxPRBody  = 60000
)

// runGH runs gh in dir with the stripped environment: no AI key variables, no
// GIT_* variables, and no GH_REPO or GH_HOST, which would send the call to
// another repository or host than the one asked for. stdin, when not nil, is
// what gh reads. With no gh installed it returns ErrNoGH. A failure carries
// the first line gh printed on stderr, cleaned.
func runGH(ctx context.Context, dir string, stdin io.Reader, args ...string) (string, error) {
	ghPath, err := exec.LookPath("gh")
	if err != nil {
		return "", ErrNoGH
	}
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ghPath, args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	cmd.Env = append(keys.Environ(func(name string) bool {
		up := strings.ToUpper(name)
		return strings.HasPrefix(up, "GIT_") || up == "GH_REPO" || up == "GH_HOST"
	}), "GH_PROMPT_DISABLED=1", "NO_COLOR=1")
	cmd.Stdin = stdin
	stdout, stderr := &capBuf{max: 64 << 10}, &capBuf{max: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", errors.New("gh took too long")
		}
		line, _, _ := strings.Cut(strings.TrimSpace(stderr.buf.String()), "\n")
		return "", fmt.Errorf("gh %s failed: %s", ghWhat(args), sanitize(line, 200))
	}
	return stdout.buf.String(), nil
}

// ghWhat names a gh call for a message: "pr create", "auth status".
func ghWhat(args []string) string {
	if len(args) >= 2 {
		return args[0] + " " + args[1]
	}
	return strings.Join(args, " ")
}

// lastLine is the last line of gh's output, cleaned: where gh prints the
// address of a new pull request.
func lastLine(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return sanitize(lines[len(lines)-1], 300)
}

// ---- opening a pull request ----
//
// Every call below names exactly where it acts: the repository (owner/name),
// the head branch and the base branch are always given, never worked out by gh
// from the folder. That way a pull request can never land in the parent of a
// fork. Nothing here commits, forces or merges.

// repoNameRe is a GitHub repository as owner/name.
var repoNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9_.-]+$`)

// checkRepo refuses anything that is not owner/name.
func checkRepo(repo string) error {
	if !repoNameRe.MatchString(repo) || strings.Contains(repo, "..") {
		return fmt.Errorf("%q is not a GitHub repository (owner/name)", sanitize(repo, 80))
	}
	return nil
}

// PRCreateIn opens a pull request in the named repository for the head
// branch against base, with all three given to gh explicitly, and returns its
// address. The worktree must be on that arbor/* branch. Push the branch first.
func (g *Git) PRCreateIn(ctx context.Context, worktree, repo, head, base, title, body string) (string, error) {
	worktree, err := g.prPlace(ctx, worktree, repo, head)
	if err != nil {
		return "", err
	}
	if !baseRe.MatchString(base) || strings.Contains(base, "..") {
		return "", fmt.Errorf("%q is not a usable base branch", sanitize(base, 60))
	}
	title = prTitleText(title)
	if title == "" {
		return "", errors.New("the pull request title is empty")
	}
	body = DefuseGitHubTextWithin(body, maxPRBody)
	out, err := runGH(ctx, worktree, strings.NewReader(body),
		"pr", "create", "--repo", repo, "--head", head, "--base", base, "--title", title, "--body-file", "-")
	if err != nil {
		return "", err
	}
	return lastLine(out), nil
}

func prTitleText(title string) string {
	flat := sanitize(title, maxPRBody)
	if utf8.RuneCountInString(flat) <= maxPRTitle {
		return strings.TrimSpace(DefuseGitHubTextWithin(flat, maxPRTitle))
	}
	return strings.TrimSpace(DefuseGitHubTextWithin(flat, maxPRTitle-3)) + "..."
}

// prPlace checks the worktree, the repository and that the worktree is on the
// head branch, and returns the checked worktree path.
func (g *Git) prPlace(ctx context.Context, worktree, repo, head string) (string, error) {
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return "", err
	}
	if err := checkRepo(repo); err != nil {
		return "", err
	}
	if err := checkBranch(head); err != nil {
		return "", err
	}
	s, err := g.open(ctx, worktree)
	if err != nil {
		return "", err
	}
	cur, err := s.requireArborBranch(ctx)
	if err != nil {
		return "", err
	}
	if cur != head {
		return "", errors.New("the worktree is not on that branch")
	}
	return worktree, nil
}

// PushTarget checks that a push to the named remote goes to exactly url and
// nowhere else: the remote has one push URL and it is url, no url.*.insteadOf
// or url.*.pushInsteadOf rule in the configuration git reads would rewrite
// url, url is not itself the name of a remote, and the repository's own
// settings name no program for pushing.
func (g *Git) PushTarget(ctx context.Context, worktree, remote, url string) error {
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return err
	}
	s, err := g.open(ctx, worktree)
	if err != nil {
		return err
	}
	return s.pushTarget(ctx, remote, url)
}

func (s *session) pushTarget(ctx context.Context, remote, url string) error {
	if !remoteRe.MatchString(remote) {
		return fmt.Errorf("%q is not a usable remote name", sanitize(remote, 40))
	}
	if url == "" || strings.HasPrefix(url, "-") || strings.IndexFunc(url, unicode.IsControl) >= 0 {
		return fmt.Errorf("%q is not a usable push address", sanitize(url, 80))
	}
	r, err := s.run(ctx, nil, "remote", "get-url", "--push", "--all", remote)
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("there is no remote named %s", remote)
	}
	var urls []string
	for _, l := range strings.Split(strings.TrimSpace(string(r.out)), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			urls = append(urls, l)
		}
	}
	switch {
	case len(urls) != 1:
		return fmt.Errorf("the remote %s pushes to %d addresses, not just one", remote, len(urls))
	case urls[0] != url:
		return fmt.Errorf("the remote %s pushes to %s, not to %s", remote, sanitize(urls[0], 120), sanitize(url, 120))
	}
	r, err = s.run(ctx, nil, "config", "-z", "--get-regexp", `^url\..*\.(insteadof|pushinsteadof)$`)
	if err != nil {
		return err
	}
	if r.code == 0 {
		for _, entry := range strings.Split(string(r.out), "\x00") {
			key, value, ok := strings.Cut(entry, "\n")
			if ok && value != "" && strings.HasPrefix(url, value) {
				return fmt.Errorf("a %s rule in the git configuration would rewrite %s", sanitize(key, 80), sanitize(url, 120))
			}
		}
	}
	r, err = s.run(ctx, nil, "config", "-z", "--name-only", "--get-regexp", `^remote\.`)
	if err != nil {
		return err
	}
	if r.code == 0 {
		for _, key := range strings.Split(string(r.out), "\x00") {
			if strings.HasPrefix(key, "remote."+url+".") {
				return fmt.Errorf("%s is also the name of a remote", sanitize(url, 120))
			}
		}
	}
	return s.refuseRepoPrograms(ctx)
}
