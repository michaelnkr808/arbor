package common

// LineKind says what the open line will do with its text.
type LineKind int

const (
	LineNone    LineKind = iota // no line is open
	LineSearch                  // "/": search the list for the text
	LineCommand                 // ":": run the text as a command
)
