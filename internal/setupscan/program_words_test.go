package setupscan

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestSetupSaysWhichProgramsItDoesNotLookFor(t *testing.T) {
	var b bytes.Buffer
	Write(&b, Report{}, "/home/u", time.Now(), WriteOptions{Asking: true, Width: -1})
	if !strings.Contains(b.String(), programs.Without(programs.SetupScan)) {
		t.Errorf("no %q in\n%s", programs.Without(programs.SetupScan), b.String())
	}
}
