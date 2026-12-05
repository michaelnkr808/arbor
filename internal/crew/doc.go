// Package crew reads a Claude Code lead's workers.
//
// The idea in plain words: when a Claude Code session hands work to
// subagents, Claude Code leaves two small files per worker on disk (who it is,
// and a running transcript). This package looks at those files, read-only, and
// says: here are the lead's workers, which are still going, and what each one
// last reported (DONE, or BLOCKED with a question).
//
// These are Claude Code's own internal files, not a promised format. So everything
// here is defensive: unknown fields are ignored, a half-written last line is
// skipped, reads are size-bounded, and a file that can't be read or parsed
// makes the whole lead "unreadable" instead of producing guessed data. The
// caller shows that as "can't read this lead's workers".
//
// Nothing is written to disk. The package never reads the environment: the
// home folder is passed in. It does file reads, so call it from the poll
// goroutine, never from Update or View.
package crew
