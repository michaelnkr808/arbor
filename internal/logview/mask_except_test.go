package logview

import "testing"

func TestMaskSecretsExceptLetsTheGivenIDThrough(t *testing.T) {
	id := "0a4b2298-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	other := "5d6e7f80-9a1b-4c2d-8e3f-4a5b6c7d8e9f"
	got := MaskSecretsExcept("conv "+id+" key "+other, id)
	if want := "conv " + id + " key [hidden]"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := MaskSecretsExcept("HEROKU_API_KEY="+other, id, ""); got != "HEROKU_API_KEY=[hidden]" {
		t.Errorf("another id shown: %q", got)
	}
}

func TestMaskSecretsStillHidesAnyUUIDShape(t *testing.T) {
	id := "0a4b2298-1c3d-4e5f-8a9b-0c1d2e3f4a5b"
	if got := MaskSecrets(id); got != "[hidden]" {
		t.Errorf("MaskSecrets(%q) = %q", id, got)
	}
}
