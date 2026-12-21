package modellist

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTheListSeesTheConfigFolderTheRowNames(t *testing.T) {
	t.Setenv("CODEX_HOME", filepath.Join(t.TempDir(), "mycodexhome"))
	codexStandIn(t, "printf '{\"models\":[{\"slug\":\"%s\",\"visibility\":\"list\"}]}' \"$(basename \"$CODEX_HOME\")\"")
	res, err := fresh().lookup(context.Background(), codex(), mustCatalog(t))
	if err != nil || !slices.Equal(res.Names, []string{"mycodexhome"}) {
		t.Fatalf("names %v err %v", res.Names, err)
	}
}

func TestACanceledListEndsItsProcess(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	codexStandIn(t, "echo $$ > "+pidFile+"\nexec sleep 30")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := fresh().lookup(ctx, codex(), mustCatalog(t))
		done <- err
	}()
	var pid int
	for range 100 {
		if data, err := os.ReadFile(pidFile); err == nil && strings.TrimSpace(string(data)) != "" {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("the stand-in never started")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the lookup did not end")
	}
	for range 60 {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("process %d is still running", pid)
	_ = syscall.Kill(pid, syscall.SIGKILL)
}
