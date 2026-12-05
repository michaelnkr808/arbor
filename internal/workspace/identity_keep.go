package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// The identity a conversation runs with, in plain words: Arbor composes an
// agent's prompt from its identity file at every start, and a restart, resume
// or restore has to hand that file over again. When nothing on record says
// which file that was (an agent Arbor adopted and then restarted), or the
// file is gone, the agent would start with less of itself than it had. So
// every start of a conversation leaves a small record, keyed by the
// conversation id (never by the agent's name, which changes on a restart and
// can be another agent's later): which file it was, its text, and the
// identity's own lines. A later start of the same conversation that is handed
// nothing, or whose file is gone, starts from that record instead.

// KeptIdentity is what a conversation was last started with.
type KeptIdentity struct {
	// Source is the identity's prompt file the start was made from (a role's
	// copy, its prompt_file, or the owner's own file), ~ expanded.
	Source string `json:"source"`
	// Text is Source's text as it was read, before any position line.
	Text string `json:"text"`
	// IdentityPrompt and IdentityBody are Positions' fields as that start
	// knew them, so the position rules can be applied to Text again.
	IdentityPrompt string `json:"identity_prompt,omitempty"`
	IdentityBody   string `json:"identity_body,omitempty"`
}

// maxKeptText caps what a record keeps of an identity file.
const maxKeptText = 256 << 10

// keptIdentityPath is where the record of one conversation goes; "" for an
// id that is not a plain session id.
func (w *Workspace) keptIdentityPath(sessionID string) string {
	if sessionID == "" || len(sessionID) > 128 || strings.Trim(sessionID, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
		return ""
	}
	return filepath.Join(w.home, "identities", sessionID+".json")
}

// KeepIdentity records what the conversation sessionID is being started with.
func (w *Workspace) KeepIdentity(sessionID string, k KeptIdentity) error {
	path := w.keptIdentityPath(sessionID)
	if path == "" {
		return errors.New("not a session id: " + sessionID)
	}
	if k.Source == "" || len(k.Text) > maxKeptText || w.originalPrompt(k.Source) != k.Source || w.isComposedPrompt(k.Source) {
		return nil // never one of Arbor's composed prompts: their position lines are not the identity
	}
	if err := w.checkDirInsideHome(filepath.Dir(path)); err != nil {
		return err
	}
	data, err := json.Marshal(k)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// isComposedPrompt reports whether path is under a project's prompts folder
// in Arbor's home, where the composed prompts go.
func (w *Workspace) isComposedPrompt(path string) bool {
	root := filepath.Join(w.home, "projects") + string(filepath.Separator)
	clean := filepath.Clean(path)
	return strings.HasPrefix(clean, root) && filepath.Base(filepath.Dir(clean)) == "prompts"
}

// KeptIdentityOf is the record of the conversation sessionID; false when it
// has none (it was never started with an identity file, or before records).
func (w *Workspace) KeptIdentityOf(sessionID string) (KeptIdentity, bool) {
	path := w.keptIdentityPath(sessionID)
	if path == "" {
		return KeptIdentity{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return KeptIdentity{}, false
	}
	var k KeptIdentity
	if json.Unmarshal(data, &k) != nil || k.Source == "" {
		return KeptIdentity{}, false
	}
	return k, true
}

// KeptPromptFile writes a kept identity's text where a start outside any
// project (nothing to compose) can be handed it, and returns that path.
func (w *Workspace) KeptPromptFile(sessionID string, k KeptIdentity) (string, error) {
	path := w.keptIdentityPath(sessionID)
	if path == "" {
		return "", errors.New("not a session id: " + sessionID)
	}
	path = strings.TrimSuffix(path, ".json") + ".md"
	if err := w.checkDirInsideHome(filepath.Dir(path)); err != nil {
		return "", err
	}
	return path, writeFileAtomic(path, []byte(k.Text))
}
