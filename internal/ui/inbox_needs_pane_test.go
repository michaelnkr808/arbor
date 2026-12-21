package ui

import "testing"

func TestAnInboxItemAnsweredInItsPaneOffersNoReplyOrAnswerKey(t *testing.T) {
	for _, h := range InboxBarParts(HintInboxNeedsPane) {
		if s := h.Text(); s == "r reply" || s == "A answer" {
			t.Errorf("offered %q", s)
		}
	}
	if len(InboxBarParts(HintInboxNeedsPane)) != 2 {
		t.Errorf("%v", InboxBarParts(HintInboxNeedsPane))
	}
}
