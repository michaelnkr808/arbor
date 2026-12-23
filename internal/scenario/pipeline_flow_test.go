package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const flowHeadOne = "d00dfeed00d00dfeed00d00dfeed00d00dfeed01"
const flowHeadTwo = "d00dfeed00d00dfeed00d00dfeed00d00dfeed02"

func TestPipelineDrawsAReportedFixLoop(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.Git(d.Project, "remote", "add", "origin", "https://github.com/made-up-owner/made-up-repo.git")
	stand := filepath.Join(d.Root, "standin-gh")
	if err := os.MkdirAll(stand, 0o755); err != nil {
		t.Fatal(err)
	}
	open := `[{"number": 41, "title": "made-up loop", "url": "https://github.com/made-up-owner/made-up-repo/pull/41",
  "updatedAt": "2026-01-02T09:00:00Z", "headRefName": "made-up-loop", "isDraft": false, "headRefOid": "` + flowHeadTwo + `",
  "files": [{"path": "README.md"}],
  "commits": [{"oid": "` + flowHeadOne + `", "committedDate": "2026-01-02T05:00:00Z"}, {"oid": "` + flowHeadTwo + `", "committedDate": "2026-01-02T07:00:00Z"}],
  "comments": [
   {"id": "c1", "author": {"login": "made-up"}, "authorAssociation": "OWNER", "body": "Review #41 at ` + flowHeadOne + `: findings", "createdAt": "2026-01-02T06:00:00Z"},
   {"id": "c2", "author": {"login": "made-up"}, "authorAssociation": "OWNER", "body": "Review #41 at ` + flowHeadTwo + `: findings", "createdAt": "2026-01-02T08:00:00Z"}],
  "reviews": [], "statusCheckRollup": []}]`
	if err := os.WriteFile(filepath.Join(stand, "open.json"), []byte(open), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \"$1\" in\nauth) exit 0 ;;\npr) for a in \"$@\"; do [ \"$a\" = merged ] && { echo '[]'; exit 0; }; done; cat '" +
		filepath.Join(stand, "open.json") + "'; exit 0 ;;\nesac\nexit 1\n"
	if err := os.WriteFile(filepath.Join(stand, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for i, e := range d.env {
		if rest, ok := strings.CutPrefix(e, "PATH="); ok {
			d.env[i] = "PATH=" + stand + ":" + rest
		}
	}
	pane := d.StartArbor("main")
	toList(d, pane)
	startAgent(d, pane)
	d.Keys(pane, ":")
	d.Type(pane, "pipeline")
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "#41 back from review with findings", func(s string) bool {
		return strings.Contains(s, "✗ #41")
	})
	d.Press(pane, "Escape", "the list again", func(s string) bool {
		return onList(s) && !strings.Contains(s, "✗ #41")
	})
}
