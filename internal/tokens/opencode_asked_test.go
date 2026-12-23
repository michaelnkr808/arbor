package tokens

import (
	"testing"
	"time"
)

func TestOpenCodesLastAnswerAsksOnlyWhileNothingCameAfterIt(t *testing.T) {
	since := time.UnixMilli(fixtureStart)
	if fig, ok := readOne("testdata/opencode_asked.db", "/work/b", since); !ok || !fig.Asked {
		t.Errorf("a question with no reply: asked %v, ok %v", fig.Asked, ok)
	}
	if fig, ok := readOne("testdata/opencode_asked.db", "/work/a", since); !ok || fig.Asked {
		t.Errorf("a question the person already answered: asked %v, ok %v", fig.Asked, ok)
	}
}
