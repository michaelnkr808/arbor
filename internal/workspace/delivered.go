package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const DeliveredFile = "delivered.json"

const (
	deliveredPerAgent = 20
	maxDelivered      = 500
	deliveredKeep     = 7 * 24 * time.Hour
	maxDeliveredBytes = 256 << 10
)

type Delivered struct {
	ID   string    `json:"id"`
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
}

type deliveredFile struct {
	Delivered []Delivered `json:"delivered"`
}

func (w *Workspace) DeliveredPath(projectID string) string {
	return filepath.Join(w.projectDir(projectID), DeliveredFile)
}

func deliveredName(s string) bool {
	return s != "" && len(s) <= 128 && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

func (w *Workspace) ReadDelivered(projectID string) ([]Delivered, error) {
	if !layoutProjectID(projectID) {
		return nil, nil
	}
	f, err := os.OpenFile(w.DeliveredPath(projectID), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", DeliveredFile, err)
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a plain file", DeliveredFile)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxDeliveredBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", DeliveredFile, err)
	}
	if len(data) > maxDeliveredBytes {
		return nil, fmt.Errorf("%s is damaged: bigger than %d bytes", DeliveredFile, maxDeliveredBytes)
	}
	var got deliveredFile
	if err := json.Unmarshal(data, &got); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", DeliveredFile, err)
	}
	return keepDelivered(got.Delivered, w.now()), nil
}

func keepDelivered(in []Delivered, now time.Time) []Delivered {
	all := append([]Delivered(nil), in...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].At.After(all[j].At) })
	var out []Delivered
	ids := map[string]bool{}
	per := map[string]int{}
	for _, d := range all {
		if !heldIDForm.MatchString(d.ID) || ids[d.ID] || !deliveredName(d.From) || !deliveredName(d.To) || d.At.IsZero() || now.Sub(d.At) > deliveredKeep || len(out) >= maxDelivered {
			continue
		}
		from, to := sessionName(d.From), sessionName(d.To)
		if per[from] >= deliveredPerAgent && per[to] >= deliveredPerAgent {
			continue
		}
		ids[d.ID] = true
		per[from]++
		per[to]++
		out = append(out, d)
	}
	return out
}

func (w *Workspace) changeDelivered(projectID string, change func([]Delivered) []Delivered) ([]Delivered, error) {
	if !layoutProjectID(projectID) {
		return nil, errors.New("there is no project folder to keep it in")
	}
	if err := w.ensureDirInsideHome(w.projectDir(projectID)); err != nil {
		return nil, err
	}
	lock, err := flockWait(w.DeliveredPath(projectID) + ".lock")
	if err != nil {
		return nil, err
	}
	defer lock.Release()
	old, err := w.ReadDelivered(projectID)
	if err != nil {
		old = nil
	}
	next := keepDelivered(change(old), w.now())
	if err := writeJSON(w.DeliveredPath(projectID), deliveredFile{Delivered: append([]Delivered{}, next...)}); err != nil {
		return nil, err
	}
	return next, nil
}

func (w *Workspace) RecordDelivered(projectID string, d Delivered) ([]Delivered, error) {
	d.At = d.At.UTC()
	return w.changeDelivered(projectID, func(old []Delivered) []Delivered { return append([]Delivered{d}, old...) })
}

func (w *Workspace) CarryDelivered(projectID, from, to string) error {
	if from == "" || to == "" || SameAgentName(from, to) {
		return nil
	}
	old, err := w.ReadDelivered(projectID)
	if err != nil {
		return err
	}
	held := false
	for _, d := range old {
		held = held || SameAgentName(d.From, from) || SameAgentName(d.To, from)
	}
	if !held {
		return nil
	}
	_, err = w.changeDelivered(projectID, func(old []Delivered) []Delivered {
		for i := range old {
			if SameAgentName(old[i].From, from) {
				old[i].From = to
			}
			if SameAgentName(old[i].To, from) {
				old[i].To = to
			}
		}
		return old
	})
	return err
}
