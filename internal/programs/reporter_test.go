package programs

import (
	"regexp"
	"testing"
)

func TestOnlyAProgramWithAReporterReportsItsOwnEvents(t *testing.T) {
	has := map[string]bool{IDOpenCode: true}
	for _, k := range All() {
		if r := k.Reporter(); r.Set() != has[k.ID] || r.Set() && (r.SettingsKey == "" || r.File == "" || r.Text == "") {
			t.Errorf("%s: set %v, key %q, file %q", k.Name, r.Set(), r.SettingsKey, r.File)
		}
	}
	if (Kind{}).Reporter().Set() {
		t.Error("an unknown program has a reporter")
	}
}

func TestAReporterReadsOnlyIDsFromAnEvent(t *testing.T) {
	read := regexp.MustCompile(`\bd\.([A-Za-z.]+)`)
	allowed := map[string]bool{"sessionID": true, "parentID": true, "id": true, "requestID": true, "form.sessionID": true, "form.id": true, "shell.id": true}
	for _, k := range All() {
		for _, m := range read.FindAllStringSubmatch(k.Reporter().Text, -1) {
			if !allowed[m[1]] {
				t.Errorf("%s: its reporter reads %q from an event", k.Name, m[1])
			}
		}
	}
}
