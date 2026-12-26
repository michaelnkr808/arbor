package settingsview

import (
	"strings"
	"testing"
)

func TestTheIdentitiesPageSaysAgentsKeepARenamedIdentityAndRefusesItsOldName(t *testing.T) {
	s, h := identities(t)
	writeTo(t, h.real.RolePath("reader.md"), "---\nname: Reader\nkind: agent\nbackend: codex\n---\nYou read.\n")
	s.ShowIdentities(h)
	selectRow(t, s, "Crew worker")
	keysPress(s, h, "r")
	s.page.roles.input.SetValue("Helper")
	keysPress(s, h, "enter")
	if !strings.Contains(h.notice, "agents that have this identity keep it") {
		t.Errorf("notice %q", h.notice)
	}
	selectRow(t, s, "Reader")
	keysPress(s, h, "r")
	s.page.roles.input.SetValue("Worker")
	keysPress(s, h, "enter")
	if got := s.page.roles.message; !strings.Contains(got, "The identity Helper was called Worker before, and agents may still have that name") {
		t.Errorf("message %q", got)
	}
}
