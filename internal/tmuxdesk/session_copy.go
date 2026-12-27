package tmuxdesk

import (
	"context"
	"errors"
	"fmt"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const parentLookLines = 20

func NamesOwnCopy(program string) bool { return startKind(program).Launch().ForkFlag != "" }

func copiesFirst(o StartOptions) bool {
	return o.Fork != nil && startKind(o.Program).Learns(programs.ConversationNamed) && !NamesOwnCopy(o.Program)
}

func (d *Desk) copyForFork(ctx context.Context, program string, o StartOptions) (bool, error) {
	k := startKind(o.Program)
	if o.Fork == nil || !k.Learns(programs.ConversationNamed) {
		return false, nil
	}
	if copiesFirst(o) && d.OpenCodeConfigDir == "" {
		return false, errors.New("Arbor's folder for OpenCode settings is not known, so the session can't be copied")
	}
	if !copiesFirst(o) {
		if why := copyUnavailable(ctx, program, k); why != "" {
			return false, errors.New(why)
		}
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

func copyUnavailable(ctx context.Context, program string, k programs.Kind) string {
	flag := k.Launch().ForkFlag
	help, err := readHelpOf(ctx, k, program)
	switch {
	case err != nil:
		return fmt.Sprintf("Arbor could not read %s's help to see whether it can copy a session, so nothing was started: %s", k.Name, cutLine(err.Error(), 120))
	case !flagLine(flag).Match(help):
		return fmt.Sprintf("this %s can't copy a session: its help does not list %s, so nothing was started; update %s, then branch again", k.Name, flag, k.Name)
	}
	return ""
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
