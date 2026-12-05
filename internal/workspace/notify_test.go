package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNotifyDefaultsWhenMissing(t *testing.T) {
	w := Open(t.TempDir())
	cfg, err := w.LoadNotify()
	if err != nil || !cfg.Enabled || len(cfg.Muted) != 0 {
		t.Fatalf("defaults wrong: %+v %v", cfg, err)
	}
}

func TestNotifyMuteUnmutePersists(t *testing.T) {
	home := t.TempDir()
	w := Open(home)
	for _, name := range []string{"zed", "alpha", "zed"} {
		if _, err := w.SetMuted(name, true); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Open(home).LoadNotify() // a fresh handle: really read from disk
	if err != nil || !reflect.DeepEqual(cfg.Muted, []string{"alpha", "zed"}) || !cfg.IsMuted("zed") {
		t.Fatalf("after muting: %+v %v", cfg, err)
	}
	if _, err := w.SetMuted("alpha", false); err != nil {
		t.Fatal(err)
	}
	cfg, _ = Open(home).LoadNotify()
	if !reflect.DeepEqual(cfg.Muted, []string{"zed"}) || cfg.IsMuted("alpha") {
		t.Fatalf("after unmuting: %+v", cfg)
	}
}

func TestNotifyFileWithoutEnabledMeansOn(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "notify.json")
	if err := os.WriteFile(path, []byte(`{"muted":["b"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Open(home).LoadNotify()
	if err != nil || !cfg.Enabled || !cfg.IsMuted("b") {
		t.Fatalf("got %+v %v", cfg, err)
	}
	if err := os.WriteFile(path, []byte(`{"enabled":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _ = Open(home).LoadNotify()
	if cfg.Enabled {
		t.Error("enabled:false was ignored")
	}
}

func TestNotifyDamagedFileIsKept(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "notify.json")
	if err := os.WriteFile(path, []byte(`{nope`), 0o600); err != nil {
		t.Fatal(err)
	}
	w := Open(home)
	if _, err := w.LoadNotify(); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("err = %v", err)
	}
	if _, err := w.SetMuted("x", true); err == nil {
		t.Error("muting overwrote a damaged file")
	}
	if data, _ := os.ReadFile(path); string(data) != `{nope` {
		t.Errorf("damaged file changed: %q", data)
	}
}

func TestNotifyQuietNoticesDefaultOnAndPersist(t *testing.T) {
	home := t.TempDir()
	w := Open(home)
	if cfg, err := w.LoadNotify(); err != nil || !cfg.QuietNotices {
		t.Fatalf("default: %+v %v", cfg, err)
	}
	if err := os.WriteFile(filepath.Join(home, "notify.json"), []byte(`{"enabled":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := w.LoadNotify(); !cfg.QuietNotices {
		t.Fatal("a file from before the switch must mean on")
	}
	cfg := DefaultNotifyConfig()
	cfg.QuietNotices = false
	if err := w.SaveNotify(cfg); err != nil {
		t.Fatal(err)
	}
	if got, _ := Open(home).LoadNotify(); got.QuietNotices || !got.Enabled {
		t.Fatalf("after saving off: %+v", got)
	}
}

func TestSaveNotifyKeepsKeysItDoesNotKnow(t *testing.T) {
	w := newWS(t)
	path := filepath.Join(w.home, notifyFile)
	if err := os.MkdirAll(w.home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"enabled":true,"handoff_notices":false,"muted":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.SetMuted("noisy", true); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil || got["handoff_notices"] != false || !strings.Contains(string(data), "noisy") {
		t.Errorf("notify.json after a save: %s", data)
	}
	if cfg, err := w.LoadNotify(); err != nil || !cfg.IsMuted("noisy") {
		t.Errorf("cfg %+v err %v", cfg, err)
	}
}
