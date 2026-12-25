package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var undeliveredForm = regexp.MustCompile(`^[0-9a-f]{16}\.txt$`)

// UndeliveredDir is the folder in Arbor's home that keeps the text of an
// agent's message Arbor could not type whole, one file each, for the person.
const UndeliveredDir = "undelivered"

// MailFromArbor is the sender of a message Arbor itself writes to an agent:
// no agent can have this name (ValidAgentName takes no spaces).
const MailFromArbor = "Arbor itself"

// KeepUndelivered writes the whole text of a message that is not delivered
// under its id and returns the file's path, "" when it could not. Files it wrote more than heldKeep
// ago go; any other file there stays, and a folder that is a link is refused.
func (w *Workspace) KeepUndelivered(id, from, to, text string, now time.Time) (string, error) {
	if !heldIDForm.MatchString(id) {
		return "", errors.New("the message has no id Arbor made")
	}
	dir := filepath.Join(w.home, UndeliveredDir)
	if err := w.checkDirInsideHome(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if info, err := os.Lstat(dir); err != nil {
		return "", err
	} else if !info.IsDir() {
		return "", errors.New(UndeliveredDir + " is a link, not a folder of Arbor's own, so nothing is written there")
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if !undeliveredForm.MatchString(e.Name()) {
				continue
			}
			if info, err := e.Info(); err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) > heldKeep {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	path := filepath.Join(dir, id+".txt")
	head := "From " + cleanOneLine(from, 128) + " to " + cleanOneLine(to, 128) + ", not delivered " + now.Format("2006-01-02 15:04") + "\n\n"
	if err := writeFileAtomicMode(path, []byte(head+text+"\n"), 0o600); err != nil {
		return "", err
	}
	return path, nil
}
