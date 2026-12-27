package settingsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/mcpview"
)

func TestTheMCPTabTakesInASignInNoticeAnotherWindowTurnedOff(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.to("remote:")
	if err := mcpview.SetSignInOff(e.fake.home, "remote", true); err != nil {
		t.Fatal(err)
	}
	e.s.TakeSaved(e.h)
	if d := e.s.mcpDetail().Explain; !strings.Contains(d, "The sign-in notice is off for this server.") {
		t.Fatalf("the tab still says %q", d)
	}
	e.keys("n")
	if mcpview.LoadSignIn(e.fake.home).NoticeOff("remote") {
		t.Errorf("n did not turn on what the tab showed as off (%q)", e.h.notice)
	}
}

func TestADamagedSignInFileIsLeftAloneAndSaid(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	path := filepath.Join(e.fake.home, "mcp-signin.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.to("remote:")
	e.keys("n")
	if !strings.Contains(e.h.notice, "could not be saved") || !strings.Contains(e.h.notice, "mcp-signin.json can't be read") {
		t.Errorf("notice %q", e.h.notice)
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Errorf("the file is now %q", data)
	}
}
