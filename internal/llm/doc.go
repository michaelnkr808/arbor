// Package llm holds the provider-neutral pieces Arbor uses to run a model
// call: conversation types, the Provider interface and the events a stream
// produces. The code that speaks to one program or API lives in a sub-package
// (llm/headless runs Claude Code, llm/codexp runs Codex). The rest of Arbor
// only sees the types in this package.
//
// # The idea in plain words
//
// Arbor builds a Conversation (a list of Messages made of Blocks) and calls
// Provider.Stream. The provider turns that into its own request, streams the
// reply back, and turns the reply into Events on a Go channel.
//
// A model's hidden reasoning travels as a Block of kind BlockReasoning that
// holds a Reasoning value: the provider's name plus raw JSON that only that
// provider reads. A provider keeps only the reasoning blocks it wrote itself,
// and reasoning is never saved to disk.
package llm
