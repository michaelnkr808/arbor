package ui

import (
	"fmt"
	"reflect"

	tea "github.com/charmbracelet/bubbletea"
)

// Arbor's own copy of an escape sequence Bubble Tea does not know.
//
// The idea in plain words: Bubble Tea hands on a sequence it does not know
// (Shift+Enter sent as a key of its own, the terminal's answer to Arbor's DA1
// question) as a slice of its input buffer, a type it does not export, and its
// reader fills that same buffer with the next keys as soon as the message is
// handed over. A model that reads the message later can find the next keys'
// bytes in it: "wer2;13~" (the end of "lower") where Shift+Enter was. KeepCSI,
// the program's filter, copies the bytes the moment the message comes out of
// Bubble Tea's channel, before any model sees it, and everything in Arbor
// reads that copy, a CSIMsg. This file is the only place that may name
// Bubble Tea's type (TestOnlyKeepCSIReadsBubbleTeasSequence holds that).
//
// The copy alone leaves one moment open: Bubble Tea's reader may read again
// between handing the message over and the filter's copy. GatedInput
// (gatedinput.go) closes it: the reader does not read again before the
// program has taken in everything from the read before.

// CSIMsg is an escape sequence Bubble Tea did not know, "ESC [" included,
// in Arbor's own copy.
type CSIMsg struct{ Seq string }

// KeepCSI is the program's filter (tea.WithFilter): it turns Bubble Tea's
// unknown CSI sequence into a CSIMsg holding a copy of its bytes, drops
// GatedInput's marker (gatedinput.go), and hands every other message on as
// it is.
func KeepCSI(_ tea.Model, msg tea.Msg) tea.Msg {
	if _, ok := msg.(inputMark); ok {
		return nil
	}
	if h, ok := msg.(handOffMsg); ok { // a filter without the gate (handoff.go)
		return handOff(h, nil)
	}
	if fmt.Sprintf("%T", msg) != "tea.unknownCSISequenceMsg" {
		return msg
	}
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.Uint8 {
		return msg
	}
	return CSIMsg{Seq: string(v.Bytes())}
}

// IsShiftEnter reports whether msg is Shift+Enter sent as a key of its own:
// tmux sends it so only with its extended-keys option set to "always", as
// "ESC [27;2;13~", or "ESC [13;2u" in the csi-u format. With extended-keys
// "off" or "on" (Arbor does not ask for the extended keys) Shift+Enter
// arrives as a plain Enter, and sends.
func IsShiftEnter(msg tea.Msg) bool {
	c, ok := msg.(CSIMsg)
	return ok && (c.Seq == "\x1b[27;2;13~" || c.Seq == "\x1b[13;2u")
}

// isDA1Answer is whether msg is the terminal's answer to DA1,
// "ESC [ ?" and anything up to a final "c".
func isDA1Answer(msg tea.Msg) bool {
	c, ok := msg.(CSIMsg)
	return ok && len(c.Seq) >= 4 && c.Seq[:3] == "\x1b[?" && c.Seq[len(c.Seq)-1] == 'c'
}
