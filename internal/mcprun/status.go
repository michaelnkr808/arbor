package mcprun

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	StateStart    = "start"
	StateNotFound = "not-found"
	StateRefused  = "refused"
	StateFailed   = "failed"
	StateExit     = "exit"
)

const (
	statusFile    = "mcp-run.json"
	statusLock    = "mcp-run.lock"
	maxRecords    = 256
	maxStatusRead = 16 << 20
	maxKeyLen     = 64
	maxDetail     = 200
)

type Record struct {
	Fingerprint string    `json:"fingerprint"`
	Name        string    `json:"name"`
	State       string    `json:"state"`
	Code        int       `json:"code,omitempty"`
	PID         int       `json:"pid,omitempty"`
	Detail      string    `json:"detail,omitempty"`
	At          time.Time `json:"at"`
}

type statusDoc struct {
	Version int               `json:"version"`
	Records map[string]Record `json:"records"`
}

func capKey(s string) string {
	s = cleanDetail(s)
	if r := []rune(s); len(r) > maxKeyLen {
		s = string(r[:maxKeyLen])
	}
	return s
}

func recordKey(fingerprint, name string) string { return fingerprint + ":" + name }

func cleanDetail(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	if r := []rune(s); len(r) > maxDetail {
		s = string(r[:maxDetail])
	}
	return s
}

const keepAside = 3

func setAside(home string) {
	name := fmt.Sprintf("%s.bad.%s", statusFile, time.Now().UTC().Format("20060102T150405.000000000"))
	if os.Rename(filepath.Join(home, statusFile), filepath.Join(home, name)) != nil {
		return
	}
	old, _ := filepath.Glob(filepath.Join(home, statusFile+".bad.*"))
	sort.Strings(old)
	for len(old) > keepAside {
		os.Remove(old[0])
		old = old[1:]
	}
}

func readDoc(home string) statusDoc {
	doc, _ := readDocChecked(home)
	return doc
}

func readDocChecked(home string) (doc statusDoc, unreadable bool) {
	doc = statusDoc{Version: 1, Records: map[string]Record{}}
	f, err := os.Open(filepath.Join(home, statusFile))
	if err != nil {
		return doc, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxStatusRead+1))
	if err != nil || len(data) > maxStatusRead {
		return doc, true
	}
	var got statusDoc
	if json.Unmarshal(data, &got) != nil || got.Records == nil {
		return doc, true
	}
	doc.Records = got.Records
	return doc, false
}

func writeRecord(home string, r Record) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(home, statusLock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	doc, unreadable := readDocChecked(home)
	if unreadable {
		setAside(home)
	}
	r.Detail = cleanDetail(r.Detail)
	r.Fingerprint, r.Name = capKey(r.Fingerprint), capKey(r.Name)
	doc.Records[recordKey(r.Fingerprint, r.Name)] = r
	if len(doc.Records) > maxRecords {
		keys := make([]string, 0, len(doc.Records))
		for k := range doc.Records {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return doc.Records[keys[i]].At.Before(doc.Records[keys[j]].At) })
		for _, k := range keys[:len(doc.Records)-maxRecords] {
			delete(doc.Records, k)
		}
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(home, statusFile+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(home, statusFile)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func ReadStatus(home string) map[string]Record {
	return readDoc(home).Records
}

func Lookup(home, fingerprint, name string) (Record, bool) {
	r, ok := readDoc(home).Records[recordKey(fingerprint, name)]
	return r, ok
}
