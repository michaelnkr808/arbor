//go:build arbor_tools

// Command arbor-codex-picker prints the c picker's Model and Effort pop-ups
// for a plain Codex start on this machine, made by the picker's own code
// (agentsview.ListsFor) from a fresh read of Codex's list. It is built only
// with -tags arbor_tools and is not part of arbor.
package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func main() {
	k := programs.ByID(programs.IDCodex)
	res, err := modellist.Fresh(context.Background(), k)
	if err != nil {
		fmt.Println("read failed:", err)
	}
	lists := agentsview.ListsFor(k, res, err)
	fmt.Println("Model pop-up:")
	for _, l := range lists.Models {
		fmt.Println("  " + line(l))
		if efforts, ok := lists.Efforts[l.Value]; ok && !l.Dim && !l.Other {
			fmt.Println("      Effort pop-up: " + lines(efforts))
		}
	}
	fmt.Println("  Effort pop-up for a name typed under other…: " + lines(lists.Other))
}

func line(l agentsview.PickerLine) string {
	s := l.Name
	if l.Detail != "" {
		s += "  [" + l.Detail + "]"
	}
	if l.Dim {
		s += "  (dim)"
	}
	if !l.Dim && l.Value != "" {
		s += "  passes " + l.Value
	}
	return s
}

func lines(ls []agentsview.PickerLine) string {
	var out []string
	for _, l := range ls {
		out = append(out, line(l))
	}
	return strings.Join(out, " | ")
}
