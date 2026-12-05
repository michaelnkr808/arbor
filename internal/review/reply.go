package review

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/llm"
)

// collectReply reads a provider's events until the channel closes and returns
// the reply text. Reading to the end (even after the done event) lets the
// provider's goroutine finish.
func collectReply(ctx context.Context, events <-chan llm.Event) (string, error) {
	var text strings.Builder
	var failure error
	var done *llm.Event
	for ev := range events {
		switch ev.Kind {
		case llm.EventText:
			text.WriteString(ev.Text)
		case llm.EventError:
			failure = ev.Err
		case llm.EventDone:
			done = &ev
		default:
			// tool, usage and thinking events do not matter to a review
		}
	}
	switch {
	case ctx.Err() != nil:
		return "", errors.New("the review was cancelled")
	case failure != nil:
		return "", failure
	case done == nil:
		return "", errors.New("the reply ended before it was finished")
	}
	out := text.String()
	if out == "" {
		for _, b := range done.Message.Blocks {
			if b.Kind == llm.BlockText {
				out += b.Text
			}
		}
	}
	if done.StopReason == llm.StopMaxTokens {
		out += "\n\n[the reply was cut off by the length limit]"
	}
	return out, nil
}

// deleteThread removes the session a Codex review left behind. It uses its own
// context: a cancelled review still has a session to clean up. The result is
// "" when all is well, else a plain note.
func deleteThread(client *codexcli.Client, threadID string) string {
	if threadID == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := client.Delete(ctx, threadID); err != nil {
		return "Codex kept a saved session for this review (" + common.CleanLine(threadID, 40) + ")"
	}
	return ""
}
