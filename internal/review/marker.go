package review

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// The marker an automatic review's comment carries, and the reads that use it.
//
// The idea in plain words: a comment that failed to post may have reached
// GitHub anyway (a dropped reply), and two Arbor windows may race. So the
// first line of every automatic review carries an invisible marker with the
// head commit it covers, and before posting Arbor reads the pull request's
// comments and stays quiet when the marker is already there.

// Marker is the invisible tag for a head commit's review.
func Marker(head string) string { return "<!-- arbor-review:" + head + " -->" }

// FindOpenPR asks gh for the open pull request of the branch checked out in
// dir: its number (0 when there is none), repository (owner/name, "" when
// unknown) and the commit it was pushed at ("" when gh did not say).
func FindOpenPR(gh, dir string) (number int, repo, head string, err error) {
	pr, err := openPR(dir, gh)
	return pr.number, pr.repo, pr.head, err
}

// MarkedAlready reports whether any comment on pull request number already
// holds the marker. gh runs with the clean environment of every review call.
func MarkedAlready(ctx context.Context, gh, dir string, number int, marker string) (bool, error) {
	if number <= 0 || marker == "" {
		return false, errors.New("no pull request to read")
	}
	out, err := GHOutput(ctx, gh, dir, "pr", "view", strconv.Itoa(number), "--json", "comments")
	if err != nil {
		return false, err
	}
	var v struct {
		Comments []struct {
			Body string `json:"body"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return false, errors.New("gh printed something unexpected")
	}
	for _, c := range v.Comments {
		if strings.Contains(c.Body, marker) {
			return true, nil
		}
	}
	return false, nil
}
