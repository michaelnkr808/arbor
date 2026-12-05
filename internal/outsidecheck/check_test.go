package outsidecheck

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

const prHead = "1234abcd"

// prGH is a stand-in gh for one pull request: view answers with state,
// diff with the diff, and every call is recorded.
func prGH(r *rig, state, diff string, calls *[]string) {
	r.gh = func(args []string) ([]byte, error) {
		*calls = append(*calls, strings.Join(args, " "))
		switch {
		case len(args) >= 2 && args[1] == "view":
			return []byte(`{"number":12,"state":"` + state + `","url":"https://github.com/o/r/pull/12","headRefOid":"` + prHead + `"}`), nil
		case len(args) >= 2 && args[1] == "diff":
			return []byte(diff), nil
		}
		return nil, errors.New("unexpected gh call")
	}
}

func check(r *rig, number int) (CheckResult, error) {
	return r.env.CheckPR(context.Background(), "/repo", number)
}

// arbor check posts one comment: the header naming the checker and the
// head's marker, then the findings in a fence, so an @name or "Fixes #1" in
// them notifies nobody. It uses one of the day's checks and records the
// head, which the automatic review then skips.
func TestCheckPRPostsOneComment(t *testing.T) {
	r := newRig(t)
	r.codex.answer = "- x.go: @someone Fixes #1 nil map"
	var calls []string
	prGH(r, "OPEN", "diff --git a/x.go b/x.go\n+bad\n", &calls)
	res, err := check(r, 12)
	if err != nil || !res.Posted || res.Label != "o/r#12" || res.Header != "Arbor review (Codex)" {
		t.Fatalf("%+v, %v", res, err)
	}
	if len(r.posts) != 1 || r.posts[0].number != 12 || r.posts[0].dir != "/repo" {
		t.Fatalf("posts %+v", r.posts)
	}
	body := r.posts[0].body
	if firstLine(body) != "Arbor review (Codex) <!-- arbor-review:"+prHead+" -->" {
		t.Errorf("first line %q", firstLine(body))
	}
	if !strings.Contains(body, "```text\n- x.go: @someone Fixes #1 nil map\n```") {
		t.Errorf("the findings are not fenced: %q", body)
	}
	if len(r.codex.execs) != 1 {
		t.Fatalf("codex ran %d times", len(r.codex.execs))
	}
	o := r.codex.execs[0]
	if o.Sandbox != "read-only" || !o.DisableShell || !o.Ephemeral || !strings.HasPrefix(o.Prompt, ReviewPrompt) || !strings.Contains(o.Prompt, "+bad") || !strings.Contains(o.Prompt, "o/r#12") {
		t.Errorf("codex options %+v", o)
	}
	if !strings.HasPrefix(o.Dir, r.ws.Home()) {
		t.Errorf("codex ran in %q, not a scratch folder in the home", o.Dir)
	}
	if r.ws.OutsideUsed(r.now) != 1 || !r.ws.OutsideReviewed(Key("o/r", 12, prHead), r.now) {
		t.Error("the check was not counted or the head not recorded")
	}
	// The same head again: nothing runs.
	res, err = check(r, 12)
	if err != nil || res.Posted || !strings.Contains(res.Skipped, "reviewed already") || len(r.codex.execs) != 1 {
		t.Errorf("second check %+v, %v", res, err)
	}
	// And the automatic review of that head is skipped too.
	if _, err := r.env.Review(context.Background(), Key("o/r", 12, prHead), prHead, target); err == nil || !strings.Contains(err.Error(), "reviewed already") {
		t.Errorf("auto review after arbor check: %v", err)
	}
}

// The cap, the off switch, a missing checker or one that fails: nothing is
// posted, nothing blocks, the reason is said; no Claude fallback.
func TestCheckPRSaysWhyNothingRan(t *testing.T) {
	cases := []struct {
		name  string
		setup func(r *rig)
		why   string
		used  int
	}{
		{"cap reached", func(r *rig) {
			r.cfg.Limit = 2
			_, _, _ = r.ws.TakeOutsideCheck(r.now, 2)
			_, _, _ = r.ws.TakeOutsideCheck(r.now, 2)
		}, WhyCap, 2},
		{"checks off", func(r *rig) { r.cfg.Limit = 0 }, WhyOff, 0},
		{"checker off", func(r *rig) { r.cfg.Checker = keys.CheckerOff }, WhyCheckerOff, 0},
		{"codex missing", func(r *rig) { r.codex.missing = true }, WhyMissing, 0},
		{"codex fails", func(r *rig) { r.codex.execErr = errors.New("rate limited") }, "Codex did not run: rate limited", 1},
		{"custom missing", func(r *rig) { r.cfg.Checker, r.cfg.Command = keys.CheckerCustom, []string{"no-such-checker-x"} }, "no-such-checker-x not found", 0},
		{"marker on the PR", func(r *rig) { r.marked = true }, "on the pull request already", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.env.LookPath = func(string) (string, error) { return "", errors.New("not found") }
			c.setup(r)
			var calls []string
			prGH(r, "OPEN", "diff\n", &calls)
			res, err := check(r, 12)
			if err != nil || res.Posted || !strings.Contains(res.Skipped, c.why) {
				t.Fatalf("%+v, %v; want skipped for %q", res, err, c.why)
			}
			if len(r.posts) != 0 || len(r.ran) != 0 {
				t.Errorf("posted %v, ran %v", r.posts, r.ran)
			}
			if got := r.ws.OutsideUsed(r.now); got != c.used {
				t.Errorf("used %d checks, want %d", got, c.used)
			}
			if r.ws.OutsideReviewed(Key("o/r", 12, prHead), r.now) {
				t.Error("a head that was not reviewed is recorded as reviewed")
			}
			if c.why == WhyCheckerOff && len(calls) != 1 {
				t.Errorf("checker off still asked gh %q", calls)
			}
		})
	}
}

func TestCheckPRErrors(t *testing.T) {
	r := newRig(t)
	var calls []string
	prGH(r, "MERGED", "diff\n", &calls)
	if _, err := check(r, 12); err == nil || !strings.Contains(err.Error(), "o/r#12 is merged, not open") {
		t.Errorf("a merged PR: %v", err)
	}
	r.gh = func([]string) ([]byte, error) { return nil, errors.New("no pull requests found for branch \"x\"") }
	if _, err := check(r, 0); !errors.Is(err, ErrNoPR) {
		t.Errorf("a branch with no PR: %v", err)
	}
	prGH(r, "OPEN", "diff\n", &calls)
	if _, err := check(r, 13); err == nil || !strings.Contains(err.Error(), "not #13") {
		t.Errorf("gh answered about another PR: %v", err)
	}
	// The current branch's PR: gh pr view without a number.
	calls = nil
	r.postErr = errors.New("HTTP 502")
	_, err := check(r, 0)
	if err == nil || !strings.Contains(err.Error(), "could not be posted") || calls[0] != "pr view --json number,state,url,headRefOid" {
		t.Errorf("post failure: %v, calls %q", err, calls)
	}
	// A post that failed keeps the review: the next check posts it without
	// running the checker again or using another of the day's checks.
	if !strings.Contains(err.Error(), "it is kept") {
		t.Errorf("post failure says %v", err)
	}
	used, ran := r.ws.OutsideUsed(r.now), len(r.codex.execs)
	_, err = check(r, 12)
	if err == nil || !strings.Contains(err.Error(), "no check is used") {
		t.Errorf("second failed post: %v", err)
	}
	r.postErr = nil
	res, err := check(r, 12)
	if err != nil || !res.Posted || len(r.posts) != 1 || r.ws.OutsideUsed(r.now) != used || len(r.codex.execs) != ran {
		t.Errorf("retry: %+v %v, posts %d, used %d->%d, ran %d->%d", res, err, len(r.posts), used, r.ws.OutsideUsed(r.now), ran, len(r.codex.execs))
	}
	if res, _ := check(r, 12); res.Posted || !strings.Contains(res.Skipped, "reviewed already") {
		t.Errorf("after the kept review was posted: %+v", res)
	}
	r = newRig(t)
	prGH(r, "OPEN", "  \n", &calls)
	if res, err := check(r, 12); err != nil || !strings.Contains(res.Skipped, "no changes") {
		t.Errorf("an empty diff: %+v, %v", res, err)
	}
}

// The custom checker reviews the pull request's diff (from gh), its name in
// the header.
func TestCheckPRWithTheCustomChecker(t *testing.T) {
	r := customRig(t)
	var calls []string
	prGH(r, "OPEN", "diff --git a/y b/y\n", &calls)
	res, err := check(r, 12)
	if err != nil || !res.Posted || res.Header != "Arbor review (gemini)" || res.Findings != "custom findings" {
		t.Fatalf("%+v, %v", res, err)
	}
	if firstLine(r.posts[0].body) != "Arbor review (gemini) <!-- arbor-review:"+prHead+" -->" || len(r.codex.execs) != 0 {
		t.Errorf("body %q, codex %d", r.posts[0].body, len(r.codex.execs))
	}
}

// Two checks of one head racing (the other claimed it while this one read
// the diff): the loser spends none of the day's checks and runs nothing.
func TestCheckPRRaceSpendsNoCheck(t *testing.T) {
	r := newRig(t)
	var calls []string
	prGH(r, "OPEN", "diff\n", &calls)
	inner := r.gh
	r.gh = func(args []string) ([]byte, error) {
		if len(args) >= 2 && args[1] == "diff" {
			if ok, err := r.ws.ClaimOutsideReview(Key("o/r", 12, prHead), r.now); !ok || err != nil {
				t.Fatal("setup claim")
			}
		}
		return inner(args)
	}
	res, err := check(r, 12)
	if err != nil || res.Posted || !strings.Contains(res.Skipped, "being reviewed already") {
		t.Fatalf("%+v, %v", res, err)
	}
	if used := r.ws.OutsideUsed(r.now); used != 0 || len(r.codex.execs) != 0 || len(r.posts) != 0 {
		t.Errorf("used %d checks, ran %d, posted %d", used, len(r.codex.execs), len(r.posts))
	}
}
