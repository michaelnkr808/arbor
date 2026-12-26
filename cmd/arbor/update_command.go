package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/selfupdate"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	updateDone        = 0
	updateFailed      = 1
	updateUsage       = 2
	updateByAnother   = 3
	updateInterrupted = 130
)

const updateHelp = `usage: arbor update

Asks GitHub for the newest Arbor and updates this copy, the same as
arbor --update. A copy installed another way (Homebrew, go install) is left
alone, and the line to run is printed. Ctrl+C stops it and leaves the old copy
whole.`

func runUpdate(args []string, configDir string, stdout, stderr io.Writer) int {
	if len(args) == 1 && slices.Contains([]string{"-h", "-help", "--help", "help"}, args[0]) {
		fmt.Fprintln(stdout, updateHelp)
		return updateDone
	}
	if len(args) > 0 {
		fmt.Fprintln(stderr, "arbor update: takes no arguments")
		return updateUsage
	}
	_, noPath := selfPath()
	_, noHome := arborHome(configDir)
	if err := cmp.Or(noPath, noHome); err != nil {
		fmt.Fprintln(stderr, "arbor update:", err)
		return updateFailed
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	src := startUpdates(configDir, nil, true)
	if src == nil {
		fmt.Fprintln(stderr, "This Arbor was built from source, not from a release: pull the newest code and build it again")
		return updateFailed
	}
	home := src.Home
	if freshHome(home) {
		scratch, err := os.MkdirTemp("", "arbor-update-")
		if err != nil {
			fmt.Fprintln(stderr, "arbor update:", err)
			return updateFailed
		}
		defer os.RemoveAll(scratch)
		src.Home = scratch
	}
	return updateNow(ctx, src, home, stdout, stderr)
}

func updateNow(ctx context.Context, src *selfupdate.Updater, home string, stdout, stderr io.Writer) int {
	fail := func(line string) int {
		fmt.Fprintln(stderr, line)
		return updateFailed
	}
	if src.Off != "" {
		return fail(ui.OneLine(src.Off))
	}
	have := src.Install.Version
	stopped := func() int {
		fmt.Fprintln(stderr, "Stopped. Arbor "+have+" stays as it was")
		return updateInterrupted
	}

	found, err := src.Look(ctx, true)
	var file *fs.PathError
	switch {
	case err != nil && ctx.Err() != nil:
		return stopped()
	case errors.Is(err, selfupdate.ErrNoRelease) && found.Version == "":
		return fail("There is no Arbor release to update to yet")
	case errors.Is(err, selfupdate.ErrNoRelease):
		return fail("GitHub names no release right now, so nothing was changed")
	case errors.Is(err, selfupdate.ErrHeld):
		return fail("Another Arbor is looking for a new version or updating right now: try again in a moment")
	case errors.As(err, &file):
		return fail("Arbor could not use its own folder, so nothing was changed: " + ui.OneLine(err.Error()))
	case err != nil:
		return fail("GitHub did not say which Arbor is newest: check your connection, then try arbor --update again")
	case found.Version == "":
		fmt.Fprintln(stdout, "Arbor "+have+" is the newest version")
		return updateDone
	}

	fmt.Fprintln(stdout, "Arbor "+found.Version+" is out, you have "+have)
	if src.Install.Kind != selfupdate.Download {
		if cmd := src.Install.Command(); cmd != "" {
			fmt.Fprintln(stdout, "To update, run: "+cmd)
		} else {
			fmt.Fprintln(stdout, "Arbor can't replace this copy itself: update it the way you installed it")
		}
		return updateByAnother
	}

	fmt.Fprintln(stdout, "Getting it. Ctrl+C stops it")
	if err := src.Update(ctx, found.Version); err != nil {
		said := "Arbor was not updated: " + ui.OneLine(err.Error())
		switch {
		case errors.Is(err, selfupdate.ErrBusy):
			return fail(said)
		case src.Replaced() != nil:
			return fail("This command changed nothing: the arbor file changed while it ran. Run arbor --update again")
		case errors.Is(err, selfupdate.ErrStopped):
			return stopped()
		}
		return fail(said + ". " + have + " stays as it was")
	}
	fmt.Fprintln(stdout, "Updated to Arbor "+found.Version)
	if _, open := workspace.ReadWaiting(home, time.Now()); open {
		fmt.Fprintln(stdout, "The Arbor that is open runs the old version until you quit it and open it again")
	}
	return updateDone
}

func printVersion(configDir string, terminal bool, stdout, stderr io.Writer) {
	fmt.Fprintln(stdout, "arbor", versionString())
	if !terminal {
		return
	}
	src := startUpdates(configDir, nil, true)
	if src == nil {
		return
	}
	if found := src.Saved(); found.Version != "" && !found.Left {
		fmt.Fprintln(stderr, "Arbor "+found.Version+" is out: run arbor --update")
	}
}
