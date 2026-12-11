package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.bug.st/serial"
)

// GateConfig holds runtime configuration loaded from environment variables.
type GateConfig struct {
	SerialPort   string
	BaudRate     int
	AprsServer   string
	Callsign     string
	Passcode     string
	LogRaw       bool
	CSVLogDir    string
	CSVLogStdout bool
}

func loadGateConfig() (GateConfig, error) {
	baudStr := getEnvOrDefault("BAUD_RATE", "9600")
	baud, err := strconv.Atoi(baudStr)
	if err != nil {
		return GateConfig{}, fmt.Errorf("invalid string for BAUD_RATE (%s): %w", baudStr, err)
	}
	if baud != 9600 && baud != 19200 && baud != 38400 && baud != 57600 && baud != 115200 {
		return GateConfig{}, fmt.Errorf("unsupported BAUD_RATE (%d), supported values are 9600, 19200, 38400, 57600, 115200", baud)
	}

	logRaw, _ := strconv.ParseBool(getEnvOrDefault("LOG_RAW", "false"))

	csvLogStdoutStr := getEnvOrDefault("CSV_LOG_STDOUT", "true")
	csvLogStdout, err := strconv.ParseBool(csvLogStdoutStr)
	if err != nil {
		return GateConfig{}, fmt.Errorf("invalid boolean for CSV_LOG_STDOUT (%s): %w", csvLogStdoutStr, err)
	}

	cfg := GateConfig{
		SerialPort:   os.Getenv("SERIAL_PORT"),
		BaudRate:     baud,
		AprsServer:   getEnvOrDefault("APRS_SERVER", "rotate.aprs2.net:14580"),
		Callsign:     os.Getenv("APRS_CALLSIGN"),
		Passcode:     os.Getenv("APRS_PASSCODE"),
		LogRaw:       logRaw,
		CSVLogDir:    os.Getenv("CSV_LOG_DIR"),
		CSVLogStdout: csvLogStdout,
	}

	if cfg.Callsign == "" {
		return GateConfig{}, fmt.Errorf("environment variable APRS_CALLSIGN is required")
	}
	if cfg.Passcode == "" {
		passcode, err := GenerateAPRSPasscode(cfg.Callsign)
		if err != nil {
			return GateConfig{}, fmt.Errorf("failed to generate APRS_PASSCODE from APRS_CALLSIGN: %w", err)
		}
		cfg.Passcode = passcode
	}

	return cfg, nil
}

func getEnvOrDefault(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return fallback
}

// ftmPacketHeaderRegex matches the header line emitted by Yaesu FTM-series radios in PACKET mode.
// Example: "JF1PEQ-7>APRS,WIDE1-1* [12/04/26 13:20:00] <UI>:"
var ftmPacketHeaderRegex = regexp.MustCompile(`^([A-Z0-9-]+>[A-Z0-9,*-]+)\s+\[[^\]]+\]\s+<[^>]+>:?$`)

func main() {
	passcodeCallsign := flag.String("passcode", "", "Generate APRS-IS passcode for the given callsign and exit")
	showVersion := flag.Bool("version", false, "Print software name and version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("%s %s\n", softwareName, getSoftwareVersion())
		return
	}

	if *passcodeCallsign != "" {
		passcode, err := GenerateAPRSPasscode(*passcodeCallsign)
		if err != nil {
			log.Fatalf("Failed to generate passcode: %v", err)
		}
		fmt.Println(passcode)
		return
	}

	cfg, err := loadGateConfig()
	if err != nil {
		log.Fatalf("Configuration error: %v", err)
	}

	if os.Getenv("APRS_PASSCODE") == "" {
		log.Printf("APRS_PASSCODE not set; auto-generated passcode from APRS_CALLSIGN (%s)", cfg.Callsign)
	}

	log.Printf("Starting %s %s: Callsign=%s, Serial=%s (%d bps), Server=%s, LogRaw=%v, CSVLogDir=%q, CSVLogStdout=%v",
		softwareName, getSoftwareVersion(), cfg.Callsign, cfg.SerialPort, cfg.BaudRate, cfg.AprsServer, cfg.LogRaw, cfg.CSVLogDir, cfg.CSVLogStdout)

	var csvStdout io.Writer
	if cfg.CSVLogStdout {
		csvStdout = os.Stdout
	}
	csvLogger, err := NewCSVLogger(cfg.CSVLogDir, csvStdout)
	if err != nil {
		log.Fatalf("Failed to initialize CSV logger: %v", err)
	}
	defer func() {
		if err := csvLogger.Close(); err != nil {
			log.Printf("Error closing CSV logger: %v", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tnc2FrameCh := make(chan string, 100)

	go streamFTMSerialPackets(ctx, cfg, tnc2FrameCh, csvLogger)
	go forwardToAprsIS(ctx, cfg, tnc2FrameCh)

	<-ctx.Done()
	log.Println("Shutting down aprs-ftm-igate...")
}

// streamFTMSerialPackets reads multi-line PACKET output from the FTM transceiver and emits TNC2 frames.
func streamFTMSerialPackets(ctx context.Context, cfg GateConfig, out chan<- string, csvLogger *CSVLogger) {
	mode := &serial.Mode{
		BaudRate: cfg.BaudRate,
		DataBits: 8,
		Parity:   serial.NoParity,
		StopBits: serial.OneStopBit,
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		port, err := serial.Open(cfg.SerialPort, mode)
		if err != nil {
			log.Printf("Failed to open serial port (%s): %v -> retrying in 5s", cfg.SerialPort, err)
			time.Sleep(5 * time.Second)
			continue
		}
		log.Printf("Connected to FTM serial port: %s (%d bps)", cfg.SerialPort, cfg.BaudRate)

		scanner := bufio.NewScanner(port)
		var pendingHeader string

		for scanner.Scan() {
			select {
			case <-ctx.Done():
				port.Close()
				return
			default:
			}

			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}

			if cfg.LogRaw {
				log.Printf("[RAW] %s", line)
			}

			if matches := ftmPacketHeaderRegex.FindStringSubmatch(line); len(matches) == 2 {
				pendingHeader = matches[1]
				continue
			}

			if pendingHeader != "" {
				if frame, ok := normalizeTNC2Frame(pendingHeader, line); ok {
					if csvLogger.Enabled() {
						if err := csvLogger.LogFrame(frame, time.Now(), 0); err != nil {
							log.Printf("Failed to write CSV log: %v", err)
						}
					}
					select {
					case out <- frame:
					default:
						log.Println("Warning: outbound frame queue is full, dropping packet")
					}
				}
				pendingHeader = ""
			}
		}

		if err := scanner.Err(); err != nil {
			log.Printf("Serial read error: %v", err)
		}
		port.Close()
		time.Sleep(3 * time.Second)
	}
}

// normalizeTNC2Frame validates that a frame was received over RF (not TCPIP/qA*) and formats it as TNC2.
func normalizeTNC2Frame(header, payload string) (string, bool) {
	if strings.Contains(header, ",TCPIP") || strings.Contains(header, ",qA") {
		return "", false
	}
	return fmt.Sprintf("%s:%s", header, payload), true
}

// forwardToAprsIS maintains a TCP connection to APRS-IS and gates incoming RF frames with qAR.
func forwardToAprsIS(ctx context.Context, cfg GateConfig, in <-chan string) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		conn, err := net.DialTimeout("tcp", cfg.AprsServer, 10*time.Second)
		if err != nil {
			log.Printf("APRS-IS connection failed: %v -> retrying in 10s", err)
			time.Sleep(10 * time.Second)
			continue
		}

		log.Printf("Connected to APRS-IS server: %s", cfg.AprsServer)

		loginCmd := fmt.Sprintf("user %s pass %s vers %s %s\r\n",
			cfg.Callsign, cfg.Passcode, softwareName, getSoftwareVersion())
		if _, err := conn.Write([]byte(loginCmd)); err != nil {
			log.Printf("Failed to send APRS-IS login: %v", err)
			conn.Close()
			time.Sleep(5 * time.Second)
			continue
		}

		errCh := make(chan error, 1)
		go func(c net.Conn) {
			reader := bufio.NewReader(c)
			for {
				c.SetReadDeadline(time.Now().Add(90 * time.Second))
				line, err := reader.ReadString('\n')
				if err != nil {
					errCh <- err
					return
				}
				log.Printf("[APRS-IS] %s", strings.TrimSpace(line))
			}
		}(conn)

	ForwardLoop:
		for {
			select {
			case <-ctx.Done():
				conn.Close()
				return
			case err := <-errCh:
				log.Printf("APRS-IS connection closed: %v", err)
				conn.Close()
				break ForwardLoop
			case frame := <-in:
				gatedFrame := appendQConstruct(frame, cfg.Callsign)
				conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if _, err := conn.Write([]byte(gatedFrame + "\r\n")); err != nil {
					log.Printf("Failed to transmit frame to APRS-IS: %v", err)
					conn.Close()
					break ForwardLoop
				}
				log.Printf("[RX-Gate -> APRS-IS] %s", gatedFrame)
			}
		}

		time.Sleep(5 * time.Second)
	}
}

// appendQConstruct inserts ",qAR,<igateCall>" into the path segment of a TNC2 frame.
func appendQConstruct(tnc2Frame, igateCall string) string {
	idx := strings.Index(tnc2Frame, ":")
	if idx == -1 {
		return tnc2Frame
	}
	header := tnc2Frame[:idx]
	payload := tnc2Frame[idx+1:]
	return fmt.Sprintf("%s,qAR,%s:%s", header, igateCall, payload)
}
