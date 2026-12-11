package main

import (
	"fmt"
	"strconv"
	"strings"
)

// GenerateAPRSPasscode computes the standard APRS-IS passcode for a given callsign.
// Any SSID suffix (e.g. "-10") is stripped and the base callsign is uppercased before hashing.
func GenerateAPRSPasscode(callsign string) (string, error) {
	base := strings.TrimSpace(callsign)
	if dash := strings.IndexByte(base, '-'); dash >= 0 {
		base = base[:dash]
	}
	base = strings.ToUpper(base)

	if base == "" {
		return "", fmt.Errorf("invalid callsign %q: base callsign is empty", callsign)
	}
	for i := 0; i < len(base); i++ {
		c := base[i]
		if !((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return "", fmt.Errorf("invalid callsign %q: base callsign must be ASCII alphanumeric", callsign)
		}
	}

	hash := uint16(0x73e2)
	for i := 0; i < len(base); i += 2 {
		hash ^= uint16(base[i]) << 8
		if i+1 < len(base) {
			hash ^= uint16(base[i+1])
		}
	}
	hash &= 0x7fff

	return strconv.Itoa(int(hash)), nil
}
