//go:build !linux

package claudecode

func ExactStarts(pids []int) (map[int]ExactStart, string) { return nil, "" }
