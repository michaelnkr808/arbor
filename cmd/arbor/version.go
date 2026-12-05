package main

import (
	"regexp"
	"runtime/debug"
	"strings"
)

// pseudoVersion matches the untagged versions Go makes up for a build of a
// clone (v0.0.0-20261204224644-d6541687511f, maybe +dirty): they name a commit,
// not a release.
var pseudoVersion = regexp.MustCompile(`[-.][0-9]{14}-[0-9a-f]{12}(\+dirty)?$`)

// version is set at build time: go build -ldflags "-X main.version=1.2.3".
var version string

// versionString is the version `arbor --version` prints: the build-time value
// if one was set, else the module version a `go install ...@v1.2.3` records,
// else "dev" (a build from a clone reports "(devel)" or nothing).
func versionString() string {
	info, ok := debug.ReadBuildInfo()
	buildInfo := ""
	if ok {
		buildInfo = info.Main.Version
	}
	return chooseVersion(version, buildInfo)
}

// chooseVersion picks between the ldflags value, the build info's main module
// version and "dev", in that order. "(devel)" and
// pseudo-versions are not releases.
func chooseVersion(ldflags, buildInfo string) string {
	if v := strings.TrimSpace(ldflags); v != "" {
		return v
	}
	if v := strings.TrimSpace(buildInfo); v != "" && v != "(devel)" && !pseudoVersion.MatchString(v) {
		return v
	}
	return "dev"
}
