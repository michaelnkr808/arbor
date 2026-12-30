package scenario

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAFirstMessageForASlowCodexGoesInBeforeAnotherAgentsMessage(t *testing.T) {
	const sent = "use the new parser"
	w := startWrappedCodex(t, "sleep 14\n\"$agent\" \"$@\"\nexit $?")
	ws := workspace.Open(w.d.ArborHome)
	w.d.Wait("the agent's record", Timeout, func() bool {
		members, err := ws.MailMembers()
		if err != nil {
			return false
		}
		for _, m := range members {
			if m.Name == w.name && m.PanePID > 1 {
				return ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: m.Project.ID, To: m.Name, From: "lead", Text: sent, At: time.Now().UTC(), Pane: m.Pane, PanePID: m.PanePID}) == nil
			}
		}
		return false
	})
	w.says(w.name + " can't take the identity prompt yet: ")
	if s := bottomLine(w.d.Screen(w.pane)); strings.Contains(s, "is showing a prompt") {
		t.Errorf("the line says %q", s)
	}
	w.d.Wait("both messages to arrive", 2*Timeout, func() bool { return strings.Contains(w.got(), sent) })
	time.Sleep(3 * time.Second)
	got := w.got()
	if strings.Count(got, wrappedPrompt) != 1 || strings.Count(got, sent) != 1 || strings.Index(got, wrappedPrompt) > strings.Index(got, sent) {
		t.Errorf("it took %q", got)
	}
}
