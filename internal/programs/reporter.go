package programs

import _ "embed"

//go:embed reporters/opencode.js
var openCodeReporter string

const OwnEventsEnv = "ARBOR_OWN_EVENTS"

type Reporter struct {
	SettingsKey string
	File        string
	Text        string
}

var reporters = map[string]Reporter{
	IDOpenCode: {SettingsKey: "plugins", File: "index.js", Text: openCodeReporter},
}

func (r Reporter) Set() bool { return r != Reporter{} }

func (k Kind) Reporter() Reporter {
	if !k.Known() {
		return Reporter{}
	}
	return reporters[k.ID]
}
