package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/michaelnkr808/arbor/internal/mcprun"
)

func workingDir() string {
	dir, _ := os.Getwd()
	return dir
}

func runMCPRun(args []string, home string, stdin io.Reader, stdout, stderr io.Writer, env []string) int {
	usage := func() int {
		fmt.Fprintln(stderr, "usage: arbor mcp run [--home ABSOLUTE_ARBOR_HOME] (FINGERPRINT NAME | --name NAME)")
		return 2
	}
	if len(args) > 0 {
		given, hasHome := "", false
		switch {
		case args[0] == "--home" && len(args) >= 2:
			given, args, hasHome = args[1], args[2:], true
		case strings.HasPrefix(args[0], "--home="):
			given, args, hasHome = strings.TrimPrefix(args[0], "--home="), args[1:], true
		}
		if hasHome {
			if !filepath.IsAbs(given) {
				fmt.Fprintln(stderr, "arbor mcp run: --home must be an absolute path")
				return 2
			}
			home = given
		}
	}
	if len(args) == 2 && args[0] == "--name" {
		return mcprun.Run(mcprun.Options{
			Home: home, Name: args[1], Current: true, Dir: workingDir(),
			Stdin: stdin, Stdout: stdout, Stderr: stderr, Env: env,
		})
	}
	if len(args) != 2 {
		return usage()
	}
	return mcprun.Run(mcprun.Options{
		Home: home, Fingerprint: args[0], Name: args[1],
		Stdin: stdin, Stdout: stdout, Stderr: stderr, Env: env,
	})
}
