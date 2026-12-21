package tokens

import (
	"strings"
	"testing"
	"time"
)

func TestReadOpenCodeGivesTheLastAnswersText(t *testing.T) {
	fig, ok := readOne("testdata/opencode.db", "/work/a", time.UnixMilli(fixtureStart))
	if !ok || fig.Last != strings.Repeat("y", 2500) {
		t.Errorf("last answer %d characters, ok %v", len(fig.Last), ok)
	}
}
