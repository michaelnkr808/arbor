package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the review nobody watches: the outside check's automatic
// review of a pull request Arbor opened (internal/outsidecheck decides which
// reviewer runs and when).
//
// The idea in plain words: R is a review you start and read. Here the same
// code runs to its end in a background goroutine, on a role the caller picked,
// and the findings go straight to the pull request as one comment under a
// header line saying who reviewed. The role is not asked; the target is not
// shown; nothing is drawn.

// RunOnce runs one review of the target on the role, to its end, and returns
// the findings. It is the work of R (the Codex path or the diff sent to
// Claude) without the pane. Cancelling ctx kills the process behind it.
func RunOnce(ctx context.Context, h Host, t Target, role workspace.Role) (string, error) {
	if text := Refusal(role); text != "" {
		return "", errors.New(text)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var cmd tea.Cmd
	if role.Backend == workspace.BackendCodex {
		client := h.Deps().CodexClient()
		if !client.Available() {
			return "", h.CodexMissing()
		}
		cmd = codexCmd(ctx, client, 0, role, t)
	} else {
		p, err := provider(h, role, nil)
		if err != nil {
			return "", err
		}
		cmd = headlessCmd(ctx, p, 0, systemPrompt(h, role), t)
	}
	done, ok := cmd().(DoneMsg)
	switch {
	case !ok:
		return "", errors.New("the review gave no answer")
	case done.Err != nil:
		return "", done.Err
	case ctx.Err() != nil:
		return "", ctx.Err()
	}
	text := strings.TrimSpace(done.Text)
	if text == "" {
		text = "The reviewer found nothing to report."
	}
	return text, nil
}

// AutoComment is the comment an automatic review posts: the header line, then
// the findings in a fenced block, so an @name or "Fixes #12" in them (the
// diff the reviewer read is an agent's) notifies nobody and closes nothing.
func AutoComment(header, findings string) string {
	return common.CleanLine(header, 200) + "\n\n" + Fenced(ui.SafeText(strings.TrimSpace(findings)))
}

// PostComment posts body as one comment on pull request number of the
// repository in dir, through a temp file (never the command line), with gh's
// clean environment and the owner's own gh login.
func PostComment(ctx context.Context, h Host, dir string, number int, body string) error {
	if number <= 0 {
		return errors.New("no pull request to post on")
	}
	file, err := os.CreateTemp("", "arbor-review-*.md")
	if err != nil {
		return fmt.Errorf("could not make a temp file: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	_, werr := file.WriteString(strings.TrimRight(body, "\n") + "\n")
	if cerr := file.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return fmt.Errorf("could not write the temp file: %w", werr)
	}
	ctx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	return commentFromFile(ctx, h.Deps().GHBin(), dir, number, path)
}
