package agentops

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestShipNeverCommitsOrPushesASecretFile(t *testing.T) {
	r := newFoldRig(t, true)
	bare := addOrigin(t, r)
	fakeGH(t, 0, "")
	r.ship(t)
	write(t, filepath.Join(r.cwt, ".env"), "TOKEN=x\n")
	r.press(t, "y")
	if files := git(t, r.repo, "ls-tree", "-r", "--name-only", "arbor/child"); strings.Contains(files, ".env") {
		t.Errorf("committed %q", files)
	}
	if refs := remoteRefs(t, bare); refs != "" {
		t.Errorf("pushed %q", refs)
	}
	if !strings.Contains(r.h.notice+r.st.AgentFoldView(), ".env") {
		t.Errorf("nothing names the file: %q", r.h.notice)
	}
}
