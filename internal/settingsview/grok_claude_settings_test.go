package settingsview

import (
	"strings"
	"testing"
)

func TestGrokBuildIsSaidToFollowClaudeCodesSettings(t *testing.T) {
	const want = "bypassPermissions there means it asks nothing"
	if why := RowPermissions.explanation(); !strings.Contains(why, want) {
		t.Errorf("the setting: %s", why)
	}
	for backend, says := range map[string]bool{"grok": true, "muse": false, "claudecode": false} {
		s, h := identities(t)
		writeTo(t, h.real.RolePath("ix.md"), "---\nname: Ix\nkind: agent\nbackend: "+backend+"\n---\nhi\n")
		s.ReloadRoles(h, "ix.md")
		selectRow(t, s, "Ix")
		text := strings.Join(strings.Fields(detail(s, h)), " ")
		if strings.Contains(text, want) != says {
			t.Errorf("%s: %s", backend, text)
		}
	}
}
