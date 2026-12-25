// Package ziglang reads Zig version information published on ziglang.org.
package ziglang

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"golang.org/x/mod/semver"
)

const ZigLangVerionsURL = "https://ziglang.org/download/index.json"

var client = &http.Client{Timeout: 30 * time.Second}

// GetLatestMasteVersion for those who want to know the latest version of Zig
func GetLatestMasteVersion() (string, error) {
	resp, err := client.Get(ZigLangVerionsURL)
	if err != nil {
		return "", fmt.Errorf("fetch versions: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch %s: unexpected status %s", ZigLangVerionsURL, resp.Status)
	}
	return decodeMasterVersion(resp.Body)
}

// decodeMasterVersion reads only master.version, so upstream changes to other fields can't break it.
func decodeMasterVersion(r io.Reader) (string, error) {
	var index struct {
		Master struct {
			Version string `json:"version"`
		} `json:"master"`
	}
	if err := json.NewDecoder(r).Decode(&index); err != nil {
		return "", fmt.Errorf("decode versions: %w", err)
	}
	if !semver.IsValid("v" + index.Master.Version) {
		return "", fmt.Errorf("invalid master version %q", index.Master.Version)
	}
	return index.Master.Version, nil
}

// IsNewer reports whether version a is newer than b. An empty b is older than any version.
func IsNewer(a, b string) bool {
	return semver.Compare("v"+a, "v"+b) > 0
}
