package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The word is "identity" now; "craft" (the old word) still works, in the
// command and in the flag, and both reach the same code.
func TestOldAndNewCommandWordsReachTheSameCode(t *testing.T) {
	for _, w := range []string{"identity", "craft"} {
		if reflect.ValueOf(requestCommand(w)).Pointer() != reflect.ValueOf(runCraft).Pointer() {
			t.Errorf("arbor %s does not reach runCraft", w)
		}
	}
	if reflect.ValueOf(requestCommand("specialist")).Pointer() != reflect.ValueOf(runSpecialist).Pointer() {
		t.Error("arbor specialist does not reach runSpecialist")
	}
}

func TestIdentityProposeAndCraftProposeDoTheSame(t *testing.T) {
	var outs []string
	for i, word := range []string{"identity", "craft"} {
		e := newReqEnv(t)
		e.files["/x/stats.md"] = []byte(newCraft)
		code, out, errs := e.run("%1", word, "propose", "--name", "Stats", "--file", "/x/stats.md")
		if code != 0 {
			t.Fatalf("arbor %s propose: exit %d: %s", word, code, errs)
		}
		reqs := e.requests()
		if len(reqs) != 1 || reqs[0].Kind != workspace.RequestCraft || reqs[0].Craft != "Stats" {
			t.Fatalf("arbor %s propose: requests %+v", word, reqs)
		}
		outs = append(outs, strings.ReplaceAll(out, reqs[0].ID, "ID"))
		if i == 0 && !strings.Contains(out, "new identity Stats") {
			t.Errorf("output does not say identity: %s", out)
		}
	}
	if outs[0] != outs[1] {
		t.Errorf("outputs differ:\n%s\n%s", outs[0], outs[1])
	}
}

func TestIdentityFlagAndCraftFlagDoTheSame(t *testing.T) {
	var outs []string
	for _, flag := range []string{"--identity", "--craft"} {
		e := newReqEnv(t)
		code, out, errs := e.run("%1", "specialist", "request", flag, "literature", "--why", "we need the related work")
		if code != 0 {
			t.Fatalf("%s: exit %d: %s", flag, code, errs)
		}
		reqs := e.requests()
		if len(reqs) != 1 || reqs[0].Kind != workspace.RequestSpecialist || reqs[0].Craft != "Literature" || reqs[0].Name != "web-literature" {
			t.Fatalf("%s: requests %+v", flag, reqs)
		}
		outs = append(outs, strings.ReplaceAll(out, reqs[0].ID, "ID"))
		if strings.Contains(strings.ToLower(out), "craft") {
			t.Errorf("%s: output says craft: %s", flag, out)
		}
	}
	if outs[0] != outs[1] {
		t.Errorf("outputs differ:\n%s\n%s", outs[0], outs[1])
	}
	// The same refusals, in the same words.
	for _, flag := range []string{"--identity", "--craft"} {
		e := newReqEnv(t)
		if code, _, errs := e.run("%1", "specialist", "request", flag, "Astrology", "--why", "x"); code == 0 || !strings.Contains(errs, "no identity is called") {
			t.Errorf("%s: unknown identity: %d %s", flag, code, errs)
		}
		if code, _, errs := e.run("%1", "specialist", "request", "--why", "x"); code != 2 || !strings.Contains(errs, "--identity NAME") {
			t.Errorf("no identity given: %d %s", code, errs)
		}
	}
}
