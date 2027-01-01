package workspace

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/filelock"
	"github.com/michaelnkr808/arbor/internal/flagwords"
)

const StartJournalFile = "start-journal.json"

type StartIntent struct {
	Token    string    `json:"token"`
	Project  string    `json:"project"`
	Node     string    `json:"node"`
	Name     string    `json:"name"`
	Conv     string    `json:"conv"`
	Dir      string    `json:"dir"`
	Session  string    `json:"session"`
	Writer   int       `json:"writer"`
	Server   string    `json:"server"`
	At       time.Time `json:"at"`
	WasPID   int       `json:"was_pid"`
	WasStart string    `json:"was_start"`
	WasPane  string    `json:"was_pane"`
}

type StartReport struct {
	Name    string `json:"name,omitempty"`
	Own     bool   `json:"own,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	Unread  bool   `json:"unread,omitempty"`
}

type StartNote struct {
	Token       string          `json:"token"`
	Project     string          `json:"project"`
	Node        string          `json:"node,omitempty"`
	Program     string          `json:"program"`
	Name        string          `json:"name"`
	Session     string          `json:"session"`
	Dir         string          `json:"dir"`
	Conv        string          `json:"conv,omitempty"`
	NewConv     string          `json:"new_conv,omitempty"`
	Skip        bool            `json:"skip,omitempty"`
	SkipChosen  bool            `json:"skip_chosen,omitempty"`
	Permission  string          `json:"permission,omitempty"`
	Model       string          `json:"model,omitempty"`
	ModelFrom   string          `json:"model_from,omitempty"`
	Report      StartReport     `json:"report"`
	Writer      int             `json:"writer"`
	WriterStart string          `json:"writer_start"`
	At          time.Time       `json:"at"`
	New         json.RawMessage `json:"new,omitempty"`
	First       *StartFirst     `json:"first,omitempty"`
	Greets      bool            `json:"greets,omitempty"`
	Taken       bool            `json:"taken,omitempty"`
}

type StartFirst struct {
	Text   string `json:"text"`
	Going  bool   `json:"going,omitempty"`
	Edited bool   `json:"edited,omitempty"`
	Unsure bool   `json:"unsure,omitempty"`
}

func SparesFirst(older string, edited bool, newer string) bool {
	return edited || strings.Contains(older, WorkerTaskHead) && !strings.Contains(newer, WorkerTaskHead)
}

func AsideToken(id string) string {
	back := []byte(id)
	slices.Reverse(back)
	return string(back) + id
}

func FirstSetAside(token string) bool {
	half := len(token) / 2
	return half > 0 && token == AsideToken(token[half:])
}

func FirstKeptAs(token, id string) bool {
	return id != "" && (strings.HasPrefix(token, id) || token == AsideToken(id))
}

const (
	StopForRestart = "restart"
	StopForClose   = "close"
	StopForStop    = "stop"
	StopForPause   = "pause"
	StopForDelete  = "delete"
)

type StopNote struct {
	Token       string          `json:"token"`
	Project     string          `json:"project"`
	Node        string          `json:"node"`
	PID         int             `json:"pid"`
	Start       string          `json:"start"`
	Typed       string          `json:"typed,omitempty"`
	For         string          `json:"for,omitempty"`
	Session     string          `json:"session,omitempty"`
	Flags       string          `json:"flags,omitempty"`
	OwnerName   string          `json:"owner_name,omitempty"`
	Model       string          `json:"model,omitempty"`
	Effort      string          `json:"effort,omitempty"`
	Permission  string          `json:"permission,omitempty"`
	PromptFile  string          `json:"prompt_file,omitempty"`
	Lost        string          `json:"lost,omitempty"`
	Record      json.RawMessage `json:"record,omitempty"`
	Writer      int             `json:"writer"`
	WriterStart string          `json:"writer_start"`
	At          time.Time       `json:"at"`
}

type startJournalFile struct {
	Starts map[string]StartIntent `json:"starts"`
	Notes  map[string]StartNote   `json:"notes,omitempty"`
	Stops  map[string]StopNote    `json:"stops,omitempty"`
}

var errStartJournalBusy = errors.New(StartJournalFile + " is being changed by another Arbor window")

func StartIntentKey(project, node string) string { return project + "/" + node }

func (w *Workspace) startJournalPath() string { return filepath.Join(w.home, StartJournalFile) }

func (w *Workspace) HasStartJournal() bool {
	_, err := os.Lstat(w.startJournalPath())
	return err == nil
}

func (w *Workspace) StartJournal() (map[string]StartIntent, error) {
	f, err := w.readStartJournal()
	return f.Starts, err
}

func (w *Workspace) StartNotes() (map[string]StartNote, error) {
	f, err := w.readStartJournal()
	return f.Notes, err
}

func (w *Workspace) readStartJournal() (startJournalFile, error) {
	var f startJournalFile
	if _, err := readJSON(w.startJournalPath(), &f); err != nil {
		return startJournalFile{}, err
	}
	if f.Starts == nil {
		f.Starts = map[string]StartIntent{}
	}
	if f.Notes == nil {
		f.Notes = map[string]StartNote{}
	}
	if f.Stops == nil {
		f.Stops = map[string]StopNote{}
	}
	return f, nil
}

func (w *Workspace) changeStartJournal(change func(map[string]StartIntent)) error {
	return w.changeStartFile(func(f *startJournalFile) { change(f.Starts) })
}

func (w *Workspace) changeStartFile(change func(*startJournalFile)) error {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockFor(w.startJournalPath()+".lock", time.Second, errStartJournalBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	all, err := w.readStartJournal()
	if err != nil {
		return err
	}
	change(&all)
	if len(all.Starts)+len(all.Notes)+len(all.Stops) == 0 {
		if err := os.Remove(w.startJournalPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	all.keepPlainFlags()
	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(w.startJournalPath(), data)
}

func (f *startJournalFile) keepPlainFlags() {
	for token, n := range f.Notes {
		n.New = flagwords.KeepIn(n.New, "Flags", "Lost")
		f.Notes[token] = n
	}
	for token, n := range f.Stops {
		kept, dropped := flagwords.Keep(n.Flags)
		n.Flags, n.Lost = kept, flagwords.Lost(n.Lost, dropped)
		n.Record = flagwords.KeepIn(n.Record, "agent_flags", "launch_lost")
		f.Stops[token] = n
	}
}

func (w *Workspace) PutStartIntent(e StartIntent) error {
	return w.changeStartJournal(func(all map[string]StartIntent) {
		all[StartIntentKey(e.Project, e.Node)] = e
	})
}

func (w *Workspace) DropStartIntent(project, node, token string) error {
	return w.changeStartJournal(func(all map[string]StartIntent) {
		key := StartIntentKey(project, node)
		if e, ok := all[key]; ok && e.Token == token {
			delete(all, key)
		}
	})
}

func (w *Workspace) StopNotes() (map[string]StopNote, error) {
	f, err := w.readStartJournal()
	return f.Stops, err
}

func (w *Workspace) PutStopNote(n StopNote) error {
	return w.changeStartFile(func(f *startJournalFile) { f.Stops[n.Token] = n })
}

func (w *Workspace) DropStopNote(token string) error {
	return w.changeStartFile(func(f *startJournalFile) { delete(f.Stops, token) })
}

func (w *Workspace) PutStartNote(n StartNote) error {
	return w.changeStartFile(func(f *startJournalFile) { f.Notes[n.Token] = n })
}

func (w *Workspace) DropStartNote(token string) error {
	return w.changeStartFile(func(f *startJournalFile) { delete(f.Notes, token) })
}

func (w *Workspace) TakeStartNote(token, session string) (n StartNote, took bool, err error) {
	err = w.changeStartFile(func(f *startJournalFile) {
		if n, took = f.Notes[token]; !took || n.Taken {
			took = false
			return
		}
		if n.Session, n.New, n.Taken = session, nil, true; n.First != nil {
			f.Notes[token] = n
		} else {
			delete(f.Notes, token)
		}
	})
	return n, took && err == nil, err
}

func (w *Workspace) MarkStartFirst(token string) error {
	return w.changeStartFirst(token, func(n *StartNote) { n.First.Going = true })
}

func (w *Workspace) UnsureStartFirst(token string) error {
	return w.changeStartFirst(token, func(n *StartNote) { n.First.Unsure = true })
}

func (w *Workspace) KeepStartFirst(token string) error {
	return w.changeStartFirst(token, func(n *StartNote) { n.First.Going = false })
}

func (w *Workspace) OwesFirst(project, session, but string, turn time.Time) bool {
	if !w.HasStartJournal() {
		return false
	}
	notes, err := w.StartNotes()
	if err != nil {
		return false
	}
	for _, n := range notes {
		if n.First != nil && n.First.Text != but && !(n.Taken && turn.After(n.At)) && n.Project == project && SameAgentName(n.Session, session) {
			return true
		}
	}
	return false
}

func (w *Workspace) SettleStartFirst(token string) error {
	if !w.HasStartJournal() {
		return nil
	}
	return w.changeStartFile(func(f *startJournalFile) {
		n, ok := f.Notes[token]
		switch {
		case !ok || n.First == nil:
		case n.Taken:
			delete(f.Notes, token)
		default:
			n.First = nil
			f.Notes[token] = n
		}
	})
}

func (w *Workspace) SettleFirstKeptAs(id string) error {
	if !w.HasStartJournal() {
		return nil
	}
	notes, _ := w.StartNotes()
	maps.DeleteFunc(notes, func(token string, n StartNote) bool { return n.First == nil || !FirstKeptAs(token, id) })
	if len(notes) == 0 {
		return nil
	}
	var unsettled error
	_, err := w.ChangeHeldMail(func(all map[string]HeldMessage, mail *[]MailMessage) {
		held := slices.ContainsFunc(*mail, func(e MailMessage) bool { return e.ID == id })
		for _, e := range all {
			held = held || e.ID == id
		}
		for token := range notes {
			if held {
				unsettled = errors.Join(unsettled, w.SettleStartFirst(token))
			}
		}
	})
	return errors.Join(unsettled, err)
}

func (w *Workspace) DropOwedFirsts(project, session string) error {
	return w.dropOwedFirsts(project, session, func(StartFirst) bool { return true })
}

func (w *Workspace) DropOlderFirsts(project, session, text string) error {
	return w.dropOwedFirsts(project, session, func(f StartFirst) bool { return !SparesFirst(f.Text, f.Edited, text) })
}

func (w *Workspace) DropOwedFirst(project, session, text string) error {
	return w.dropOwedFirsts(project, session, func(f StartFirst) bool { return f.Text == text })
}

func (w *Workspace) dropOwedFirsts(project, session string, drops func(StartFirst) bool) error {
	return w.changeStartFile(func(f *startJournalFile) {
		maps.DeleteFunc(f.Notes, func(_ string, n StartNote) bool {
			return n.Taken && n.Project == project && n.Session == session && (n.First == nil || drops(*n.First))
		})
	})
}

func (w *Workspace) MoveOwedFirsts(project, from, to string) error {
	if from == to || !w.HasStartJournal() {
		return nil
	}
	return w.changeStartFile(func(f *startJournalFile) {
		for token, n := range f.Notes {
			if n.Taken && n.Project == project && n.Session == from {
				n.Session = to
				f.Notes[token] = n
			}
		}
	})
}

func (w *Workspace) changeStartFirst(token string, change func(*StartNote)) error {
	if !w.HasStartJournal() {
		return nil
	}
	return w.changeStartFile(func(f *startJournalFile) {
		if n, ok := f.Notes[token]; ok && n.First != nil {
			first := *n.First
			n.First = &first
			change(&n)
			f.Notes[token] = n
		}
	})
}

const startTrialBytes = 4096

type cantNoteStart struct{ err error }

func (e cantNoteStart) Error() string {
	why := e.err
	var at *os.PathError
	if errors.As(why, &at) {
		why = at.Err
	}
	return StartJournalFile + " can't be written (" + why.Error() + ")"
}

func (e cantNoteStart) Unwrap() error { return e.err }

func CantNoteStart(err error) bool { return errors.As(err, new(cantNoteStart)) }

func (w *Workspace) CanNoteStart() error {
	if err := w.CheckStartJournal(); err != nil {
		return cantNoteStart{err}
	}
	return nil
}

func (w *Workspace) CheckStartJournal() error {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockFor(w.startJournalPath()+".lock", time.Second, errStartJournalBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	if err := w.setAsideStartJournal(); err != nil {
		return err
	}
	trial, err := os.CreateTemp(w.home, StartJournalFile+".trial-*")
	if err != nil {
		return err
	}
	defer os.Remove(trial.Name())
	_, err = trial.Write(make([]byte, startTrialBytes))
	return errors.Join(err, trial.Close())
}

func (w *Workspace) setAsideStartJournal() error {
	path := w.startJournalPath()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var f startJournalFile
	if json.Unmarshal(data, &f) == nil {
		return nil
	}
	aside, err := filelock.SetAside(path)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.startAsides = append(w.startAsides, aside)
	return nil
}

func (w *Workspace) TakeStartJournalsSetAside() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.startAsides
	w.startAsides = nil
	return out
}

func (w *Workspace) DropStartIntentOf(project, node string) error {
	return w.changeStartFile(func(f *startJournalFile) { delete(f.Starts, StartIntentKey(project, node)) })
}
