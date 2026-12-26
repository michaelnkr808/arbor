package tmuxdesk

import (
	"encoding/base64"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

func TestParsePaneOwnersKeepsNoPartOfTheAnswer(t *testing.T) {
	flags := base64.RawURLEncoding.EncodeToString([]byte("work\x00--verbose"))
	asked := base64.RawURLEncoding.EncodeToString([]byte("work\x00work"))
	answer := strings.Join([]string{
		"100 1764000000 140x50", "work", "%5", "/folder", "p1", flags, "%5:" + MCPNone + ":p1", "%5:1", asked,
	}, "\t") + "\n"
	start := uintptr(unsafe.Pointer(unsafe.StringData(answer)))
	owner := parsePaneOwners(answer)[100]
	var check func(name string, v reflect.Value)
	check = func(name string, v reflect.Value) {
		if v.Kind() == reflect.Struct {
			for i := range v.NumField() {
				check(name+"."+v.Type().Field(i).Name, v.Field(i))
			}
		}
		if v.Kind() != reflect.String {
			return
		}
		text := v.String()
		if text == "" {
			t.Errorf("%s is empty, so it is not checked", name)
			return
		}
		if at := uintptr(unsafe.Pointer(unsafe.StringData(text))); at >= start && at < start+uintptr(len(answer)) {
			t.Errorf("%s = %q is a piece of the whole answer", name, text)
		}
	}
	check("PaneOwner", reflect.ValueOf(owner))
	runtime.KeepAlive(answer)
}
