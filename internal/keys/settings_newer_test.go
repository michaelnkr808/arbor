package keys

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

const newerFile = `{
  "provider": "newprogram",
  "models": {"newprogram": "big-1", "claudecode": "opus"},
  "efforts": {"newprogram": "deep"},
  "vim": true,
  "new_number": 12345678901234567890.5000,
  "new_object": {"b": [1, null, "<x>"], "a": {"deep": true}},
  "new_null": null
}`

func fileKeys(t *testing.T, path string) map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func meaning(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("%q: %v", raw, err)
	}
	return v
}

func wantNewerKept(t *testing.T, path string) {
	t.Helper()
	var was map[string]json.RawMessage
	if err := json.Unmarshal([]byte(newerFile), &was); err != nil {
		t.Fatal(err)
	}
	now := fileKeys(t, path)
	for _, key := range []string{"new_number", "new_object", "new_null"} {
		if now[key] == nil {
			t.Errorf("%s is gone", key)
		} else if got, want := meaning(t, now[key]), meaning(t, was[key]); !reflect.DeepEqual(got, want) {
			t.Errorf("%s is %v, want %v", key, got, want)
		}
	}
	for key, want := range map[string]string{"models": "big-1", "efforts": "deep"} {
		var m map[string]string
		if err := json.Unmarshal(now[key], &m); err != nil || m["newprogram"] != want {
			t.Errorf("%s is %s, %v", key, now[key], err)
		}
	}
}

func TestEverySaveKeepsWhatANewerArborSaved(t *testing.T) {
	for name, save := range map[string]func(string) error{
		"one change": func(path string) error {
			_, err := UpdateSettings(path, DefaultSettings(), func(s *Settings) { s.Vim, s.Models[Codex] = false, "m" })
			return err
		},
		"the whole": func(path string) error {
			s, err := LoadSettings(path)
			if err != nil {
				return err
			}
			s.Vim, s.Models[Codex] = false, "m"
			return SaveSettings(path, s)
		},
	} {
		t.Run(name, func(t *testing.T) {
			path := writeFile(t, newerFile)
			for range 2 {
				if err := save(path); err != nil {
					t.Fatal(err)
				}
			}
			wantNewerKept(t, path)
			if got := string(fileKeys(t, path)["provider"]); got != `"newprogram"` {
				t.Errorf("provider %s", got)
			}
			s, err := LoadSettings(path)
			if err != nil || s.Vim || s.Provider != ClaudeCode || s.Model(ClaudeCode) != "opus" || s.Model(Codex) != "m" || len(s.Models) != 2 || len(s.Efforts) != 0 {
				t.Errorf("read back %+v, %v", s, err)
			}
		})
	}
}

func TestChoosingAProviderReplacesOneThisArborDoesNotKnow(t *testing.T) {
	for _, chosen := range []string{ClaudeCode, Codex} {
		path := writeFile(t, newerFile)
		s, err := UpdateSettings(path, DefaultSettings(), func(s *Settings) { s.Provider = chosen })
		if err != nil || s.Provider != chosen {
			t.Fatalf("%s: %s, %v", chosen, s.Provider, err)
		}
		if got := string(fileKeys(t, path)["provider"]); got != `"`+chosen+`"` {
			t.Errorf("chose %s, the file says %s", chosen, got)
		}
		wantNewerKept(t, path)
	}
}

func TestASettingWrittenInOtherCaseIsNotKeptBesideItsNewValue(t *testing.T) {
	path := writeFile(t, `{"VIM": true, "Editor": "vi", "queue_hard_ceiling": 95, "new_key": 1}`)
	if _, err := UpdateSettings(path, DefaultSettings(), func(s *Settings) { s.Vim, s.Editor, s.HardCeiling = false, "", 0 }); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(path)
	if err != nil || s.Vim || s.Editor != "" || s.HardStop() != DefaultHardCeiling {
		t.Errorf("vim %v, editor %q, hard stop %d, %v", s.Vim, s.Editor, s.HardStop(), err)
	}
	if string(fileKeys(t, path)["new_key"]) != "1" {
		t.Error("the unknown key is gone")
	}
}

func TestSavingOverADamagedFileIsRefused(t *testing.T) {
	path := writeFile(t, "{")
	if err := SaveSettings(path, DefaultSettings()); err == nil || !strings.Contains(err.Error(), "settings.json can't be read") {
		t.Errorf("error %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Errorf("the file is now %q", data)
	}
}
