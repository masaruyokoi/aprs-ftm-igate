package main

import (
	_ "embed"
	"strings"
)

const softwareName = "aprs-ftm-igate"

//go:embed VERSION
var embeddedVersion string

// softwareVer may optionally be set at build time via -ldflags "-X main.softwareVer=x.y.z".
// Otherwise, it defaults to the contents of the VERSION file.
var softwareVer string

func getSoftwareVersion() string {
	if v := strings.TrimSpace(softwareVer); v != "" {
		return v
	}
	return strings.TrimSpace(embeddedVersion)
}
