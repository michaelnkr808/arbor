package llm

import "testing"

func TestFromHistoryMergesAndPrefixesNotes(t *testing.T) {
	conv := FromHistory([]Turn{
		{Role: "user", Text: "hi"},
		{Role: "system", Text: "child done"},
		{Role: "assistant", Text: "hello"},
		{Role: "assistant", Text: "more"},
		{Role: "user", Text: "ok"},
	})
	if len(conv) != 3 {
		t.Fatalf("want 3 messages, got %d: %+v", len(conv), conv)
	}
	first := conv[0]
	if first.Role != RoleUser || len(first.Blocks) != 2 {
		t.Fatalf("first message should merge user + note: %+v", first)
	}
	if first.Blocks[1].Text != "[Arbor note] child done" {
		t.Errorf("note text = %q", first.Blocks[1].Text)
	}
	if conv[1].Role != RoleAssistant || len(conv[1].Blocks) != 2 {
		t.Errorf("assistant turns should merge: %+v", conv[1])
	}
}

func TestFromHistoryNeverProducesReasoning(t *testing.T) {
	for _, m := range FromHistory([]Turn{{Role: "assistant", Text: "x"}}) {
		for _, b := range m.Blocks {
			if b.Kind == BlockReasoning {
				t.Fatal("FromHistory must not produce reasoning blocks")
			}
		}
	}
}

// Branching off one conversation must not let the branches overwrite each
// other (the old appendBlocks reused the shared backing arrays).
func TestConversationMethodsDoNotMutateReceiver(t *testing.T) {
	last := func(c Conversation) string {
		m := c[len(c)-1]
		return m.Blocks[len(m.Blocks)-1].Text
	}
	base := Conversation{}.AddUserText("q")
	x := base.AddUserText("more").AddAssistantText("start")
	y := x.AddAssistantText("r")
	z := x.AddAssistantText("s")
	if last(y) != "r" || last(z) != "s" {
		t.Errorf("branches overwrote each other: y ends %q, z ends %q", last(y), last(z))
	}
	if len(x[len(x)-1].Blocks) != 1 {
		t.Errorf("x was mutated: %+v", x[len(x)-1])
	}
	if len(base) != 1 || len(base[0].Blocks) != 1 {
		t.Errorf("base was mutated: %+v", base)
	}
	// New-message branch: the last message has a different role, so a fresh
	// message is appended.
	base2 := Conversation{}.AddUserText("q").AddAssistantText("a")
	x2 := base2.AddUserText("u")
	y2 := x2.AddUserText("r")
	z2 := x2.AddUserText("s")
	if last(y2) != "r" || last(z2) != "s" || len(x2[len(x2)-1].Blocks) != 1 || len(base2) != 2 {
		t.Errorf("merge branch after a new message shared state: y2=%+v z2=%+v", y2, z2)
	}
	w2 := base2.AddUserText("w")
	v2 := base2.AddUserText("v")
	if last(w2) != "w" || last(v2) != "v" {
		t.Errorf("sibling new messages overwrote each other: %q %q", last(w2), last(v2))
	}
}
