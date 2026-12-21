package outsidecheck

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/review"
)

// The autopilot's pull requests.
//
// The idea in plain words: an autopilot run may open pull requests while the
// owner sleeps, and so may every other session of the owner's in the same
// repository. Only the run's own are reviewed, and the run says which they are
// itself: its brief has the agent write one line "PR: <url>" in its decisions
// log for each pull request it opens. When the run ends, or at most every 30
// minutes while it runs (autopilot calls ReviewPRs), Arbor reads that log and
// reviews a named pull request when it is open, created after the run began,
// in the run's repository (gh is asked in the agent's folder), the owner's own
// (gh's @me), and its branch is checked out in the agent's folder (or in a
// worktree under it) at exactly the commit that was pushed, with nothing
// uncommitted: what is reviewed is what the pull request holds. Anything else
// is skipped this time, with no record, and looked at again on the next look.
// Each head commit is reviewed once.

// MaxRunLog is how much of a run's decisions log is read for its PR lines.
const MaxRunLog = 256 << 10

// ghPR is one row of gh pr list.
type ghPR struct {
	Number    int       `json:"number"`
	Head      string    `json:"headRefName"`
	Oid       string    `json:"headRefOid"`
	URL       string    `json:"url"`
	Created   time.Time `json:"createdAt"`
	CrossRepo bool      `json:"isCrossRepository"`
}

// Outcome is what one look did, for the daily log and the notices.
type Outcome struct {
	Events  []string // daily-log lines
	Notices []string // one-off messages for the status bar
}

func (o *Outcome) log(format string, a ...any) {
	o.Events = append(o.Events, fmt.Sprintf(format, a...))
}

var prLine = regexp.MustCompile(`^\s*(?:[-*]\s+)?PR:\s*<?(https://[^\s<>)]+/pull/\d+)`)

// NamedPRs are the pull request addresses a run's decisions log names with a
// "PR: <url>" line, in order, without repeats. The log must be a plain file
// last written after the run began; otherwise none are named.
func NamedPRs(s autopilot.State) []string {
	if s.Log == "" || !filepath.IsAbs(s.Log) {
		return nil
	}
	text, mod, err := readPlain(s.Log, MaxRunLog)
	if err != nil || mod.Before(s.Started) {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		if m := prLine.FindStringSubmatch(line); m != nil && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// underDir reports whether path is dir or inside it.
func underDir(path, dir string) bool {
	path, dir = filepath.Clean(path), filepath.Clean(dir)
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// ReviewPRs reads the run's decisions log for the pull requests it opened and
// reviews each new head commit. It does nothing when the auto review is off,
// the run has no agent folder, or the log names none.
func (e *Env) ReviewPRs(ctx context.Context, s autopilot.State) Outcome {
	var out Outcome
	cwd := s.Target.Cwd
	if !e.cfg().AutoReview || cwd == "" || e.GH == nil || e.Git == nil || e.Resolve == nil {
		return out
	}
	named := NamedPRs(s)
	if len(named) == 0 {
		return out
	}
	raw, err := e.GH(ctx, cwd, "pr", "list", "--state", "open", "--author", "@me", "--limit", "100",
		"--json", "number,headRefName,headRefOid,url,createdAt,isCrossRepository")
	if err != nil {
		out.log("Autopilot review: could not list the pull requests (%s)", oneLine(err.Error()))
		return out
	}
	var prs []ghPR
	if err := json.Unmarshal(raw, &prs); err != nil {
		out.log("Autopilot review: gh printed something unexpected")
		return out
	}
	byURL := map[string]ghPR{}
	for _, pr := range prs {
		if !pr.CrossRepo && pr.Number > 0 && pr.Oid != "" && !pr.Created.Before(s.Started) {
			byURL[pr.URL] = pr
		}
	}
	var trees []review.Worktree
	treesRead := false
	for _, url := range named {
		pr, ok := byURL[url]
		if !ok {
			continue // not open, not the owner's, not from this repository, or older than the run
		}
		if !treesRead {
			treesRead = true
			listed, err := e.Git(ctx, cwd, "worktree", "list", "--porcelain")
			if err != nil {
				out.log("Autopilot review: could not list the worktrees (%s)", oneLine(err.Error()))
				return out
			}
			trees = review.ParseWorktrees(listed)
		}
		dir := ""
		for _, w := range trees {
			if w.Branch == pr.Head && w.Head == pr.Oid && underDir(w.Dir, cwd) {
				dir = w.Dir
				break
			}
		}
		if dir == "" {
			continue // its branch is not checked out here at the pushed commit: not now
		}
		if status, err := e.Git(ctx, dir, "status", "--porcelain"); err != nil || strings.TrimSpace(string(status)) != "" {
			continue // uncommitted work: what is on the pull request is not what is here
		}
		repo := review.RepoFromURL(pr.URL)
		label := review.PRLabel(repo, pr.Number)
		t, err := e.Resolve(ctx, dir)
		if err != nil {
			out.log("Autopilot review of %s skipped: %s", label, common.CleanLine(err.Error(), 120))
			continue
		}
		header, err := e.ReviewAndPost(ctx, Key(repo, pr.Number, pr.Oid), pr.Oid, t, pr.Number)
		switch x := err.(type) {
		case nil:
			out.log("%s posted on %s", header, label)
		case *Skipped:
			if !strings.Contains(x.Why, "reviewed already") {
				out.log("Autopilot review of %s skipped: %s", label, x.Why)
			}
			if strings.Contains(x.Why, "no Claude review identity") {
				out.Notices = append(out.Notices, "Autopilot's pull request "+label+" was not reviewed: no Claude review identity is set")
			}
		case *PostFailed:
			if x.GaveUp {
				out.log("Autopilot review of %s: could not post it, gave up (%s)", label, common.CleanLine(x.Error(), 120))
			} else {
				out.log("Autopilot review of %s: could not post it, will try once more (%s)", label, common.CleanLine(x.Error(), 120))
			}
		default:
			out.log("Autopilot review of %s failed: %s", label, common.CleanLine(err.Error(), 120))
		}
	}
	return out
}
