package workspace

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

func TestTwoWindowsChangingThePickerMemoryKeepEachOthersChange(t *testing.T) {
	home := t.TempDir()
	const picks = 60
	mem := PickerMemory{Program: "codex", Models: map[string]string{}, Efforts: map[string]string{}}
	for i := range picks {
		mem.Models[strconv.Itoa(i)], mem.Efforts[strconv.Itoa(i)] = "m", "low"
	}
	if err := Open(home).SavePickerMemory(mem); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for window := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := Open(home)
			for i := window; i < picks; i += 3 {
				err := w.ForgetPickerChoice(strconv.Itoa(i), true, true)
				for err != nil && strings.Contains(err.Error(), "another Arbor window") {
					err = w.ForgetPickerChoice(strconv.Itoa(i), true, true)
				}
				if err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if got := Open(home).PickerMemory(); len(got.Models) != 0 || len(got.Efforts) != 0 || got.Program != "codex" {
		t.Errorf("came back: %+v", got)
	}
}

func TestAHeldPickerMemoryIsLeftAlone(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "picker.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if err := Open(home).SavePickerMemory(PickerMemory{Program: "codex"}); err == nil || !strings.Contains(err.Error(), "another Arbor window") {
		t.Errorf("error %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Errorf("the file is now %q", data)
	}
}
