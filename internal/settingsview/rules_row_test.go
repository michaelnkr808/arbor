package settingsview

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestRulesRowShowsEachState(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowRules
	if indexOfRow(tabSettingRows(TabAgents), r) < 0 || r.label() != "Rules" || r.Title() != "Rules for every agent" {
		t.Fatalf("row %q %q on Agents %v", r.label(), r.Title(), indexOfRow(tabSettingRows(TabAgents), r) >= 0)
	}
	path := filepath.Join(filepath.Dir(s.SettingsPath), "rules.md")
	if got := s.SettingValue(r); got != "none ("+path+")" || s.settingShortValue(r) != "none" {
		t.Errorf("no file: %q / %q", got, s.settingShortValue(r))
	}
	for _, text := range []string{"", " \n\t\n"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		s.ShowSettings(h)
		if got := s.SettingValue(r); got != "none ("+path+")" {
			t.Errorf("%q: %q", text, got)
		}
	}
	if err := os.WriteFile(path, []byte("\nNever write code comments.\nFix the cause.\nAsk before deleting.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.ShowSettings(h)
	if got := s.SettingValue(r); got != "\"Never write code comments.\", 3 lines ("+path+")" || s.settingShortValue(r) != "3 lines" {
		t.Errorf("rules: %q / %q", got, s.settingShortValue(r))
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 64*1024+1), 0o600); err != nil {
		t.Fatal(err)
	}
	s.ShowSettings(h)
	if got := s.SettingValue(r); got != "rules.md is larger than 64 KiB, so it was left out ("+path+")" || s.settingShortValue(r) != "left out" {
		t.Errorf("too large: %q / %q", got, s.settingShortValue(r))
	}
	if err := os.WriteFile(path, []byte("a \xff b"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.ShowSettings(h)
	if got := s.SettingValue(r); !strings.HasPrefix(got, "rules.md is not UTF-8 text, so it was left out") {
		t.Errorf("bad utf-8: %q", got)
	}
	if why := r.explanation(); !strings.Contains(why, "in a project") || !strings.Contains(why, "Codex, OpenCode, Antigravity, Grok Build and Muse Code") || !strings.Contains(why, "never writes it") {
		t.Errorf("explanation %q", why)
	}
}

func TestRulesRowEnterOpensTheFileInTheEditor(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	s.Settings.Editor = "myeditor -w"
	*s.page.cursor() = indexOfRow(tabSettingRows(TabAgents), RowRules)
	if r, _ := s.page.row(); r != RowRules {
		t.Fatalf("cursor on %v", r)
	}
	cmd, used := s.HandleKey(h, press("enter"))
	if !used || cmd == nil {
		t.Fatalf("enter: used %v cmd %v notice %q", used, cmd != nil, h.notice)
	}
	path := filepath.Join(filepath.Dir(s.SettingsPath), "rules.md")
	if e := s.LastEdit(); e == nil || !slices.Contains(e.Args, path) || !strings.HasSuffix(e.Args[0], "myeditor") {
		t.Errorf("editor command %+v", e)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Arbor made rules.md itself: %v", err)
	}
	if cmd, _ := s.HandleKey(h, press(" ")); cmd != nil || !strings.Contains(h.notice, "enter to open rules.md") {
		t.Errorf("space: cmd %v notice %q", cmd != nil, h.notice)
	}
}

func TestRulesRowReadsTheFileOnlyOnEvents(t *testing.T) {
	reads := 0
	old := readRules
	readRules = func(home string) workspace.Rules {
		reads++
		return old(home)
	}
	t.Cleanup(func() { readRules = old })
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	if reads != 1 {
		t.Fatalf("New read rules.md %d times, want 1", reads)
	}
	*s.page.cursor() = indexOfRow(tabSettingRows(TabAgents), RowRules)
	for range 5 {
		_ = s.List(60, 20)
		_ = s.Detail(h, 60, 20)
	}
	if reads != 1 {
		t.Errorf("drawing read rules.md: %d reads", reads)
	}
	path := filepath.Join(filepath.Dir(s.SettingsPath), "rules.md")
	if err := os.WriteFile(path, []byte("One rule.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.settingShortValue(RowRules) != "none" {
		t.Errorf("a draw saw the new file before any event")
	}
	s.ShowSettings(h)
	if reads != 2 || s.settingShortValue(RowRules) != "1 line" {
		t.Errorf("opening the page: %d reads, value %q", reads, s.settingShortValue(RowRules))
	}
	s.openSearch(h)
	for _, k := range []string{"r", "u", "l"} {
		s.HandleKey(h, press(k))
		_ = s.List(60, 20)
		_ = s.Detail(h, 60, 20)
	}
	if reads != 3 {
		t.Errorf("search: %d reads, want 3 (one when it opened)", reads)
	}
	s.HandleRoleEdited(h, RoleEditedMsg{})
	if reads != 4 {
		t.Errorf("after the editor: %d reads, want 4", reads)
	}
}

func TestRulesRowWithANamedPipeDoesNotBlock(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	path := filepath.Join(filepath.Dir(s.SettingsPath), "rules.md")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
	})
	done := make(chan string, 1)
	go func() {
		s.ShowSettings(h)
		done <- s.SettingValue(RowRules)
	}()
	select {
	case got := <-done:
		if !strings.HasPrefix(got, "rules.md is a named pipe, not a file, so it was left out") {
			t.Errorf("value %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the Rules row blocked on a named pipe")
	}
}
