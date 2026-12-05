//go:build !darwin

package agentsview

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// readArgv is a process's exact argument list (/proc/<pid>/cmdline).
func readArgv(pid int) ([]string, error) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || len(raw) == 0 {
		return nil, errors.New("no argument list")
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00"), nil
}
