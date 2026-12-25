package main

import (
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	"github.com/michaelnkr808/arbor/internal/selfupdate"
)

const updatedEnv = "ARBOR_UPDATED_FROM"

var channel string

var updatesForTest = func(*selfupdate.Updater) {}

func takeUpdatedEnv() string {
	v := os.Getenv(updatedEnv)
	_ = os.Unsetenv(updatedEnv)
	return v
}

func updatedNote(from, now string) string {
	if !selfupdate.Newer(now, from) {
		return ""
	}
	return "Updated to Arbor " + now + ". Quit and reopen other Arbor windows to bring them along; on another computer, update Arbor there too"
}

func builtInClone(info *debug.BuildInfo) bool {
	return slices.ContainsFunc(info.Settings, func(s debug.BuildSetting) bool { return s.Key == "vcs" || strings.HasPrefix(s.Key, "vcs.") })
}

func startUpdates(configDir string, args []string, terminal bool) *selfupdate.Updater {
	exe, err := selfPath()
	if err != nil {
		return nil
	}
	home, err := arborHome(configDir)
	if err != nil {
		return nil
	}
	info, _ := debug.ReadBuildInfo()
	in := selfupdate.Detect(version, channel, versionString(), info != nil && builtInClone(info), exe)
	if in.Kind == selfupdate.Source {
		return nil
	}
	u := selfupdate.New(in, home)
	switch {
	case !terminal || len(args) > 0:
		u.Off = "Arbor looks for new versions only when you open it yourself in a terminal"
	case configDir != "":
		u.Off = "Arbor does not look for new versions while it runs with --config-dir"
	}
	updatesForTest(u)
	return u
}

func reopen(u *selfupdate.Updater) error {
	return syscall.Exec(u.Install.Path, os.Args, append(os.Environ(), updatedEnv+"="+u.Install.Version))
}
