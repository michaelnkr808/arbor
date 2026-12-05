package outsidecheck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/review"
)

// arbor check: an outside review a lead (or the owner) asks for.
//
// The idea in plain words: a lead about to hand a pull request to the owner
// wants a second opinion from a different AI. "arbor check 12" fetches pull
// request 12's diff with gh, sends it to the outside checker chosen in
// Settings (Codex, or the owner's own command), and posts what came back as
// one comment on the pull request. It counts against the same daily cap as
// the automatic review and shares its record of reviewed head commits, so a
// head reviewed automatically is not reviewed again here, and the other way
// round. A checker that is off, missing, capped or failing never blocks
// anything: nothing is posted and the reason is said plainly. Unlike the
// automatic review there is no Claude fallback: the point is a mind that is
// not Claude.

// CheckResult is what one arbor check did.
type CheckResult struct {
	Label    string // the pull request, owner/name#N
	Header   string // the comment's first line, without the marker
	Findings string // what the checker said
	Posted   bool
	// Skipped says why nothing was posted, in plain words ("" when posted).
	Skipped string
}

// prView is what gh says about a pull request.
type prView struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	URL    string `json:"url"`
	Head   string `json:"headRefOid"`
}

// ErrNoPR means the branch checked out has no pull request.
var ErrNoPR = errors.New("this branch has no pull request; give its number (arbor check N)")

// CheckPR runs the outside check of pull request number (0: the pull
// request of the branch checked out in dir) of the repository in dir, and
// posts the findings as one comment. An error means the pull request could
// not be found or read, or the comment could not be posted; a reason not to
// check (off, missing, capped, reviewed already, the checker failed) is a
// CheckResult with Skipped set.
func (e *Env) CheckPR(ctx context.Context, dir string, number int) (CheckResult, error) {
	if e.GH == nil || e.Post == nil || e.Marked == nil {
		return CheckResult{}, errors.New("gh is not set up")
	}
	args := []string{"pr", "view"}
	if number > 0 {
		args = append(args, strconv.Itoa(number))
	}
	raw, err := e.GH(ctx, dir, append(args, "--json", "number,state,url,headRefOid")...)
	if err != nil {
		if number == 0 && strings.Contains(strings.ToLower(err.Error()), "no pull requests found") {
			return CheckResult{}, ErrNoPR
		}
		return CheckResult{}, fmt.Errorf("gh could not find the pull request: %s", oneLine(err.Error()))
	}
	var pr prView
	if err := json.Unmarshal(raw, &pr); err != nil || pr.Number <= 0 || pr.Head == "" {
		return CheckResult{}, errors.New("gh printed something unexpected about the pull request")
	}
	if number > 0 && pr.Number != number {
		return CheckResult{}, fmt.Errorf("gh answered about pull request #%d, not #%d", pr.Number, number)
	}
	repo := review.RepoFromURL(pr.URL)
	res := CheckResult{Label: review.PRLabel(repo, pr.Number)}
	if !strings.EqualFold(pr.State, "OPEN") {
		return res, fmt.Errorf("%s is %s, not open", res.Label, strings.ToLower(common.CleanLine(pr.State, 20)))
	}
	if c := e.cfg(); c.Checker == keys.CheckerOff {
		res.Skipped = WhyCheckerOff // nothing more to ask gh
		return res, nil
	}
	key, marker := Key(repo, pr.Number, pr.Head), review.Marker(pr.Head)
	now := e.now()
	if p, ok := e.loadPending(key); ok {
		return e.postPending(ctx, dir, pr.Number, key, marker, p, res)
	}
	if e.WS.OutsideReviewed(key, now) {
		res.Skipped = "its head commit was reviewed already (by arbor check or Arbor's automatic review); a new commit can be checked"
		return res, nil
	}
	if done, err := e.Marked(ctx, dir, pr.Number, marker); err != nil {
		return res, fmt.Errorf("gh could not read the pull request's comments: %s", oneLine(err.Error()))
	} else if done {
		res.Skipped = "a review of its head commit is on the pull request already"
		return res, nil
	}
	diff, err := e.GH(ctx, dir, "pr", "diff", strconv.Itoa(pr.Number), "--color", "never")
	if err != nil {
		return res, fmt.Errorf("gh could not read the diff: %s", oneLine(err.Error()))
	}
	if strings.TrimSpace(string(diff)) == "" {
		res.Skipped = "the pull request has no changes"
		return res, nil
	}
	// The head is claimed before a check is taken, so two checks of one head
	// racing never spend two of the day's checks.
	ok, err := e.WS.ClaimOutsideReview(key, now)
	switch {
	case err != nil:
		return res, fmt.Errorf("the review record could not be written: %s", oneLine(err.Error()))
	case !ok:
		res.Skipped = "its head commit is being reviewed already"
		return res, nil
	}
	release := func() { _ = e.WS.ReleaseOutsideReview(key, now) }
	choice := e.Choose(ctx) // takes one of today's checks when a checker may run
	if !choice.Outside() {
		release()
		res.Skipped = choice.Why
		return res, nil
	}
	text, err := e.runChecker(ctx, choice, reviewPrompt(res.Label, string(diff)))
	if err != nil {
		release()
		res.Skipped = choice.Who() + " did not run: " + common.CleanLine(err.Error(), 160)
		return res, nil
	}
	if text == "" {
		text = "The reviewer found nothing to report."
	}
	res.Header, res.Findings = Header(choice), text
	body := CheckComment(choice, pr.Head, text)
	if err := e.Post(ctx, dir, pr.Number, body); err != nil {
		// The review is kept with the head's claim, so the next arbor check
		// of this head posts it without running the checker again.
		if serr := e.savePending(key, pendingCheck{Header: res.Header, Findings: text, Body: body}); serr != nil {
			release()
			return res, fmt.Errorf("the review ran but could not be posted (%s), and could not be kept (%s): the next arbor check runs the checker again and uses another of the day's checks", oneLine(err.Error()), oneLine(serr.Error()))
		}
		return res, fmt.Errorf("the review ran but could not be posted (%s); it is kept: run arbor check again to post it (no check is used)", oneLine(err.Error()))
	}
	res.Posted = true
	return res, nil
}

// pendingCheck is a finished arbor check whose comment could not be posted.
type pendingCheck struct {
	Header   string `json:"header"`
	Findings string `json:"findings"`
	Body     string `json:"body"`
}

// pendingDir holds the kept reviews, one file per head, in the Arbor home.
const pendingDir = "outside-pending"

func (e *Env) pendingPath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(e.WS.Home(), pendingDir, hex.EncodeToString(sum[:12])+".json")
}

func (e *Env) savePending(key string, p pendingCheck) error {
	path := e.pendingPath(key)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (e *Env) loadPending(key string) (pendingCheck, bool) {
	var p pendingCheck
	text, _, err := readPlain(e.pendingPath(key), 2*MaxFindings+(64<<10))
	if err != nil || json.Unmarshal([]byte(text), &p) != nil || p.Body == "" {
		return pendingCheck{}, false
	}
	return p, true
}

// postPending posts a kept review of the head: nothing runs and no check is
// used. It is dropped once posted, or once a comment of that head is there.
func (e *Env) postPending(ctx context.Context, dir string, number int, key, marker string, p pendingCheck, res CheckResult) (CheckResult, error) {
	if done, err := e.Marked(ctx, dir, number, marker); err == nil && done {
		_ = os.Remove(e.pendingPath(key))
		res.Skipped = "a review of its head commit is on the pull request already"
		return res, nil
	}
	if err := e.Post(ctx, dir, number, p.Body); err != nil {
		return res, fmt.Errorf("the kept review could not be posted again (%s); run arbor check again to retry (no check is used)", oneLine(err.Error()))
	}
	_ = os.Remove(e.pendingPath(key))
	res.Header, res.Findings, res.Posted = p.Header, p.Findings, true
	return res, nil
}

// MaxFindings is how much of the findings a comment carries (GitHub refuses
// a comment over 65536 characters; the header and fence fit in the rest).
const MaxFindings = 60000

// capFindings cuts the findings to MaxFindings characters, saying how many
// were left out.
func capFindings(text string) string {
	r := []rune(text)
	if len(r) <= MaxFindings {
		return text
	}
	return string(r[:MaxFindings]) + fmt.Sprintf("\n\n(cut: %d more characters)", len(r)-MaxFindings)
}

// CheckComment is the comment arbor check posts: the header line with the
// head commit's invisible marker (so the automatic review stays quiet on
// that head), then the findings in a fenced block.
func CheckComment(c Choice, head, findings string) string {
	return review.AutoComment(Header(c)+" "+review.Marker(head), capFindings(findings))
}
