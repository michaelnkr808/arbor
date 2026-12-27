package mcpview

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	windows    = 5
	windowRuns = 30
	windowEnv  = "ARBOR_TEST_MCP_WINDOW"
)

func untilFree(save func() error) error {
	err := save()
	for err != nil && strings.Contains(err.Error(), "another Arbor window") {
		err = save()
	}
	return err
}

func oneWindow(home string, window int) error {
	def, err := workspace.ParseMCPDef([]byte(`{"command":"x","env":{"A":""}}`))
	if err != nil {
		return err
	}
	for run := range windowRuns {
		name := fmt.Sprintf("s%d-%d", window, run)
		for _, save := range []func() error{
			func() error { return MarkSignInTold(home, "codex", name) },
			func() error { return SetSignInOff(home, name, true) },
			func() error { return RememberPending(home, name, def, []string{"env A"}) },
		} {
			if err := untilFree(save); err != nil {
				return err
			}
		}
	}
	return nil
}

func TestManyWindowsLoseNoSignInNoticeAndNoValueToType(t *testing.T) {
	if home := os.Getenv(windowEnv); home != "" {
		n, err := strconv.Atoi(os.Getenv(windowEnv + "_NUMBER"))
		if err == nil {
			err = oneWindow(home, n)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	home := t.TempDir()
	var wg sync.WaitGroup
	for n := range windows {
		cmd := exec.Command(os.Args[0], "-test.run=^TestManyWindowsLoseNoSignInNoticeAndNoValueToType$")
		cmd.Env = append(os.Environ(), windowEnv+"="+home, windowEnv+"_NUMBER="+strconv.Itoa(n))
		wg.Add(1)
		go func() {
			defer wg.Done()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("window %d: %v\n%s", n, err, out)
			}
		}()
	}
	wg.Wait()
	s, pending := LoadSignIn(home), LoadPending(home)
	if want := windows * windowRuns; len(s.Told) != want || len(s.Off) != want || len(pending) != want {
		t.Errorf("told %d, off %d, values %d; want %d of each", len(s.Told), len(s.Off), len(pending), want)
	}
}

func TestASaveOfADamagedOrHeldMCPFile(t *testing.T) {
	def, err := workspace.ParseMCPDef([]byte(`{"command":"x","env":{"A":""}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		file  string
		fresh bool
		saves []func(home string) error
	}{
		{"mcp-signin.json", true, []func(string) error{
			func(home string) error { return SetSignInOff(home, "gh", true) },
			func(home string) error { return MarkSignInTold(home, "codex", "gh") },
		}},
		{"mcp-values.json", false, []func(string) error{
			func(home string) error { return RememberPending(home, "gh", def, []string{"env A"}) },
			func(home string) error { return RememberPending(home, "gh", def, nil) },
		}},
	} {
		for i, save := range c.saves {
			home := t.TempDir()
			path := filepath.Join(home, c.file)
			damaged := `{"off":["sekret-value"`
			if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
				t.Fatal(err)
			}
			err := save(home)
			if c.fresh {
				if s := LoadSignIn(home); err != nil || !s.NoticeOff("gh") && !s.WasTold("codex", "gh") {
					t.Errorf("%s, save %d, damaged: %v, saved %+v", c.file, i, err, s)
				}
				if said := TakeSignInSetAside(home); !strings.Contains(said, "was damaged") || strings.Contains(said, "sekret") || TakeSignInSetAside(home) != "" {
					t.Errorf("%s, save %d: said %q, or said twice", c.file, i, said)
				}
			} else if err == nil || !strings.Contains(err.Error(), c.file+" can't be read") || strings.Contains(err.Error(), "sekret") {
				t.Errorf("%s, save %d, damaged: %v", c.file, i, err)
			}
			if data, _ := os.ReadFile(path); !c.fresh && string(data) != damaged {
				t.Errorf("%s, save %d: the damaged file is now %q", c.file, i, data)
			}
			if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
				t.Fatal(err)
			}
			if err := save(home); err == nil || !strings.Contains(err.Error(), "another Arbor window") {
				t.Errorf("%s, save %d, held: %v", c.file, i, err)
			}
			lock.Close()
			if data, _ := os.ReadFile(path); string(data) != "{}" {
				t.Errorf("%s, save %d: the held file is now %q", c.file, i, data)
			}
		}
	}
}
