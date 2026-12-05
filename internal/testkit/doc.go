// Package testkit holds the test fakes that need no Model: the fake llm.Provider
// and the fake claude, codex and tmux programs. Any package's tests may import
// it. Helpers that build the whole program (newTestModel, send, press) are not
// here: they live in internal/app's tests, because testkit must never import
// internal/app (that would be an import cycle once the views have packages).
package testkit
