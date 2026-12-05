package keys

import (
	"path/filepath"
	"testing"
)

// default_permissions is a deliberate setting: only the exact word "skip"
// makes new agents skip permission prompts; nothing else, and no missing line,
// ever does.
func TestDefaultPermissionsIsSkipOnlyWhenTheFileSaysExactlySkip(t *testing.T) {
	if DefaultSettings().SkipByDefault() {
		t.Error("the defaults skip permissions")
	}
	for _, text := range []string{`{"provider":"anthropic"}`, `{"provider":"anthropic","default_permissions":"ask"}`, `{"provider":"anthropic","default_permissions":"Skip"}`, `{"provider":"anthropic","default_permissions":"yes"}`} {
		s, err := LoadSettings(writeFile(t, text))
		if err != nil || s.SkipByDefault() {
			t.Errorf("%s: skip by default = %v, err %v", text, s.SkipByDefault(), err)
		}
	}
	s, err := LoadSettings(writeFile(t, `{"provider":"anthropic","default_permissions":"skip"}`))
	if err != nil || !s.SkipByDefault() {
		t.Errorf("default_permissions=skip: %v %v", s.SkipByDefault(), err)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := SaveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	if back, err := LoadSettings(path); err != nil || !back.SkipByDefault() {
		t.Errorf("after save and load: %v %v", back.SkipByDefault(), err)
	}
}
