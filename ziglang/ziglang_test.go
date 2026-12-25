package ziglang

import (
	"strings"
	"testing"
)

func TestDecodeMasterVersion(t *testing.T) {
	const version = "0.18.0-dev.2015+515fccac4"
	tests := []struct {
		name, json, want string
	}{
		{"ignores fields the bot does not use", `{"master":{"version":"` + version + `","buildDocs":"u","x86_64-linux":{"size":1}},"0.1.0":{"notes":{}},"0.2.0":"alias"}`, version},
		{"empty master", `{"master":{}}`, ""},
		{"null master", `{"master":null}`, ""},
		{"no master", `{"0.1.0":{}}`, ""},
		{"not a version", `{"master":{"version":"soon"}}`, ""},
		{"not json", `<html>`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeMasterVersion(strings.NewReader(tt.json))
			if got != tt.want || (err == nil) != (tt.want != "") {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}
