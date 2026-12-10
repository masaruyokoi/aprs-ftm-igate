package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DirewolfCSVHeader defines the 22-column Direwolf CSV log header.
var DirewolfCSVHeader = []string{
	"chan",
	"utime",
	"isotime",
	"source",
	"heard",
	"level",
	"error",
	"dti",
	"name",
	"symbol",
	"latitude",
	"longitude",
	"speed",
	"course",
	"altitude",
	"frequency",
	"offset",
	"tone",
	"system",
	"status",
	"telemetry",
	"comment",
}

// APRSLogRecord represents a single parsed packet row matching Direwolf's CSV log format.
type APRSLogRecord struct {
	Chan      int
	Time      time.Time
	Source    string
	Heard     string
	Level     string
	Error     int
	DTI       string
	Name      string
	Symbol    string
	Latitude  *float64
	Longitude *float64
	Speed     *float64 // knots
	Course    *float64 // degrees
	Altitude  *float64 // meters MSL
	Frequency string   // MHz
	Offset    string   // kHz
	Tone      string   // CTCSS Hz or DCS (e.g. D023)
	System    string
	Status    string
	Telemetry string
	Comment   string
}

// ToCSVRow converts the record into a slice of strings ordered to match DirewolfCSVHeader.
func (r APRSLogRecord) ToCSVRow() []string {
	utc := r.Time.UTC()
	return []string{
		strconv.Itoa(r.Chan),
		strconv.FormatInt(utc.Unix(), 10),
		utc.Format("2006-01-02T15:04:05Z"),
		r.Source,
		r.Heard,
		r.Level,
		strconv.Itoa(r.Error),
		r.DTI,
		r.Name,
		r.Symbol,
		formatOptFloat(r.Latitude, 6),
		formatOptFloat(r.Longitude, 6),
		formatOptFloat(r.Speed, 1),
		formatOptFloat(r.Course, 0),
		formatOptFloat(r.Altitude, 1),
		r.Frequency,
		r.Offset,
		r.Tone,
		r.System,
		r.Status,
		r.Telemetry,
		r.Comment,
	}
}

func formatOptFloat(v *float64, prec int) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', prec, 64)
}

func floatPtr(v float64) *float64 {
	return &v
}

// ParseTNC2ToRecord parses a TNC2-formatted APRS frame into a Direwolf-compatible APRSLogRecord.
func ParseTNC2ToRecord(tnc2Frame string, receivedAt time.Time, channel int) APRSLogRecord {
	rec := APRSLogRecord{
		Chan:  channel,
		Time:  receivedAt,
		Error: 0,
	}

	colonIdx := strings.IndexByte(tnc2Frame, ':')
	if colonIdx < 0 {
		rec.Comment = strings.TrimSpace(tnc2Frame)
		return rec
	}

	header := tnc2Frame[:colonIdx]
	info := strings.TrimRight(tnc2Frame[colonIdx+1:], "\r\n")

	// Parse header: SRC>DEST,PATH1,PATH2...
	gtIdx := strings.IndexByte(header, '>')
	var dest string
	var pathParts []string
	if gtIdx >= 0 {
		rec.Source = header[:gtIdx]
		rest := header[gtIdx+1:]
		tokens := strings.Split(rest, ",")
		if len(tokens) > 0 {
			dest = tokens[0]
			if len(tokens) > 1 {
				pathParts = tokens[1:]
			}
		}
	} else {
		rec.Source = header
	}

	rec.Heard = determineHeardStation(rec.Source, pathParts)
	rec.Name = rec.Source

	if info == "" {
		return rec
	}

	dti := info[0]
	rec.DTI = string(dti)
	body := info[1:]

	switch dti {
	case '!', '=':
		parsePositionPayload(body, &rec)
	case '/', '@':
		// 7-character timestamp precedes position
		if len(body) >= 7 {
			parsePositionPayload(body[7:], &rec)
		} else {
			rec.Comment = body
		}
	case ';':
		// Object: 9-char name, '*' or '_', 7-char timestamp, then position
		if len(body) >= 17 {
			rec.Name = strings.TrimRight(body[:9], " ")
			// body[9] is '*' (live) or '_' (killed), body[10:17] is timestamp
			parsePositionPayload(body[17:], &rec)
		} else {
			rec.Comment = body
		}
	case ')':
		// Item: 3..9 char name terminated by '!' (live) or '_' (killed), then position
		sepIdx := strings.IndexAny(body, "!_")
		if sepIdx >= 3 && sepIdx <= 9 && sepIdx+1 <= len(body) {
			rec.Name = strings.TrimRight(body[:sepIdx], " ")
			parsePositionPayload(body[sepIdx+1:], &rec)
		} else {
			rec.Comment = body
		}
	case '`', '\'':
		// Mic-E encoded position
		parseMicE(dest, info, &rec)
	case '>':
		// Status report (optional 7-char DDHHMMz timestamp)
		statusText := body
		if len(body) >= 7 && (body[6] == 'z' || body[6] == 'h' || body[6] == '/') && isDigits(body[:6]) {
			statusText = body[7:]
		}
		rec.Status = strings.TrimSpace(statusText)
		rec.Comment = rec.Status
	case 'T':
		// Telemetry report: T#sss,aaa,bbb,ccc,ddd,eee,bbbbbbbb
		if strings.HasPrefix(body, "#") {
			rec.Telemetry = parseTelemetryPacket(body[1:])
		}
		rec.Comment = body
	default:
		rec.Comment = body
	}

	// Identify system from tocall if not already determined (e.g. by Mic-E)
	if rec.System == "" && dest != "" && dti != '`' && dti != '\'' {
		rec.System = identifyTocallSystem(dest)
	}

	// Extract frequency, offset, and tone from comment (and object name if applicable)
	extractFreqOffsetTone(&rec)

	// Extract base-91 telemetry embedded in comment if not already populated
	if rec.Telemetry == "" && rec.Comment != "" {
		if tel := extractBase91Telemetry(rec.Comment); tel != "" {
			rec.Telemetry = tel
		}
	}

	return rec
}

// determineHeardStation returns the last digipeater marked with '*' in the path,
// or the source callsign if the packet was heard directly.
func determineHeardStation(source string, path []string) string {
	heard := source
	for _, hop := range path {
		if strings.HasSuffix(hop, "*") {
			cleaned := strings.TrimSuffix(hop, "*")
			if cleaned != "" {
				heard = cleaned
			}
		}
	}
	return heard
}

// parsePositionPayload parses either uncompressed or compressed APRS position data.
func parsePositionPayload(data string, rec *APRSLogRecord) {
	if len(data) == 0 {
		return
	}

	// Uncompressed position starts with 2 digits (latitude degrees)
	if len(data) >= 19 && isUncompressedPos(data[:19]) {
		lat, okLat := parseUncompressedLat(data[0:8])
		symTable := data[8]
		lon, okLon := parseUncompressedLon(data[9:18])
		symCode := data[18]

		if okLat && okLon {
			rec.Latitude = floatPtr(lat)
			rec.Longitude = floatPtr(lon)
		}
		rec.Symbol = string([]byte{symTable, symCode})

		rest := data[19:]
		// Parse optional course/speed extension (CCC/SSS) unless weather symbol '_'
		if symCode != '_' && len(rest) >= 7 && rest[3] == '/' && isDigits(rest[0:3]) && isDigits(rest[4:7]) {
			crs, errC := strconv.Atoi(rest[0:3])
			spd, errS := strconv.Atoi(rest[4:7])
			if errC == nil && errS == nil && crs <= 360 {
				if crs > 0 {
					rec.Course = floatPtr(float64(crs))
				}
				rec.Speed = floatPtr(float64(spd))
				rest = rest[7:]
			}
		}

		// Extract altitude (/A=dddddd in feet -> meters)
		if alt, ok := extractCommentAltitude(rest); ok {
			rec.Altitude = floatPtr(alt)
		}

		rec.Comment = strings.TrimSpace(rest)
		return
	}

	// Compressed position: 13 bytes (symTable + 4 lat + 4 lon + symCode + c + s + T)
	if len(data) >= 13 && isCompressedPos(data[:13]) {
		symTable := data[0]
		y, okY := decodeBase91(data[1:5])
		x, okX := decodeBase91(data[5:9])
		symCode := data[9]
		cByte := data[10]
		sByte := data[11]
		tByte := data[12]

		if okY && okX {
			lat := 90.0 - float64(y)/380926.0
			lon := -180.0 + float64(x)/190463.0
			if lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 {
				rec.Latitude = floatPtr(lat)
				rec.Longitude = floatPtr(lon)
			}
		}

		// Compressed symbol table maps 'a'-'j' to '0'-'9'
		if symTable >= 'a' && symTable <= 'j' {
			symTable = '0' + (symTable - 'a')
		}
		rec.Symbol = string([]byte{symTable, symCode})

		if cByte != ' ' && cByte >= 33 && cByte <= 124 && sByte >= 33 && sByte <= 124 && tByte >= 33 && tByte <= 124 {
			tVal := int(tByte) - 33
			cVal := int(cByte) - 33
			sVal := int(sByte) - 33
			if (tVal & 0x18) == 0x10 {
				// Altitude in feet = 1.002^(c*91 + s), convert to meters
				exp := float64(cVal*91 + sVal)
				altFeet := math.Pow(1.002, exp)
				rec.Altitude = floatPtr(altFeet * 0.3048)
			} else if cVal >= 0 && cVal <= 89 {
				crs := float64(cVal * 4)
				if crs == 0 {
					crs = 360
				}
				spd := math.Pow(1.08, float64(sVal)) - 1.0
				rec.Course = floatPtr(crs)
				rec.Speed = floatPtr(spd)
			}
		}

		rest := data[13:]
		if rec.Altitude == nil {
			if alt, ok := extractCommentAltitude(rest); ok {
				rec.Altitude = floatPtr(alt)
			}
		}
		rec.Comment = strings.TrimSpace(rest)
		return
	}

	rec.Comment = strings.TrimSpace(data)
}

func isUncompressedPos(s string) bool {
	if len(s) < 19 {
		return false
	}
	if s[4] != '.' || s[14] != '.' {
		return false
	}
	latH := s[7]
	lonH := s[17]
	if (latH != 'N' && latH != 'S' && latH != 'n' && latH != 's') ||
		(lonH != 'E' && lonH != 'W' && lonH != 'e' && lonH != 'w') {
		return false
	}
	return isDigitOrSpace(s[0]) && isDigitOrSpace(s[1]) &&
		isDigitOrSpace(s[2]) && isDigitOrSpace(s[3]) &&
		isDigitOrSpace(s[5]) && isDigitOrSpace(s[6]) &&
		isDigitOrSpace(s[9]) && isDigitOrSpace(s[10]) && isDigitOrSpace(s[11]) &&
		isDigitOrSpace(s[12]) && isDigitOrSpace(s[13]) &&
		isDigitOrSpace(s[15]) && isDigitOrSpace(s[16])
}

func parseUncompressedLat(s string) (float64, bool) {
	if len(s) != 8 {
		return 0, false
	}
	degStr := strings.ReplaceAll(s[0:2], " ", "0")
	minStr := strings.ReplaceAll(s[2:7], " ", "0")
	deg, errD := strconv.Atoi(degStr)
	min, errM := strconv.ParseFloat(minStr, 64)
	if errD != nil || errM != nil || deg > 90 || min >= 60 {
		return 0, false
	}
	lat := float64(deg) + min/60.0
	if s[7] == 'S' || s[7] == 's' {
		lat = -lat
	}
	return lat, true
}

func parseUncompressedLon(s string) (float64, bool) {
	if len(s) != 9 {
		return 0, false
	}
	degStr := strings.ReplaceAll(s[0:3], " ", "0")
	minStr := strings.ReplaceAll(s[3:8], " ", "0")
	deg, errD := strconv.Atoi(degStr)
	min, errM := strconv.ParseFloat(minStr, 64)
	if errD != nil || errM != nil || deg > 180 || min >= 60 {
		return 0, false
	}
	lon := float64(deg) + min/60.0
	if s[8] == 'W' || s[8] == 'w' {
		lon = -lon
	}
	return lon, true
}

func isCompressedPos(s string) bool {
	if len(s) < 13 {
		return false
	}
	symTable := s[0]
	validTable := symTable == '/' || symTable == '\\' ||
		(symTable >= 'a' && symTable <= 'j') ||
		(symTable >= 'A' && symTable <= 'Z') ||
		(symTable >= '0' && symTable <= '9')
	if !validTable {
		return false
	}
	for i := 1; i <= 8; i++ {
		if s[i] < 33 || s[i] > 123 {
			return false
		}
	}
	return true
}

func decodeBase91(s string) (int, bool) {
	val := 0
	for i := 0; i < len(s); i++ {
		if s[i] < 33 || s[i] > 123 {
			return 0, false
		}
		val = val*91 + int(s[i]-33)
	}
	return val, true
}

var commentAltRegex = regexp.MustCompile(`/A=(-?\d{5,6})`)

func extractCommentAltitude(comment string) (float64, bool) {
	m := commentAltRegex.FindStringSubmatch(comment)
	if len(m) != 2 {
		return 0, false
	}
	feet, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	return float64(feet) * 0.3048, true
}

// Mic-E message status tables per APRS 1.01 specification.
var micEStdMessages = [8]string{
	"Emergency",
	"Priority",
	"Special",
	"Committed",
	"Returning",
	"In Service",
	"En Route",
	"Off Duty",
}

var micECustomMessages = [8]string{
	"Emergency",
	"Custom-6",
	"Custom-5",
	"Custom-4",
	"Custom-3",
	"Custom-2",
	"Custom-1",
	"Custom-0",
}

// parseMicE decodes Mic-E destination and information fields per APRS 1.01.
func parseMicE(dest, info string, rec *APRSLogRecord) {
	// Strip optional SSID from destination
	if dash := strings.IndexByte(dest, '-'); dash >= 0 {
		dest = dest[:dash]
	}
	if len(dest) < 6 || len(info) < 9 {
		if len(info) > 1 {
			rec.Comment = strings.TrimSpace(info[1:])
		}
		return
	}

	var latDigits [6]byte
	var msgBits [3]int
	isCustom := false
	isStd := false
	north := false
	lonOffset := 0
	west := false

	for i := 0; i < 6; i++ {
		ch := dest[i]
		var digit byte
		var bit int
		switch {
		case ch >= '0' && ch <= '9':
			digit = ch
			bit = 0
		case ch >= 'A' && ch <= 'J':
			digit = '0' + (ch - 'A')
			bit = 1
			if i < 3 {
				isCustom = true
			}
		case ch == 'K':
			digit = '0'
			bit = 1
			if i < 3 {
				isCustom = true
			}
		case ch == 'L':
			digit = '0'
			bit = 0
		case ch >= 'P' && ch <= 'Y':
			digit = '0' + (ch - 'P')
			bit = 1
			if i < 3 {
				isStd = true
			}
		case ch == 'Z':
			digit = '0'
			bit = 1
			if i < 3 {
				isStd = true
			}
		default:
			rec.Comment = strings.TrimSpace(info[1:])
			return
		}
		latDigits[i] = digit
		switch i {
		case 0, 1, 2:
			msgBits[i] = bit
		case 3:
			north = bit == 1
		case 4:
			if bit == 1 {
				lonOffset = 100
			}
		case 5:
			west = bit == 1
		}
	}

	latDeg, _ := strconv.Atoi(string(latDigits[0:2]))
	latMin, _ := strconv.Atoi(string(latDigits[2:4]))
	latHun, _ := strconv.Atoi(string(latDigits[4:6]))
	lat := float64(latDeg) + (float64(latMin)+float64(latHun)/100.0)/60.0
	if !north {
		lat = -lat
	}

	// Mic-E message status
	msgIdx := (msgBits[0] << 2) | (msgBits[1] << 1) | msgBits[2]
	if isCustom && !isStd {
		rec.Status = micECustomMessages[msgIdx]
	} else {
		rec.Status = micEStdMessages[msgIdx]
	}

	// Longitude from info[1..3]
	lonDeg := int(info[1]) - 28 + lonOffset
	if lonDeg >= 180 && lonDeg <= 189 {
		lonDeg -= 80
	} else if lonDeg >= 190 && lonDeg <= 199 {
		lonDeg -= 190
	}

	lonMin := int(info[2]) - 28
	if lonMin >= 60 {
		lonMin -= 60
	}

	lonHun := int(info[3]) - 28
	if lonDeg >= 0 && lonDeg <= 180 && lonMin >= 0 && lonMin < 60 && lonHun >= 0 && lonHun < 100 {
		lon := float64(lonDeg) + (float64(lonMin)+float64(lonHun)/100.0)/60.0
		if west {
			lon = -lon
		}
		rec.Latitude = floatPtr(lat)
		rec.Longitude = floatPtr(lon)
	}

	// Speed and course from info[4..6]
	sp := int(info[4]) - 28
	dc := int(info[5]) - 28
	se := int(info[6]) - 28
	if sp >= 0 && dc >= 0 && se >= 0 {
		speed := sp*10 + dc/10
		course := (dc%10)*100 + se
		if speed >= 800 {
			speed -= 800
		}
		if course >= 400 {
			course -= 400
		}
		if speed >= 0 {
			rec.Speed = floatPtr(float64(speed))
		}
		if course > 0 && course <= 360 {
			rec.Course = floatPtr(float64(course))
		}
	}

	// Symbol: info[7] is symbol code, info[8] is symbol table
	rec.Symbol = string([]byte{info[8], info[7]})

	// Comment & optional Mic-E altitude + radio type identifier
	comment := info[9:]
	rec.System, comment = identifyMicESystem(comment)

	// Mic-E base-91 altitude: 3 base-91 chars followed by '}' at start of remaining comment
	if len(comment) >= 4 && comment[3] == '}' {
		if rawAlt, ok := decodeBase91(comment[:3]); ok {
			altMeters := float64(rawAlt - 10000)
			rec.Altitude = floatPtr(altMeters)
			comment = comment[4:]
		}
	} else if alt, ok := extractCommentAltitude(comment); ok {
		rec.Altitude = floatPtr(alt)
	}

	rec.Comment = strings.TrimSpace(comment)
}

// identifyMicESystem checks Mic-E status text prefix/suffix markers for common transceivers
// (including Yaesu FTM-series and Kenwood radios) and strips known prefix markers.
func identifyMicESystem(comment string) (string, string) {
	if len(comment) == 0 {
		return "", comment
	}

	// Check 2-char Yaesu suffixes (e.g. `_#` for FTM-300D, `_$` for FTM-400D)
	yaesuSuffixes := map[string]string{
		"_ ": "Yaesu VX-8",
		"_\"": "Yaesu FTM-350",
		"_#": "Yaesu VX-8G",
		"_$": "Yaesu FT1D",
		"_%": "Yaesu FTM-400D",
		"_)": "Yaesu FTM-100D",
		"_(": "Yaesu FT2D",
		"_0": "Yaesu FT3D",
		"_1": "Yaesu FTM-300D",
		"_2": "Yaesu FTM-200D",
		"_3": "Yaesu FT5D",
		"_4": "Yaesu FTM-500D",
	}

	trimmed := strings.TrimRight(comment, " ")
	if len(trimmed) >= 2 {
		suf := trimmed[len(trimmed)-2:]
		if model, ok := yaesuSuffixes[suf]; ok {
			body := trimmed[:len(trimmed)-2]
			if len(body) > 0 && (body[0] == '`' || body[0] == '\'') {
				body = body[1:]
			}
			return model, body
		}
	}

	switch comment[0] {
	case '>':
		if strings.HasSuffix(trimmed, "=") {
			return "Kenwood TH-D72", comment[1 : len(trimmed)-1]
		}
		if strings.HasSuffix(trimmed, "^") {
			return "Kenwood TH-D74", comment[1 : len(trimmed)-1]
		}
		return "Kenwood TH-D7A", comment[1:]
	case ']':
		if strings.HasSuffix(trimmed, "=") {
			return "Kenwood TM-D710", comment[1 : len(trimmed)-1]
		}
		return "Kenwood TM-D700", comment[1:]
	case '`':
		return "Yaesu", comment[1:]
	case '\'':
		return "Byonics", comment[1:]
	}

	return "", comment
}

// identifyTocallSystem maps common APRS destination tocalls to system names.
func identifyTocallSystem(dest string) string {
	if dash := strings.IndexByte(dest, '-'); dash >= 0 {
		dest = dest[:dash]
	}
	prefixes := []struct {
		prefix string
		name   string
	}{
		{"APDW", "DireWolf"},
		{"APY300", "Yaesu FTM-300D"},
		{"APY400", "Yaesu FTM-400D"},
		{"APY200", "Yaesu FTM-200D"},
		{"APY100", "Yaesu FTM-100D"},
		{"APY500", "Yaesu FTM-500D"},
		{"APY05D", "Yaesu FT5D"},
		{"APY03D", "Yaesu FT3D"},
		{"APY02D", "Yaesu FT2D"},
		{"APY01D", "Yaesu FT1D"},
		{"APRX", "aprx"},
		{"APWW", "APRSISCE/32"},
		{"APDR", "APRSdroid"},
		{"APX", "Xastir"},
		{"APU", "UI-View"},
		{"APK", "Kenwood"},
		{"APIC", "Icom"},
		{"APMI", "Microsat"},
		{"APOT", "OpenTracker"},
		{"APTT", "TinyTrak"},
	}
	for _, p := range prefixes {
		if strings.HasPrefix(dest, p.prefix) {
			return p.name
		}
	}
	return ""
}

// Standard EIA CTCSS tones (integer part -> exact standard frequency in Hz).
var ctcssLookup = map[int]string{
	67: "67.0", 69: "69.3", 71: "71.9", 74: "74.4", 77: "77.0", 79: "79.7",
	82: "82.5", 85: "85.4", 88: "88.5", 91: "91.5", 94: "94.8", 97: "97.4",
	100: "100.0", 103: "103.5", 107: "107.2", 110: "110.9", 114: "114.8",
	118: "118.8", 123: "123.0", 127: "127.3", 131: "131.8", 136: "136.5",
	141: "141.3", 146: "146.2", 151: "151.4", 156: "156.7", 159: "159.8",
	162: "162.2", 165: "165.5", 167: "167.9", 171: "171.3", 173: "173.8",
	177: "177.3", 179: "179.9", 183: "183.5", 186: "186.2", 189: "189.9",
	192: "192.8", 196: "196.6", 199: "199.5", 203: "203.5", 206: "206.5",
	210: "210.7", 218: "218.1", 225: "225.7", 229: "229.1", 233: "233.6",
	241: "241.8", 250: "250.3", 254: "254.1",
}

var (
	freqMHzRegex    = regexp.MustCompile(`(?i)\b(\d{2,4}\.\d{3,4})\s*MHz\b`)
	objFreqRegex    = regexp.MustCompile(`^(\d{2,4}\.\d{3,4})([+-]?)$`)
	aprsToneRegex   = regexp.MustCompile(`\b[TtCc](\d{3}(?:\.\d)?)\b`)
	aprsDCSRegex    = regexp.MustCompile(`\b[Dd]([0-7]{3})\b`)
	plToneRegex     = regexp.MustCompile(`(?i)\b(?:PL|CTCSS|TSQ|TONE)\s*(\d{2,3}(?:\.\d)?)(?:\s*Hz)?\b`)
	aprsOffset10kHz = regexp.MustCompile(`(?:^|\s)([+-])(\d{3})(?:\s|$)`)
	offsetMHzRegex  = regexp.MustCompile(`(?:^|\s)([+-]\d+\.\d{1,3})\s*(?:MHz)?(?:\s|$)`)
	offsetKHzRegex  = regexp.MustCompile(`(?i)(?:^|\s)([+-]\d{2,5})\s*kHz\b`)
)

// extractFreqOffsetTone extracts voice frequency (MHz), repeater offset (kHz), and
// CTCSS/DCS tone from the APRS comment or frequency-formatted Object/Item name.
func extractFreqOffsetTone(rec *APRSLogRecord) {
	text := rec.Comment
	var freqVal float64
	hasFreq := false

	// Check frequency in comment (e.g. "145.000MHz", "439.120MHz")
	if m := freqMHzRegex.FindStringSubmatch(text); len(m) == 2 {
		if f, err := strconv.ParseFloat(m[1], 64); err == nil && f > 0 {
			freqVal = f
			hasFreq = true
			rec.Frequency = formatFrequency(m[1])
		}
	}

	// Fallback: Object/Item name formatted as frequency (e.g. "146.940-" or "439.120")
	if !hasFreq && rec.Name != "" && rec.Name != rec.Source {
		if m := objFreqRegex.FindStringSubmatch(rec.Name); len(m) == 3 {
			if f, err := strconv.ParseFloat(m[1], 64); err == nil && f > 0 {
				freqVal = f
				hasFreq = true
				rec.Frequency = formatFrequency(m[1])
				if m[2] == "+" || m[2] == "-" {
					if off := defaultBandOffsetKHz(freqVal, m[2]); off != 0 {
						rec.Offset = strconv.Itoa(off)
					}
				}
			}
		}
	}

	// Extract tone: DCS (Dnnn octal), APRS spec CTCSS (Tnnn / tnnn / Cnnn), or "PL 110.9"
	if m := aprsDCSRegex.FindStringSubmatch(text); len(m) == 2 {
		rec.Tone = "D" + m[1]
	} else if m := aprsToneRegex.FindStringSubmatch(text); len(m) == 2 {
		if tone, ok := normalizeCTCSSTone(m[1]); ok {
			rec.Tone = tone
		}
	} else if m := plToneRegex.FindStringSubmatch(text); len(m) == 2 {
		if tone, ok := normalizeCTCSSTone(m[1]); ok {
			rec.Tone = tone
		}
	}

	// Extract offset in kHz
	if m := offsetKHzRegex.FindStringSubmatch(text); len(m) == 2 {
		if off, err := strconv.Atoi(m[1]); err == nil {
			rec.Offset = strconv.Itoa(off)
		}
	} else if m := aprsOffset10kHz.FindStringSubmatch(text); len(m) == 3 && hasFreq {
		// APRS 1.2 spec: +060 means +600 kHz (units of 10 kHz)
		if val, err := strconv.Atoi(m[2]); err == nil {
			offKHz := val * 10
			if m[1] == "-" {
				offKHz = -offKHz
			}
			rec.Offset = strconv.Itoa(offKHz)
		}
	} else if m := offsetMHzRegex.FindStringSubmatch(text); len(m) == 2 && hasFreq {
		// Common shorthand like "-0.6" or "+5.0" in MHz
		if valMHz, err := strconv.ParseFloat(m[1], 64); err == nil {
			offKHz := int(math.Round(valMHz * 1000))
			rec.Offset = strconv.Itoa(offKHz)
		}
	}
}

func formatFrequency(raw string) string {
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return raw
	}
	// Preserve 4 decimals if the 4th decimal is non-zero (e.g. 145.6125), else 3 decimals
	s4 := fmt.Sprintf("%.4f", f)
	if strings.HasSuffix(s4, "0") {
		return fmt.Sprintf("%.3f", f)
	}
	return s4
}

func normalizeCTCSSTone(raw string) (string, bool) {
	if strings.Contains(raw, ".") {
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil || f < 60.0 || f > 260.0 {
			return "", false
		}
		return fmt.Sprintf("%.1f", f), true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 60 || n > 260 {
		return "", false
	}
	if exact, ok := ctcssLookup[n]; ok {
		return exact, true
	}
	return fmt.Sprintf("%.1f", float64(n)), true
}

func defaultBandOffsetKHz(freqMHz float64, sign string) int {
	var mag int
	switch {
	case freqMHz >= 144.0 && freqMHz < 148.0:
		mag = 600
	case freqMHz >= 222.0 && freqMHz < 225.0:
		mag = 1600
	case freqMHz >= 420.0 && freqMHz < 450.0:
		mag = 5000
	default:
		return 0
	}
	if sign == "-" {
		return -mag
	}
	return mag
}

// parseTelemetryPacket parses classic APRS telemetry ("sss,aaa,bbb,ccc,ddd,eee,bbbbbbbb").
func parseTelemetryPacket(data string) string {
	parts := strings.Split(data, ",")
	if len(parts) < 6 {
		return ""
	}
	var fields []string
	fields = append(fields, "Seq="+strings.TrimSpace(parts[0]))
	for i := 1; i <= 5 && i < len(parts); i++ {
		if v := strings.TrimSpace(parts[i]); v != "" {
			fields = append(fields, fmt.Sprintf("A%d=%s", i, v))
		}
	}
	if len(parts) >= 7 {
		bits := strings.TrimSpace(parts[6])
		if len(bits) >= 8 {
			bits = bits[:8]
		}
		if bits != "" {
			fields = append(fields, "D="+bits)
		}
	}
	return strings.Join(fields, " ")
}

var base91TelRegex = regexp.MustCompile(`\|([!-z]{4,14})\|`)

// extractBase91Telemetry decodes compressed base-91 telemetry embedded in comments (|ssAA..|).
func extractBase91Telemetry(comment string) string {
	m := base91TelRegex.FindStringSubmatch(comment)
	if len(m) != 2 {
		return ""
	}
	payload := m[1]
	if len(payload)%2 != 0 {
		return ""
	}
	seq, ok := decodeBase91(payload[0:2])
	if !ok {
		return ""
	}
	fields := []string{fmt.Sprintf("Seq=%d", seq)}
	chIdx := 1
	for i := 2; i+2 <= len(payload); i += 2 {
		v, ok := decodeBase91(payload[i : i+2])
		if !ok {
			return ""
		}
		if chIdx <= 5 {
			fields = append(fields, fmt.Sprintf("A%d=%d", chIdx, v))
		} else if chIdx == 6 {
			fields = append(fields, fmt.Sprintf("D=%08b", v&0xff))
		}
		chIdx++
	}
	return strings.Join(fields, " ")
}

func isDigits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isDigitOrSpace(b byte) bool {
	return (b >= '0' && b <= '9') || b == ' '
}
