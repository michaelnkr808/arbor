package main

import "testing"

func TestChooseVersion(t *testing.T) {
	for _, c := range []struct{ ldflags, buildInfo, want string }{
		{"9.9.9", "v1.2.3", "9.9.9"},
		{"9.9.9", "", "9.9.9"},
		{"", "v1.2.3", "v1.2.3"},
		{"", "(devel)", "dev"},
		{"", "v0.0.0-20261204224644-d6541687511f+dirty", "dev"},
		{"", "v1.2.4-0.20261204224644-d6541687511f", "dev"},
		{"", "", "dev"},
		{"  ", "", "dev"},
	} {
		if got := chooseVersion(c.ldflags, c.buildInfo); got != c.want {
			t.Errorf("chooseVersion(%q, %q) = %q, want %q", c.ldflags, c.buildInfo, got, c.want)
		}
	}
}
