// Package docs holds the documents built into the arbor program. The Guide
// (guide.md) is shown on GitHub and, from the same file, in Arbor's own Guide
// panel (internal/app/home.go), so the two never say different things.
package docs

import _ "embed"

// Guide is docs/guide.md, the plain-words guide for a newcomer.
//
//go:embed guide.md
var Guide string
