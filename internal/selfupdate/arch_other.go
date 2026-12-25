//go:build !darwin

package selfupdate

import "runtime"

const system = runtime.GOOS

func processor() string { return runtime.GOARCH }
