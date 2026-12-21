package tmuxdesk

import (
	"strings"
	"testing"
)

func TestTheAskedNameOptionRoundTripsAndIsReadFromThePaneList(t *testing.T) {
	v := EncodeAskedOption("arb-97-2", "arb-97")
	if v == "" || strings.ContainsAny(v, "\t \n;") {
		t.Fatalf("option value %q", v)
	}
	if got := DecodeAskedOption(v, "arb-97-2"); got != "arb-97" {
		t.Errorf("decoded %q, want arb-97", got)
	}
	if DecodeAskedOption(v, "other") != "" {
		t.Error("a value written for another session was believed")
	}
	if DecodeAskedOption("arb-97", "arb-97-2") != "" || DecodeAskedOption("!!", "arb-97-2") != "" || EncodeAskedOption("x", "") != "" {
		t.Error("a value set by hand or an empty name was believed")
	}
	if DecodeAskedOption(EncodeAskedOption("web", "api"), "web") != "" {
		t.Error("an asked name the session is no clash of was believed")
	}
	if got := DecodeAskedOption(EncodeAskedOption("arb-97", "arb-97"), "arb-97"); got != "arb-97" {
		t.Errorf("a session under its asked name: %q", got)
	}
	got := parsePaneOwners("44\tarb-97-2\t%7\t/x\tp1\t\t\t" + v + "\n46\told\t%9\t/z\tp3\t\t\n")
	if got[44].Asked != "arb-97" || got[44].Session != "arb-97-2" || got[44].PaneID != "%7" || got[44].Project != "p1" {
		t.Errorf("with the asked name: %+v", got[44])
	}
	if got[46].Asked != "" || got[46].Session != "old" || got[46].Project != "p3" {
		t.Errorf("without it: %+v", got[46])
	}
	if !strings.HasSuffix(paneOwnerFormat, "#{"+AskedOption+"}") {
		t.Errorf("the pane list does not ask for the option: %q", paneOwnerFormat)
	}
}

func TestThePlainNameOfASessionFollowsItsAskedName(t *testing.T) {
	for _, c := range []struct{ session, asked, want string }{
		{"arb-97", "arb-97", "arb-97"},
		{"arb-97-2", "arb-97", "arb-97"},
		{"arb-2", "arb", "arb"},
		{"arb-97", "", "arb"},
		{"web-2", "", "web"},
	} {
		if got := PlainNameAsked(c.session, c.asked); got != c.want {
			t.Errorf("PlainNameAsked(%q, %q) = %q, want %q", c.session, c.asked, got, c.want)
		}
	}
}
