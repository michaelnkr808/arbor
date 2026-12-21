package app

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/settingsview"
)

func TestSpaceCyclesTheQuietThreshold(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowQuiet)
	if text := pageText(e.m); !strings.Contains(text, "Quiet after: 20 min") {
		t.Fatalf("default is not shown:\n%s", text)
	}
	for _, want := range []int{30, 60, 0, 10, 20} {
		press(e.m, " ")
		if got := savedSettings(t, e).QuietMinutes; got != want {
			t.Errorf("quiet_minutes = %d, want %d", got, want)
		}
		if got := e.m.agents.QuietAfter(); got.Minutes() != float64(want) {
			t.Errorf("quietAfter = %v after saving %d", got, want)
		}
	}
	press(e.m, "enter") // enter cycles too
	if got := savedSettings(t, e).QuietMinutes; got != 30 {
		t.Errorf("enter: quiet_minutes = %d, want 30", got)
	}
}

func TestQuietRowShowsOffForZero(t *testing.T) {
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowQuiet)
	press(e.m, " ") // 30
	press(e.m, " ") // 60
	press(e.m, " ") // 0
	if text := pageText(e.m); !strings.Contains(text, "Quiet after: off") {
		t.Errorf("0 should read off:\n%s", text)
	}
	data, err := os.ReadFile(e.settingsPath)
	if err != nil || !strings.Contains(string(data), `"quiet_minutes": 0`) {
		t.Errorf("settings.json = %s, %v", data, err)
	}
}

func TestNotificationsTabHasAQuietNoticesSwitch(t *testing.T) {
	e := settingsEnv(t)
	goTab(t, e.m, settingsview.TabAlerts)
	if text := pageText(e.m); !strings.Contains(text, "Quiet notices: on") {
		t.Fatalf("default is not on:\n%s", text)
	}
	press(e.m, "j") // past Quiet after, under Notifications
	press(e.m, "j")
	press(e.m, "enter")
	cfg, err := e.ws.LoadNotify()
	if err != nil || cfg.QuietNotices || !cfg.Enabled {
		t.Errorf("after enter: %+v, %v", cfg, err)
	}
	if text := pageText(e.m); !strings.Contains(text, "Quiet notices: off") || !strings.Contains(text, "Notifications: on") {
		t.Errorf("tab did not follow:\n%s", text)
	}
	if e.m.agents.Notify().Cfg.QuietNotices {
		t.Error("the live notifier did not follow")
	}
	press(e.m, " ")
	if cfg, _ := e.ws.LoadNotify(); !cfg.QuietNotices {
		t.Error("space did not turn it back on")
	}
}
