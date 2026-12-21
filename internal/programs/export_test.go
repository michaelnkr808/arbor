package programs

import "slices"

// NewRowForTest is a row of a program Arbor has no entry for: k's exported
// fields, started as l says, and allowed nothing but the picker's start.
func NewRowForTest(k Kind, l Launch) Kind {
	k.launch = l
	k.rules = map[Action]Rule{StartPicker: {Allowed: true}}
	return k
}

// AddRowForTest puts k on the list of known programs until the returned
// func runs.
func AddRowForTest(k Kind) (remove func()) {
	old := kinds
	kinds = append(slices.Clone(kinds), k)
	return func() { kinds = old }
}
