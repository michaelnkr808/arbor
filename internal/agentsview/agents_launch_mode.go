package agentsview

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/flagwords"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

const (
	modeChunk   = 256 << 10
	maxModeScan = 256 << 20
	maxModeLine = 4 << 20
)

type modeLine struct {
	Type           string `json:"type"`
	IsSidechain    bool   `json:"isSidechain"`
	PermissionMode string `json:"permissionMode"`
	Timestamp      string `json:"timestamp"`
}

type usedMode struct {
	mode string
	at   time.Time
}

func lineMode(line []byte) usedMode {
	if !bytes.Contains(line, []byte(`"permissionMode"`)) {
		return usedMode{}
	}
	var l modeLine
	if json.Unmarshal(line, &l) != nil || l.Type != "user" || l.IsSidechain {
		return usedMode{}
	}
	at, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
	return usedMode{l.PermissionMode, at}
}

func lastPermissionMode(path string) usedMode {
	f, err := os.Open(path)
	if err != nil {
		return usedMode{}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return usedMode{}
	}
	buf := make([]byte, modeChunk)
	var pieces [][]byte
	held, tooLong := 0, false
	hold := func(b []byte) {
		if tooLong {
			return
		}
		if held+len(b) > maxModeLine {
			pieces, held, tooLong = nil, 0, true
			return
		}
		pieces = append(pieces, bytes.Clone(b))
		held += len(b)
	}
	finish := func(head []byte) usedMode {
		defer func() { pieces, held, tooLong = nil, 0, false }()
		if tooLong || len(head)+held > maxModeLine {
			return usedMode{}
		}
		line := make([]byte, 0, len(head)+held)
		line = append(line, head...)
		for i := len(pieces) - 1; i >= 0; i-- {
			line = append(line, pieces[i]...)
		}
		return lineMode(line)
	}
	end, scanned := info.Size(), int64(0)
	for end > 0 && scanned < maxModeScan {
		start := max(0, end-modeChunk)
		chunk := buf[:end-start]
		if n, _ := f.ReadAt(chunk, start); n != len(chunk) {
			return usedMode{}
		}
		for {
			nl := bytes.LastIndexByte(chunk, '\n')
			if nl < 0 {
				break
			}
			if used := finish(chunk[nl+1:]); used.mode != "" {
				return used
			}
			chunk = chunk[:nl]
		}
		if start == 0 {
			return finish(chunk)
		}
		hold(chunk)
		scanned += end - start
		end = start
	}
	return usedMode{}
}

func ModeFlags(mode string, skip bool, permission string) (bool, string) {
	switch {
	case mode == "bypassPermissions":
		return true, ""
	case launchPermission[mode]:
		return false, mode
	}
	return skip && permission == "", permission
}

func (l RestartLaunch) WithoutStraySkip(skipSetting bool) RestartLaunch {
	l.Skip = l.Skip && skipSetting
	if l.Skip {
		l.Permission = ""
	}
	return l
}

func (m *State) WithoutStraySkip(l RestartLaunch) RestartLaunch {
	return l.WithoutStraySkip(m.host.DefaultSkipSetting())
}

func (m *State) RecordedMode(id, dir string) string { return m.lastMode(id, dir).mode }

func (m *State) RecordedModeAt(id, dir string) time.Time { return m.lastMode(id, dir).at }

func (m *State) lastMode(id, dir string) usedMode {
	if !safeSessionID(id) {
		return usedMode{}
	}
	sdirs := claudeSessionDirs(m.host.UserHome(), dir)
	if len(sdirs) == 0 {
		return usedMode{}
	}
	id = latestConversation(sessionDirHolding(sdirs, id), id)
	return lastPermissionMode(filepath.Join(sessionDirHolding(sdirs, id), id+".jsonl"))
}

func (m *State) keepRecordedMode(o *tmuxdesk.StartOptions, id, dir string) {
	if !programs.ByProgram(o.Program).IsClaudeCode() {
		return
	}
	o.SkipPermissions, o.Permission = ModeFlags(m.RecordedMode(id, dir), o.SkipPermissions, o.Permission)
}

func (m *State) barSkip(ctx context.Context, o *tmuxdesk.StartOptions, lost string) {
	left, limits := tracking.LeftIn(ctx), flagwords.Limits(lost)
	if !left.Barred && !limits {
		return
	}
	if limits {
		left.Mode = ""
	}
	skip, permission := tracking.AskingMode(o.SkipPermissions, o.Permission, left.Mode)
	o.SkipPermissions = skip
	if k := programs.ByProgram(o.Program); k.Has(programs.PermissionModes) && slices.Contains(k.Launch().Permissions, permission) {
		o.Permission = permission
	}
	m.roles.mu.Lock()
	defer m.roles.mu.Unlock()
	if own := common.CleanLine(o.Name, 20) + " started without its "; flagwords.Limits(lost) && o.Permission == tracking.ModeThatAsks && strings.HasPrefix(m.roles.note, own) {
		m.roles.note += tracking.AsksWordsOf(programs.ByProgram(o.Program))
	}
}

type keptModeKey struct{}

func WithKeptMode(ctx context.Context, mode string) context.Context {
	return context.WithValue(ctx, keptModeKey{}, mode)
}

func keepModeOf(ctx context.Context, o *tmuxdesk.StartOptions) {
	if programs.ByProgram(o.Program).IsClaudeCode() {
		mode, _ := ctx.Value(keptModeKey{}).(string)
		o.SkipPermissions, o.Permission = ModeFlags(mode, o.SkipPermissions, o.Permission)
	}
}
