package arbormcp

import (
	"os"
	"strconv"
	"strings"
)

func ParentOf(pid int) (int, error) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, err
	}
	s := string(stat)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, errNoProcess
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 {
		return 0, errNoProcess
	}
	return strconv.Atoi(f[1])
}
