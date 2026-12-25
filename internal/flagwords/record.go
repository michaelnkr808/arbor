package flagwords

import "encoding/json"

func KeepIn(record json.RawMessage, flags, lost string) json.RawMessage {
	var fields map[string]json.RawMessage
	if len(record) == 0 || json.Unmarshal(record, &fields) != nil {
		return record
	}
	var text, was string
	if json.Unmarshal(fields[flags], &text) != nil {
		return record
	}
	kept, dropped := Keep(text)
	if dropped == "" {
		return record
	}
	_ = json.Unmarshal(fields[lost], &was)
	fields[flags], _ = json.Marshal(kept)
	fields[lost], _ = json.Marshal(Lost(was, dropped))
	clean, err := json.Marshal(fields)
	if err != nil {
		return nil
	}
	return clean
}
