package main

import (
	"bytes"
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func assertNear(t *testing.T, name string, got *float64, want, tol float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: got nil, want %.6f", name, want)
	}
	if math.Abs(*got-want) > tol {
		t.Errorf("%s: got %.6f, want %.6f (tol %.6f)", name, *got, want, tol)
	}
}

func TestParseUncompressedPositionWithFreqOffsetToneAndHeard(t *testing.T) {
	ts := time.Date(2026, 12, 10, 2, 30, 45, 0, time.UTC)
	frame := "JF1PEQ-7>APY300,WIDE1-1*,WIDE2-1:=3541.23N/13945.67E>090/045/A=000100 145.000MHz T088 -060 Hello, APRS"

	rec := ParseTNC2ToRecord(frame, ts, 0)

	if rec.Source != "JF1PEQ-7" {
		t.Errorf("source: got %q, want %q", rec.Source, "JF1PEQ-7")
	}
	if rec.Heard != "WIDE1-1" {
		t.Errorf("heard: got %q, want %q", rec.Heard, "WIDE1-1")
	}
	if rec.DTI != "=" {
		t.Errorf("dti: got %q, want %q", rec.DTI, "=")
	}
	if rec.Name != "JF1PEQ-7" {
		t.Errorf("name: got %q, want %q", rec.Name, "JF1PEQ-7")
	}
	if rec.Symbol != "/>" {
		t.Errorf("symbol: got %q, want %q", rec.Symbol, "/>")
	}
	assertNear(t, "latitude", rec.Latitude, 35.0+41.23/60.0, 1e-5)
	assertNear(t, "longitude", rec.Longitude, 139.0+45.67/60.0, 1e-5)
	assertNear(t, "course", rec.Course, 90.0, 1e-5)
	assertNear(t, "speed", rec.Speed, 45.0, 1e-5)
	assertNear(t, "altitude", rec.Altitude, 100.0*0.3048, 1e-3)
	if rec.Frequency != "145.000" {
		t.Errorf("frequency: got %q, want %q", rec.Frequency, "145.000")
	}
	if rec.Offset != "-600" {
		t.Errorf("offset: got %q, want %q", rec.Offset, "-600")
	}
	if rec.Tone != "88.5" {
		t.Errorf("tone: got %q, want %q", rec.Tone, "88.5")
	}
	if rec.System != "Yaesu FTM-300D" {
		t.Errorf("system: got %q, want %q", rec.System, "Yaesu FTM-300D")
	}

	row := rec.ToCSVRow()
	if len(row) != len(DirewolfCSVHeader) {
		t.Fatalf("row length: got %d, want %d", len(row), len(DirewolfCSVHeader))
	}
	if row[0] != "0" {
		t.Errorf("chan: got %q, want 0", row[0])
	}
	if row[1] != strconv.FormatInt(ts.Unix(), 10) {
		t.Errorf("utime: got %q, want %d", row[1], ts.Unix())
	}
	if row[2] != "2026-12-10T02:30:45Z" {
		t.Errorf("isotime: got %q, want 2026-12-10T02:30:45Z", row[2])
	}
	if row[6] != "0" {
		t.Errorf("error: got %q, want 0", row[6])
	}
}

func TestParseMicEPositionAndAltitude(t *testing.T) {
	ts := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	// Standard APRS 1.01 Mic-E example:
	// Dest "S32U6T" -> Lat 33 25.64 N (Wait: S=3,3=3,2=2,U=5+N,6=6+0,T=4+W -> 33 deg 25.64' N, W, offset 0)
	// Actually let's construct a clean Tokyo Mic-E packet:
	// Lat 35 41.23 N, Lon offset +100, East (bit=0), Message = "En Route" (110 -> P,U,4):
	// char0='P'+3='S' (digit 3, bit 1)
	// char1='P'+5='U' (digit 5, bit 1)
	// char2='4'       (digit 4, bit 0) -> msgBits = 1,1,0 = 6 = "En Route"
	// char3='P'+1='Q' (digit 1, bit 1 -> North)
	// char4='P'+2='R' (digit 2, bit 1 -> lonOffset +100)
	// char5='3'       (digit 3, bit 0 -> East)
	// Dest = "SU4QR3" -> Lat 35 41.23 N, East, lonOffset +100
	// Lon 139 45.67 E:
	// lonDeg=139 -> 139 - 100 = 39 -> byte = 39 + 28 = 67 ('C')
	// lonMin=45  -> byte = 45 + 28 = 73 ('I')
	// lonHun=67  -> byte = 67 + 28 = 95 ('_')
	// Speed=25 kt, Course=180 deg:
	// sp=2 -> 2+28=30 (wait: speed 20..79 -> sp=2 -> 30 is non-printable! For 25 kt, sp=82 -> 82+28=110 'n', speed=825-800=25!)
	// dc: speed%10=5 -> dc = 5*10 + (180/100) = 51 -> 51+28=79 ('O')
	// se: course%100=80 -> 80+28=108 ('l')
	// Wait: course=180: 180 < 400 so dc%10=1, se=80 -> course=180!
	// Symbol code='>', table='/'
	// Comment: `` `"4F}439.120MHz D023 -500 _1 ``
	// Altitude "4F}: ('"'-33)*8281 + ('4'-33)*91 + ('F'-33) - 10000 = 1*8281 + 19*91 + 37 - 10000 = 47m
	frame := "JA1ABC-9>SU4QR3,WIDE1-1:`CI_nOl>/`\"4F}439.120MHz D023 -500 _1"

	rec := ParseTNC2ToRecord(frame, ts, 0)

	if rec.DTI != "`" {
		t.Errorf("dti: got %q, want `", rec.DTI)
	}
	if rec.Heard != "JA1ABC-9" {
		t.Errorf("heard: got %q, want JA1ABC-9 (direct)", rec.Heard)
	}
	if rec.Symbol != "/>" {
		t.Errorf("symbol: got %q, want />", rec.Symbol)
	}
	if rec.Status != "En Route" {
		t.Errorf("status: got %q, want En Route", rec.Status)
	}
	if rec.System != "Yaesu FTM-300D" {
		t.Errorf("system: got %q, want Yaesu FTM-300D", rec.System)
	}
	assertNear(t, "latitude", rec.Latitude, 35.0+41.23/60.0, 1e-5)
	assertNear(t, "longitude", rec.Longitude, 139.0+45.67/60.0, 1e-5)
	assertNear(t, "speed", rec.Speed, 25.0, 1e-5)
	assertNear(t, "course", rec.Course, 180.0, 1e-5)
	assertNear(t, "altitude", rec.Altitude, 47.0, 1e-3)
	if rec.Frequency != "439.120" {
		t.Errorf("frequency: got %q, want 439.120", rec.Frequency)
	}
	if rec.Offset != "-5000" {
		t.Errorf("offset: got %q, want -5000", rec.Offset)
	}
	if rec.Tone != "D023" {
		t.Errorf("tone: got %q, want D023", rec.Tone)
	}
}

func TestParseObjectAndCompressedPosition(t *testing.T) {
	ts := time.Date(2026, 12, 10, 4, 0, 0, 0, time.UTC)

	// Object with frequency name "146.940- " and PL tone
	objFrame := "W5NGU-3>APRX28:;146.940- *111111z3313.66N/09707.60WrW5NGU PL 110.9"
	objRec := ParseTNC2ToRecord(objFrame, ts, 0)
	if objRec.DTI != ";" {
		t.Errorf("dti: got %q, want ;", objRec.DTI)
	}
	if objRec.Name != "146.940-" {
		t.Errorf("name: got %q, want 146.940-", objRec.Name)
	}
	if objRec.Symbol != "/r" {
		t.Errorf("symbol: got %q, want /r", objRec.Symbol)
	}
	assertNear(t, "latitude", objRec.Latitude, 33.0+13.66/60.0, 1e-5)
	assertNear(t, "longitude", objRec.Longitude, -(97.0 + 7.60/60.0), 1e-5)
	if objRec.Frequency != "146.940" {
		t.Errorf("frequency: got %q, want 146.940", objRec.Frequency)
	}
	if objRec.Offset != "-600" {
		t.Errorf("offset: got %q, want -600", objRec.Offset)
	}
	if objRec.Tone != "110.9" {
		t.Errorf("tone: got %q, want 110.9", objRec.Tone)
	}

	// Standard APRS 1.01 compressed position example:
	// /5L!!<*e7>{?! -> Lat 49.5000, Lon -72.7500, symbol />, course/speed or altitude
	compFrame := "N0CALL>APDW16:!/5L!!<*e7>7P[Test compressed"
	compRec := ParseTNC2ToRecord(compFrame, ts, 0)
	assertNear(t, "comp lat", compRec.Latitude, 49.5, 1e-3)
	assertNear(t, "comp lon", compRec.Longitude, -72.75, 1e-3)
	if compRec.Symbol != "/>" {
		t.Errorf("comp symbol: got %q, want />", compRec.Symbol)
	}
	if compRec.System != "DireWolf" {
		t.Errorf("comp system: got %q, want DireWolf", compRec.System)
	}
}

func TestParseStatusAndTelemetry(t *testing.T) {
	ts := time.Date(2026, 12, 10, 5, 0, 0, 0, time.UTC)

	statusRec := ParseTNC2ToRecord("JF1PEQ-10>APRS:>100500zRX-Only iGate online", ts, 0)
	if statusRec.DTI != ">" || statusRec.Status != "RX-Only iGate online" {
		t.Errorf("status parse failed: dti=%q status=%q", statusRec.DTI, statusRec.Status)
	}

	telRec := ParseTNC2ToRecord("JF1PEQ-10>APRS:T#123,045,067,089,012,034,10101010", ts, 0)
	if telRec.DTI != "T" || !strings.Contains(telRec.Telemetry, "Seq=123") || !strings.Contains(telRec.Telemetry, "D=10101010") {
		t.Errorf("telemetry parse failed: dti=%q tel=%q", telRec.DTI, telRec.Telemetry)
	}
}

func TestCSVLoggerDirRotationAndStdout(t *testing.T) {
	tmpDir := t.TempDir()
	var stdoutBuf bytes.Buffer

	logger, err := NewCSVLogger(tmpDir, &stdoutBuf)
	if err != nil {
		t.Fatalf("NewCSVLogger failed: %v", err)
	}

	day1 := time.Date(2026, 12, 10, 23, 59, 50, 0, time.UTC)
	day2 := time.Date(2026, 12, 11, 0, 0, 10, 0, time.UTC)

	frame1 := "JF1PEQ-7>APRS,WIDE1-1*:=3541.23N/13945.67E>090/045/A=000100 Day 1, \"quoted\""
	frame2 := "JF1PEQ-8>APRS:=3542.00N/13946.00E-Day 2"

	if err := logger.LogFrame(frame1, day1, 0); err != nil {
		t.Fatalf("LogFrame day1 failed: %v", err)
	}
	if err := logger.LogFrame(frame2, day2, 0); err != nil {
		t.Fatalf("LogFrame day2 failed: %v", err)
	}
	if err := logger.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Verify STDOUT has header + 2 rows
	stdoutRows, err := csv.NewReader(&stdoutBuf).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse stdout CSV: %v", err)
	}
	if len(stdoutRows) != 3 {
		t.Fatalf("stdout row count: got %d, want 3", len(stdoutRows))
	}
	if strings.Join(stdoutRows[0], ",") != strings.Join(DirewolfCSVHeader, ",") {
		t.Errorf("stdout header mismatch: got %v", stdoutRows[0])
	}
	if stdoutRows[1][3] != "JF1PEQ-7" || stdoutRows[1][4] != "WIDE1-1" {
		t.Errorf("stdout row 1 mismatch: source=%q heard=%q", stdoutRows[1][3], stdoutRows[1][4])
	}
	if stdoutRows[2][3] != "JF1PEQ-8" {
		t.Errorf("stdout row 2 mismatch: source=%q", stdoutRows[2][3])
	}

	// Verify daily files exist and each has its header + 1 row
	day1Path := filepath.Join(tmpDir, "2026-12-10.log")
	day2Path := filepath.Join(tmpDir, "2026-12-11.log")

	for _, tc := range []struct {
		path   string
		source string
	}{
		{day1Path, "JF1PEQ-7"},
		{day2Path, "JF1PEQ-8"},
	} {
		data, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatalf("failed to read %s: %v", tc.path, err)
		}
		rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
		if err != nil {
			t.Fatalf("failed to parse %s: %v", tc.path, err)
		}
		if len(rows) != 2 {
			t.Fatalf("%s row count: got %d, want 2", tc.path, len(rows))
		}
		if rows[1][3] != tc.source {
			t.Errorf("%s source: got %q, want %q", tc.path, rows[1][3], tc.source)
		}
	}

	// Reopen logger on same day2 and ensure header is NOT duplicated
	logger2, err := NewCSVLogger(tmpDir, nil)
	if err != nil {
		t.Fatalf("reopen NewCSVLogger failed: %v", err)
	}
	if err := logger2.LogFrame(frame2, day2.Add(time.Minute), 0); err != nil {
		t.Fatalf("LogFrame append failed: %v", err)
	}
	_ = logger2.Close()

	data2, err := os.ReadFile(day2Path)
	if err != nil {
		t.Fatalf("failed to re-read %s: %v", day2Path, err)
	}
	rows2, err := csv.NewReader(bytes.NewReader(data2)).ReadAll()
	if err != nil {
		t.Fatalf("failed to parse appended %s: %v", day2Path, err)
	}
	if len(rows2) != 3 {
		t.Fatalf("appended day2 row count: got %d, want 3 (1 header + 2 data rows)", len(rows2))
	}
}

func TestFTMHeaderRegexWithDigipeatedPath(t *testing.T) {
	cases := []struct {
		line string
		want string
	}{
		{"JF1PEQ-7>APRS,WIDE1-1 [12/04/26 13:20:00] <UI>:", "JF1PEQ-7>APRS,WIDE1-1"},
		{"N5WYN-1>APWW10,W5EEY-3,WIDE1,KK5PP-3*,WIDE2 [08/13/16 00:28:36] <UI C>:", "N5WYN-1>APWW10,W5EEY-3,WIDE1,KK5PP-3*,WIDE2"},
	}
	for _, tc := range cases {
		m := ftmPacketHeaderRegex.FindStringSubmatch(tc.line)
		if len(m) != 2 || m[1] != tc.want {
			t.Errorf("regex on %q: got %v, want %q", tc.line, m, tc.want)
		}
	}
}

func TestLoadGateConfigCSVEnv(t *testing.T) {
	t.Setenv("APRS_CALLSIGN", "JF1PEQ-10")
	t.Setenv("APRS_PASSCODE", "12345")
	t.Setenv("CSV_LOG_DIR", "/tmp/aprs-logs")
	t.Setenv("CSV_LOG_STDOUT", "false")

	cfg, err := loadGateConfig()
	if err != nil {
		t.Fatalf("loadGateConfig failed: %v", err)
	}
	if cfg.CSVLogDir != "/tmp/aprs-logs" {
		t.Errorf("CSVLogDir: got %q, want /tmp/aprs-logs", cfg.CSVLogDir)
	}
	if cfg.CSVLogStdout != false {
		t.Errorf("CSVLogStdout: got %v, want false", cfg.CSVLogStdout)
	}

	// Default CSV_LOG_STDOUT should be true when unset
	t.Setenv("CSV_LOG_STDOUT", "")
	cfgDefault, err := loadGateConfig()
	if err != nil {
		t.Fatalf("loadGateConfig default failed: %v", err)
	}
	if !cfgDefault.CSVLogStdout {
		t.Errorf("default CSVLogStdout: got false, want true")
	}
}
