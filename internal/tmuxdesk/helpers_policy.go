package tmuxdesk

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const sideloadKey = "disableSideloadFlags"

var managedPreferences = func() []string { return preferencePaths("com.anthropic.claudecode") }

func preferencePaths(domain string) []string {
	dir, file := filepath.Join(systemRoot, "Library", "Managed Preferences"), domain+".plist"
	paths := []string{filepath.Join(dir, file)}
	if u, err := user.Current(); err == nil && u.Username != "" {
		paths = append(paths, filepath.Join(dir, u.Username, file))
	}
	return paths
}

func plutil(words ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/plutil", words...).Output()
}

func preferenceFile(path, base64Key, base string) ownFile {
	f := ownFile{path: path, base: base, extra: true}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return f
	}
	if _, f.err = plutil("-lint", path); f.err != nil {
		return f
	}
	if base64Key == "" {
		f.inline, f.err = plutil("-convert", "json", "-o", "-", path)
		return f
	}
	text, err := plutil("-extract", base64Key, "raw", "-o", "-", path)
	if err != nil {
		f.inline = []byte{}
		return f
	}
	f.inline, f.err = base64.StdEncoding.DecodeString(strings.TrimSpace(string(text)))
	return f
}

var preferenceSays = func(path, key string) bool {
	out, err := plutil("-extract", key, "raw", "-o", "-", path)
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

func claudeSideloadOff() bool {
	var files []string
	if home := claudeConfigHome(); home != "" {
		files = append(files, filepath.Join(home, "remote-settings.json"))
	}
	for _, p := range workspace.ManagedMCPPaths {
		dir := filepath.Dir(p)
		more, _ := filepath.Glob(filepath.Join(dir, "managed-settings.d", "*.json"))
		files = append(append(files, filepath.Join(dir, "managed-settings.json")), more...)
	}
	for _, f := range files {
		if data, err := os.ReadFile(f); err == nil && sideloadOffIn(data) {
			return true
		}
	}
	for _, p := range managedPreferences() {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && preferenceSays(p, sideloadKey) {
			return true
		}
	}
	return false
}

func sideloadOffIn(data []byte) bool {
	var settings map[string]json.RawMessage
	if json.Unmarshal(data, &settings) != nil {
		return false
	}
	if string(settings[sideloadKey]) == "true" {
		return true
	}
	for _, part := range settings {
		var inner map[string]json.RawMessage
		if json.Unmarshal(part, &inner) == nil && string(inner[sideloadKey]) == "true" {
			return true
		}
	}
	return false
}

const (
	refusedFile = ".claude-refused"
	refusedKept = 24 * time.Hour
	refusedWhy  = "your Claude Code ended at once with its message that your organization turned --plugin-dir off (disableSideloadFlags), so for a day Arbor starts it without them"
)

func refusedLately(folder string, now time.Time) bool {
	info, err := os.Stat(filepath.Join(folder, refusedFile))
	return folder != "" && err == nil && now.Sub(info.ModTime()) < refusedKept
}

func rememberRefused(folder string) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, refusedFile), []byte("Claude Code refused --plugin-dir or --agents\n"), 0o600)
}

func sideloadRefused(screen string) string {
	text := strings.Join(strings.Fields(screen), "")
	if !strings.Contains(text, sideloadKey) {
		return ""
	}
	give := startKind(ProgramClaude).Launch().Helpers
	for _, flag := range []string{give.Flag, give.NativeFlag} {
		if strings.Contains(text, flag) {
			return flag
		}
	}
	return ""
}

var (
	helperWatch    = 10 * time.Second
	helperWatchGap = 300 * time.Millisecond
)

const helperWatchOption = "@arbor-helper-watch"

func (d *Desk) watchHelpers(o StartOptions, pane string) {
	if !o.helpersHeld().sideloaded() || !paneIDRe.MatchString(pane) || helperWatch <= 0 {
		return
	}
	folder, within, gap := HelpersDir, helperWatch, helperWatchGap
	go func() {
		d.finishHelperWatches(folder, within, gap, false)
		d.watchHelperStart(pane, folder, within, gap)
	}()
}

func (d *Desk) FinishHelperWatches(folder string) {
	if _, err := os.Stat(folder); folder == "" || err != nil {
		return
	}
	d.finishHelperWatches(folder, helperWatch, helperWatchGap, true)
}

func (d *Desk) finishHelperWatches(folder string, within, gap time.Duration, young bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id} #{"+helperWatchOption+"}")
	if err != nil {
		return
	}
	var all sync.WaitGroup
	for _, line := range strings.Split(out, "\n") {
		pane, mark, _ := strings.Cut(strings.TrimSpace(line), " ")
		nanos, err := strconv.ParseInt(mark, 10, 64)
		if err != nil || !paneIDRe.MatchString(pane) {
			continue
		}
		end, last := time.Unix(0, nanos), time.Now().Add(within)
		if end.After(time.Now()) && !young {
			continue
		}
		if end.After(last) {
			end = last
		}
		all.Add(1)
		go func() {
			defer all.Done()
			d.followHelperStart(pane, folder, mark, end, gap)
		}()
	}
	all.Wait()
}

func (d *Desk) watchHelperStart(pane, folder string, within, gap time.Duration) {
	end := time.Now().Add(within)
	mark, err := d.holdHelperPane(pane, end)
	if err != nil {
		return
	}
	d.followHelperStart(pane, folder, mark, end, gap)
}

func (d *Desk) holdHelperPane(pane string, end time.Time) (string, error) {
	ctx := context.Background()
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{remain-on-exit} #{"+helperWatchOption+"}")
	if err != nil {
		return "", err
	}
	own, held, _ := strings.Cut(strings.TrimSpace(out), " ")
	if own != "off" && held == "" {
		return "", nil
	}
	mark := strconv.FormatInt(end.UnixNano(), 10)
	if _, err := d.tmux(ctx, d.Timeout, "set-option", "-p", "-t", pane, helperWatchOption, mark, ";", "set-option", "-p", "-t", pane, "remain-on-exit", "failed"); err != nil {
		_, _ = d.tmux(ctx, d.Timeout, "set-option", "-p", "-u", "-t", pane, helperWatchOption)
		return "", err
	}
	return mark, nil
}

func (d *Desk) followHelperStart(pane, folder, mark string, end time.Time, gap time.Duration) {
	ctx, cancel := context.WithDeadline(context.Background(), end.Add(10*time.Second))
	if !end.After(time.Now()) {
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
	}
	defer cancel()
	for {
		out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id} #{pane_dead} #{"+helperWatchOption+"}")
		f := append(strings.Fields(out), "", "", "")
		if err != nil || f[0] != pane || f[2] != mark {
			return
		}
		if f[1] == "1" {
			d.helperStartEnded(ctx, pane, folder, mark)
			return
		}
		if !time.Now().Before(end) {
			break
		}
		time.Sleep(gap)
	}
	if mark != "" {
		_, _ = d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", pane, "#{==:#{remain-on-exit},failed}", "set-option -p -u -t "+pane+" remain-on-exit",
			";", "set-option", "-p", "-u", "-t", pane, helperWatchOption)
	}
}

func (d *Desk) helperStartEnded(ctx context.Context, pane, folder, mark string) {
	screen, err := d.tmux(ctx, d.Timeout, "capture-pane", "-p", "-J", "-t", pane, "-S", "-50")
	if flag := sideloadRefused(screen); err == nil && flag != "" {
		why := "Claude Code did not start: your organization turned " + flag + " off (disableSideloadFlags), which is how Arbor hands it your workers. Start the agent again: for a day it starts without them"
		if err := rememberRefused(folder); err != nil {
			why = "Claude Code did not start: your organization turned " + flag + " off (disableSideloadFlags), and Arbor could not keep a note of it (" + err.Error() + ")"
		}
		noteHelpersFirst(why)
	}
	if mark != "" {
		_, _ = d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", pane, "#{&&:#{pane_dead},#{==:#{remain-on-exit},failed}}", "kill-pane -t "+pane)
	}
}
