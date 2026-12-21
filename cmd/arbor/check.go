package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/outsidecheck"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// arbor check [N]: an outside review of pull request N (or of the current
// branch's), posted as one comment (internal/outsidecheck's CheckPR). A lead
// agent runs it before it hands a pull request on; so can the owner, in any
// shell inside the repository.
//
// Exit status: 0 when the review was posted, or when it did not run for a
// reason the output says (the checker is off, missing, at the day's cap or
// failed, or this head commit was reviewed already): a missing checker never
// blocks a lead. 1 when the pull request could not be found or read, or the
// comment could not be posted. 2 for a wrong argument.

const checkUsage = `usage: arbor check [N]

Gets an outside review of pull request N (or of the current branch's pull
request) from the checker chosen in Settings (Autopilot tab: Codex, a custom
command, or off), posts it as one comment on the pull request, and prints a
short summary. Run it inside the repository. It counts against the day's
outside checks, and each head commit is reviewed once.`

// checkTimeout bounds one whole arbor check.
const checkTimeout = 20 * time.Minute

// checkOps is what arbor check reads and runs (tests swap in stand-ins).
type checkOps struct {
	Home  string // the Arbor home
	Dir   string // the folder it runs in (the repository)
	GH    string // the gh program
	Codex func() outsidecheck.Codex
	Now   func() time.Time
}

func realCheckOps(home string) checkOps {
	dir, _ := os.Getwd()
	return checkOps{Home: home, Dir: dir, GH: "gh", Codex: func() outsidecheck.Codex { return codexcli.New() }, Now: time.Now}
}

var prNumber = regexp.MustCompile(`^#?([1-9][0-9]{0,8})$`)

// parseCheckArgs reads arbor check's arguments: none (the current branch's
// pull request, 0), or one pull request number, written N or #N. help is
// true for -h, --help or help.
func parseCheckArgs(args []string) (number int, help bool, err error) {
	switch {
	case len(args) == 0:
		return 0, false, nil
	case len(args) > 1:
		return 0, false, errors.New("give one pull request number at most")
	}
	a := args[0]
	switch a {
	case "-h", "-help", "--help", "help":
		return 0, true, nil
	}
	if m := prNumber.FindStringSubmatch(a); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n, false, nil
	}
	if strings.Contains(a, "/pull/") {
		return 0, false, errors.New("give the pull request's number, not its address, and run arbor check inside its repository")
	}
	return 0, false, fmt.Errorf("%q is not a pull request number", argText(a))
}

// argText is an argument fit to print back: one line, at most 40 runes.
func argText(s string) string { return terminalLine(s, 40) }

// runCheck is arbor check.
func runCheck(args []string, stdout, stderr io.Writer, ops checkOps) int {
	number, help, err := parseCheckArgs(args)
	if help {
		fmt.Fprintln(stdout, checkUsage)
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "arbor check:", err)
		fmt.Fprintln(stderr, "usage: arbor check [N]")
		return 2
	}
	settings, err := keys.LoadSettings(filepath.Join(ops.Home, "settings.json"))
	if err != nil {
		fmt.Fprintln(stderr, "arbor check: could not read the settings:", err)
		return 1
	}
	env := checkEnv(ops, outsidecheck.ConfigFrom(settings))
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ctx, cancel := context.WithTimeout(sigCtx, checkTimeout)
	defer cancel()
	res, err := env.CheckPR(ctx, ops.Dir, number)
	if err != nil {
		fmt.Fprintln(stderr, "arbor check:", err)
		return 1
	}
	fmt.Fprint(stdout, checkSummary(res))
	return 0
}

// checkEnv is the outside check's world for arbor check: gh in the folder,
// the Codex client, the custom command and the shared files in the home.
func checkEnv(ops checkOps, cfg outsidecheck.Config) *outsidecheck.Env {
	gh := ops.GH
	return &outsidecheck.Env{
		WS:     workspace.Open(ops.Home),
		Config: func() outsidecheck.Config { return cfg },
		Now:    ops.Now,
		Codex:  ops.Codex,
		GH: func(ctx context.Context, dir string, args ...string) ([]byte, error) {
			return review.GHOutput(ctx, gh, dir, args...)
		},
		Marked: func(ctx context.Context, dir string, number int, marker string) (bool, error) {
			return review.MarkedAlready(ctx, gh, dir, number, marker)
		},
		Post: func(ctx context.Context, dir string, number int, body string) error {
			return postComment(ctx, gh, dir, number, body)
		},
	}
}

// postComment posts body as one comment on pull request number, through a
// temp file (never the command line), with gh's clean environment.
func postComment(ctx context.Context, gh, dir string, number int, body string) error {
	f, err := os.CreateTemp("", "arbor-check-*.md")
	if err != nil {
		return err
	}
	path := f.Name()
	defer os.Remove(path)
	_, werr := f.WriteString(strings.TrimRight(body, "\n") + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	_, err = review.GHOutput(ctx, gh, dir, "pr", "comment", strconv.Itoa(number), "--body-file", path)
	return err
}

// summaryLines is how many lines of the findings the summary shows.
const summaryLines = 5

// checkSummary is what arbor check prints: what happened, in a line or two,
// then the start of the findings.
func checkSummary(res outsidecheck.CheckResult) string {
	if !res.Posted {
		return "No outside check of " + res.Label + ": " + res.Skipped + ".\n"
	}
	who := strings.TrimSuffix(strings.TrimPrefix(res.Header, "Arbor review ("), ")")
	var b strings.Builder
	if outsidecheck.IsNone(res.Findings) {
		fmt.Fprintf(&b, "%s found nothing to flag; posted that on %s.\n", who, res.Label)
		return b.String()
	}
	n := outsidecheck.CountQuestions(res.Findings)
	noun := "finding"
	if n != 1 {
		noun = "findings"
	}
	fmt.Fprintf(&b, "%s's review is posted on %s (%d %s):\n", who, res.Label, n, noun)
	lines := strings.Split(strings.TrimSpace(res.Findings), "\n")
	shown := 0
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if shown == summaryLines {
			b.WriteString("  ... (the rest is in the comment)\n")
			break
		}
		b.WriteString("  " + findingLine(l) + "\n")
		shown++
	}
	return b.String()
}

// findingLine is one line of findings fit for the terminal: at most 160 runes.
func findingLine(s string) string { return terminalLine(s, 160) }

// terminalLine is s fit to print on one terminal line: every control
// character (C0, DEL and C1) shown as ?, and cut to max runes with "..."
// after the cut.
func terminalLine(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return '?'
		}
		return r
	}, s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "..."
	}
	return s
}
