package programs

import (
	"slices"
	"time"
)

// CatalogFormat is how a program writes the models it offers.
type CatalogFormat int

const (
	// CatalogLines: one model name per line (ParseModels).
	CatalogLines CatalogFormat = iota + 1
	// CatalogCodexJSON: Codex's own catalog, a JSON document whose listed
	// entries carry the names its -m flag takes.
	CatalogCodexJSON
	// CatalogTabLines: one model per line, its flag name then a tab then
	// the name the program shows people.
	CatalogTabLines
	CatalogBulletLines
	CatalogPlainLines
)

// ModelCatalog says how to ask a program for the models it offers and how to
// read the answer.
type ModelCatalog struct {
	// Args are the words after Program that print the models.
	Args []string
	// Fallback are the words that print the list built into the program,
	// asked when Args fail; nil when there is none.
	Fallback []string
	// Env are variables the read keeps beyond the usual ones, such as the
	// program's own certificate setting.
	Env    []string
	Format CatalogFormat
	// Progress are the starts of the lines the program prints to its error
	// stream while it works, which are no error when the read fails.
	Progress  []string
	SignedOut []string
	SignIn    string
	Levels    bool
	Slashes   bool
	// Timeout is how long the program may take; zero is the caller's own limit.
	Timeout time.Duration
}

var codexCatalog = ModelCatalog{
	Args:     []string{"debug", "models"},
	Fallback: []string{"debug", "models", "--bundled"},
	Env:      []string{"CODEX_CA_CERTIFICATE"},
	Format:   CatalogCodexJSON,
	Levels:   true,
	Timeout:  5 * time.Second,
}

var antigravityCatalog = ModelCatalog{
	Args:     []string{"models"},
	Format:   CatalogTabLines,
	Levels:   true,
	Progress: []string{"Fetching available models"},
	Timeout:  5 * time.Second,
}

var grokCatalog = ModelCatalog{
	Args:      []string{"models"},
	Format:    CatalogBulletLines,
	SignedOut: []string{"You are not authenticated"},
	SignIn:    "grok login",
	Slashes:   true,
	Timeout:   5 * time.Second,
}

var museCatalog = ModelCatalog{
	Args:      []string{"exec", "--list-models"},
	Format:    CatalogPlainLines,
	Progress:  []string{"muse: local session messaging disabled"},
	SignedOut: []string{"missing meta credentials"},
	SignIn:    "muse login",
	Slashes:   true,
	Timeout:   5 * time.Second,
}

// ModelCatalog is how k's models are listed, false when Arbor does not ask
// the program. The slice is a new one each call.
func (k Kind) ModelCatalog() (ModelCatalog, bool) {
	switch {
	case k.catalog != nil:
		cat := *k.catalog
		cat.Args = slices.Clone(cat.Args)
		cat.Fallback = slices.Clone(cat.Fallback)
		cat.Env = slices.Clone(cat.Env)
		cat.Progress = slices.Clone(cat.Progress)
		cat.SignedOut = slices.Clone(cat.SignedOut)
		return cat, true
	case k.modelsArgs != nil:
		return ModelCatalog{Args: slices.Clone(k.modelsArgs), Format: CatalogLines}, true
	}
	return ModelCatalog{}, false
}
