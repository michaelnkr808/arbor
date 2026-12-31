package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAReplyThatCantTellOpenCodesBoxSaysWhy(t *testing.T) {
	why := tmuxdesk.OpenCodeHintWhy
	err := tmuxdesk.NotAtBoxError{Why: why}
	if got := answerFailure("send the reply", err); got != "Nothing was typed: "+why {
		t.Errorf("r says %q", got)
	}
	if got := heldRefusal(err); got != why {
		t.Errorf("a held message says %q", got)
	}
	if got := answerFailure("send the reply", tmuxdesk.ErrScreenChanged); !strings.Contains(got, "screen changed") {
		t.Errorf("a changed screen says %q", got)
	}
}
