package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/machines"
)

func machineWindows(t *testing.T) (path string, one, two *Model) {
	t.Helper()
	e := newProjectEnv(t)
	other := openModel(t, e.ws, e.b, e.userHome)
	for _, m := range []*Model{e.m, other} {
		fleet := machines.NewFleet(machines.Config{SSH: "/usr/bin/false"})
		t.Cleanup(fleet.Stop)
		m.EnableMachines(fleet)
	}
	return filepath.Join(e.ws.Home(), machines.FileName), e.m, other
}

func machineNames(list []machines.Machine) string {
	names := make([]string, len(list))
	for i, m := range list {
		names[i] = m.Name + "=" + m.Dest
	}
	return strings.Join(names, " ")
}

func TestAWindowTakesInTheMachinesAnotherWindowSaved(t *testing.T) {
	path, one, two := machineWindows(t)
	for _, step := range []struct{ word, want string }{
		{"machine add studio a", "studio=a"},
		{"machine add mini b", "studio=a mini=b"},
		{"machine remove studio", "mini=b"},
		{"machine add studio c", "mini=b studio=c"},
	} {
		one.commandMachine(strings.TrimPrefix(step.word, "machine "))
		send(two, agentsview.ClaudeTickMsg{})
		if got := machineNames(two.fleet.Machines()); got != step.want {
			t.Errorf("after :%s the other window watches %q, want %q (%q)", step.word, got, step.want, one.notice)
		}
	}
	kept := two.fleet.Client("mini")
	send(two, agentsview.ClaudeTickMsg{})
	if two.fleet.Client("mini") != kept {
		t.Error("a look that changed nothing dialled the machine again")
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	send(two, agentsview.ClaudeTickMsg{})
	if got := machineNames(two.fleet.Machines()); got != "mini=b studio=c" {
		t.Errorf("a damaged file left %q watched", got)
	}
}

func TestTwoWindowsSavingMachinesAtOnceLoseNone(t *testing.T) {
	path, one, two := machineWindows(t)
	const adds = 15
	var wg sync.WaitGroup
	for i, m := range []*Model{one, two} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range adds {
				word := fmt.Sprintf("add w%d-%d host", i, n)
				m.commandMachine(word)
				for strings.Contains(m.notice, "another Arbor window") {
					m.commandMachine(word)
				}
				if !strings.HasPrefix(m.notice, "Saved") {
					t.Errorf("%s: %q", word, m.notice)
				}
			}
		}()
	}
	wg.Wait()
	if list, err := machines.Load(path); err != nil || len(list) != 2*adds {
		t.Errorf("%d machines saved, want %d (%v)", len(list), 2*adds, err)
	}
}

func TestAMachineSaveIsRefusedWhileTheFileIsHeldOrDamaged(t *testing.T) {
	path, one, _ := machineWindows(t)
	one.commandMachine("add studio a")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(says string) {
		t.Helper()
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, word := range []string{"add mini b", "remove studio"} {
			one.commandMachine(word)
			if !strings.Contains(one.notice, "Couldn't save the machines") || !strings.Contains(one.notice, says) {
				t.Errorf("%s: notice %q", word, one.notice)
			}
		}
		if now, err := os.ReadFile(path); err != nil || string(now) != string(before) {
			t.Errorf("the file is now %q, %v", now, err)
		}
		if got := machineNames(one.fleet.Machines()); got != "studio=a" {
			t.Errorf("the window watches %q", got)
		}
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	refused("another Arbor window")
	lock.Close()
	if err := os.WriteFile(path, good[:len(good)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	refused("machines.json can't be read")
}
