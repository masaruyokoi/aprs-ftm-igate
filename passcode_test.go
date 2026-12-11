package main

import "testing"

func TestGenerateAPRSPasscode(t *testing.T) {
	tests := []struct {
		callsign string
		want     string
	}{
		{callsign: "N0CALL", want: "13023"},
		{callsign: "N0CALL-10", want: "13023"},
		{callsign: "n0call-7", want: "13023"},
		{callsign: "  N0CALL-15  ", want: "13023"},
		{callsign: "W1AW", want: "25988"},
		{callsign: "W1AW-9", want: "25988"},
		// Odd-length callsign (5 chars): K1ABC
		// 0x73e2 ^ ('K'<<8|'1') ^ ('A'<<8|'B') ^ ('C'<<8) = 0x73e2 ^ 0x4b31 ^ 0x4142 ^ 0x4300 = 0x3a91 = 14993
		{callsign: "K1ABC", want: "14993"},
		{callsign: "k1abc-1", want: "14993"},
	}

	for _, tc := range tests {
		got, err := GenerateAPRSPasscode(tc.callsign)
		if err != nil {
			t.Errorf("GenerateAPRSPasscode(%q) unexpected error: %v", tc.callsign, err)
			continue
		}
		if got != tc.want {
			t.Errorf("GenerateAPRSPasscode(%q) = %q, want %q", tc.callsign, got, tc.want)
		}
	}
}

func TestGenerateAPRSPasscodeInvalid(t *testing.T) {
	invalid := []string{"", "   ", "-10", "N0 CALL", "N0/CALL"}
	for _, cs := range invalid {
		if got, err := GenerateAPRSPasscode(cs); err == nil {
			t.Errorf("GenerateAPRSPasscode(%q) = %q, want error", cs, got)
		}
	}
}

func TestLoadGateConfigAutoGeneratesPasscode(t *testing.T) {
	t.Setenv("APRS_CALLSIGN", "N0CALL-10")
	t.Setenv("APRS_PASSCODE", "")

	cfg, err := loadGateConfig()
	if err != nil {
		t.Fatalf("loadGateConfig failed: %v", err)
	}
	if cfg.Passcode != "13023" {
		t.Errorf("auto-generated passcode = %q, want %q", cfg.Passcode, "13023")
	}

	// Explicit APRS_PASSCODE should override auto-generation
	t.Setenv("APRS_PASSCODE", "-1")
	cfgExplicit, err := loadGateConfig()
	if err != nil {
		t.Fatalf("loadGateConfig explicit passcode failed: %v", err)
	}
	if cfgExplicit.Passcode != "-1" {
		t.Errorf("explicit passcode = %q, want %q", cfgExplicit.Passcode, "-1")
	}
}
