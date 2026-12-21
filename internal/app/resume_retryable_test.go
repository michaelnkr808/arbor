package app

import "testing"

// The refusal host_tree builds for a process that can't be ruled out yet is
// the one the resume run looks at again; one for a process that holds the
// conversation is not. Both go through the real builder, so a rewording
// there cannot silently stop the second look.
func TestConversationRefusalRetryableMatchesBuilder(t *testing.T) {
	if why := conversationRefusal("a claude with no session file yet", false); !resumeRetryable(why) {
		t.Errorf("a process that can't be ruled out is not retryable: %q", why)
	}
	if why := conversationRefusal("process 7 has it", true); resumeRetryable(why) {
		t.Errorf("a process that holds the conversation is retryable: %q", why)
	}
}
