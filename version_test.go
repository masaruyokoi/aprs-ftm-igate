package main

import (
	"os"
	"strings"
	"testing"
)

func TestEmbeddedVersionMatchesFile(t *testing.T) {
	raw, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("failed to read VERSION file: %v", err)
	}
	want := strings.TrimSpace(string(raw))
	if want == "" {
		t.Fatal("VERSION file is empty")
	}

	got := getSoftwareVersion()
	if got != want {
		t.Errorf("getSoftwareVersion() = %q, want %q", got, want)
	}
	if softwareName != "aprs-ftm-igate" {
		t.Errorf("softwareName = %q, want %q", softwareName, "aprs-ftm-igate")
	}
}
