package tmuxdesk

import (
	"context"
	"errors"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const parentLookLines = 20

func copiesFirst(o StartOptions) bool {
	return o.Fork != nil && startKind(o.Program).Learns(programs.ConversationNamed) && !startKind(o.Program).MakesCopyWorktree()
}

func (d *Desk) copyForFork(ctx context.Context, program string, o StartOptions) (bool, error) {
	k := startKind(o.Program)
	if o.Fork == nil || !k.Learns(programs.ConversationNamed) {
		return false, nil
	}
	if copiesFirst(o) && d.OpenCodeConfigDir == "" {
		return false, errors.New("Arbor's folder for OpenCode settings is not known, so the session can't be copied")
	}
	if why := d.parentBusy(ctx, k, o.Fork.Pane); why != "" {
		return false, errors.New(why)
	}
	if o.Fork.Still != nil {
		if why := o.Fork.Still(); why != "" {
			return false, errors.New(why)
		}
	}
	if !copiesFirst(o) {
		return false, nil
	}
	cctx, cancel := context.WithTimeout(ctx, openCodeCopyTimeout)
	defer cancel()
	if err := copyOpenCodeSession(cctx, d.programRunner(o), program, o.Dir, d.OpenCodeConfigDir, o.Fork.From, o.SessionID); err != nil {
		return false, err
	}
	return true, nil
}

var notIdleReaders = map[string]func(screen string) string{
	programs.IDOpenCode: OpenCodeNotIdle,
	programs.IDMuse:     MuseNotIdle,
	programs.IDGrok:     GrokNotIdle,
}

func NotIdle(k programs.Kind, screen string) (why string, readable bool) {
	read := notIdleReaders[k.ID]
	if read == nil {
		return "", false
	}
	return read(screen), true
}

func CopyWaits(notIdle string) (working, waits bool) {
	switch notIdle {
	case "", GrokDraftWhy:
		return false, false
	case OpenCodeWorkingWhy, GrokWorkingWhy:
		return true, true
	}
	return false, true
}

func (d *Desk) parentBusy(ctx context.Context, k programs.Kind, pane string) string {
	if pane == "" {
		return ""
	}
	screen, err := d.CapturePaneByID(ctx, pane, parentLookLines)
	if err != nil {
		return "Arbor can't read the screen of the " + k.Name + " agent it branches from, so its session is not copied: " + cutLine(err.Error(), 120)
	}
	why, readable := NotIdle(k, screen)
	if !readable {
		return "Arbor can't tell from " + k.Name + "'s screen whether it is idle, so its session is not copied"
	}
	switch working, waits := CopyWaits(why); {
	case working:
		return "The " + k.Name + " agent it branches from is working right now, so its session is not copied; branch it once it is idle"
	case waits:
		return "The " + k.Name + " agent it branches from is not idle at its box (" + why + "), so its session is not copied; branch it once it is idle"
	}
	return ""
}
