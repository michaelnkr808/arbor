package tmuxdesk

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func ProcessFolder(ctx context.Context, pid int) string {
	if dir, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd"); err == nil {
		return dir
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	cmd.Env = []string{"LC_ALL=C", "PATH=/bin:/usr/bin:/usr/sbin:/sbin"}
	out, _ := cmd.Output()
	for _, l := range strings.Split(string(out), "\n") {
		if dir, ok := strings.CutPrefix(l, "n"); ok && strings.HasPrefix(dir, "/") {
			return dir
		}
	}
	return ""
}
