package tmuxdesk

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestReplyMessageNeverSendsACutMessage(t *testing.T) {
	for _, c := range []struct {
		id   string
		most int
	}{
		{programs.IDClaudeCode, 10000},
		{programs.IDCodex, 2000},
		{programs.IDOpenCode, 10000},
		{programs.IDGrok, 10000},
		{programs.IDAntigravity, 2000},
		{programs.IDMuse, 2000},
	} {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			d, log := answerDesk(t, claudeIdle)
			cut, err := d.ReplyMessage(context.Background(), agTarget, k.Program, strings.Repeat("a", 20000))
			if cut || err == nil || !strings.Contains(err.Error(), "20,000 characters, "+k.Name+" takes ") {
				t.Errorf("cut %v, err %v", cut, err)
			}
			if got := pasteCalls(t, log); len(got) != 0 {
				t.Errorf("typed %d calls", len(got))
			}
			if e := TooLong(k.Program, strings.Repeat("é", c.most)+" \n\n"); e != nil {
				t.Errorf("a message of just the limit: %v", e)
			}
			if e := TooLong(k.Program, strings.Repeat("é", c.most+1)); e == nil || e.Size != c.most+1 || e.Most != c.most {
				t.Errorf("one more than the limit: %+v", e)
			}
		})
	}
}
