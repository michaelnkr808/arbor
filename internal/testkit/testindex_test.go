package testkit

import (
	"strings"
	"testing"
)

func helperOfTheIndexTest() string { return "a word only the helper says" }

func TestTheIndexReadsATestAndWhatItCalls(t *testing.T) {
	x := NewTestIndex("..")
	text, err := x.Text("testkit", "TestTheIndexReadsATestAndWhatItCalls")
	if err != nil || !strings.Contains(text, "NewTestIndex") || !strings.Contains(text, helperOfTheIndexTest()) {
		t.Errorf("%v\n%s", err, text)
	}
	if _, err := x.Text("testkit", "TestNobodyWrote"); err == nil {
		t.Error("a test that does not exist was found")
	}
	if _, err := x.Text("nowhere", "TestNobodyWrote"); err == nil {
		t.Error("a folder that does not exist was read")
	}
}
