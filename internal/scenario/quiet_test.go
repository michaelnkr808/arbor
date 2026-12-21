package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regression: running the suite posted real macOS notifications ("quiet-moss
// needs you ...") because the desk's PATH reached the real osascript. The
// notifiers must resolve to the stand-ins in the bins folder.
func TestDeskNotifiersAreStandIns(t *testing.T) {
	d, _ := open(t)
	path := ""
	for _, kv := range d.env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	for _, name := range []string{"osascript", "notify-send"} {
		got := lookIn(path, name)
		if got == "" || filepath.Dir(got) != d.bins.Dir {
			t.Fatalf("%s resolves to %q, not inside %s: a real notification could be posted", name, got, d.bins.Dir)
		}
	}
}

// lookIn is exec.LookPath against an explicit PATH value (the test process's
// own PATH is shared by parallel tests, so it cannot be changed).
func lookIn(path, name string) string {
	for _, dir := range filepath.SplitList(path) {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// A blocked worker raises a notification; it must land in the stand-in
// notifier's log. The lead has not answered the worker yet (an answered
// worker raises none), so the notification is certain, not a race.
func TestANotificationGoesToTheStandInNotifier(t *testing.T) {
	d, pane := open(t)
	_, lead := ready(d, pane)
	// Arbor sends nothing for its first 10 seconds (agentsview notifyQuiet),
	// and a report it finds on its first look of the crews is old news, so the
	// worker appears after both.
	time.Sleep(12 * time.Second)
	fakeWorker(d, lead, "blk1", true, "BLOCKED\nQuestion: which color?")
	d.Wait("the blocked worker's notification in the stand-in log", Budget(60*time.Second), func() bool {
		return strings.Contains(d.Notifications(), "blk1")
	})
	// A home with no hooks.json runs no hook: not even hooks.lock is made.
	if _, err := os.Stat(filepath.Join(d.ArborHome, "hooks.lock")); err == nil {
		t.Error("hooks.lock was made in a home with no hooks.json")
	}
}
