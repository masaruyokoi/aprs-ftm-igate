package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// CSVLogger writes Direwolf-compatible CSV packet logs to daily rotated files
// in a directory (CSV_LOG_DIR) and/or to an io.Writer such as os.Stdout.
type CSVLogger struct {
	mu           sync.Mutex
	dir          string
	stdoutWriter *csv.Writer
	currentDate  string
	currentFile  *os.File
	fileWriter   *csv.Writer
}

// NewCSVLogger creates a CSVLogger.
// If dir is non-empty, daily log files (YYYY-MM-DD.log in UTC, matching Direwolf LOGDIR)
// are created inside dir. If stdout is non-nil, CSV output (including the header row)
// is also written to stdout for Docker log capture.
func NewCSVLogger(dir string, stdout io.Writer) (*CSVLogger, error) {
	l := &CSVLogger{
		dir: dir,
	}

	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("failed to create CSV_LOG_DIR (%s): %w", dir, err)
		}
	}

	if stdout != nil {
		l.stdoutWriter = csv.NewWriter(stdout)
		if err := l.stdoutWriter.Write(DirewolfCSVHeader); err != nil {
			return nil, fmt.Errorf("failed to write CSV header to stdout: %w", err)
		}
		l.stdoutWriter.Flush()
		if err := l.stdoutWriter.Error(); err != nil {
			return nil, fmt.Errorf("failed to flush CSV header to stdout: %w", err)
		}
	}

	return l, nil
}

// Enabled reports whether at least one CSV destination (directory or stdout) is active.
func (l *CSVLogger) Enabled() bool {
	if l == nil {
		return false
	}
	return l.dir != "" || l.stdoutWriter != nil
}

// LogFrame parses a TNC2 frame and writes its Direwolf-format CSV row to all configured outputs.
func (l *CSVLogger) LogFrame(tnc2Frame string, receivedAt time.Time, channel int) error {
	if !l.Enabled() {
		return nil
	}
	rec := ParseTNC2ToRecord(tnc2Frame, receivedAt, channel)
	return l.LogRecord(rec)
}

// LogRecord writes a single APRSLogRecord to all configured CSV outputs.
func (l *CSVLogger) LogRecord(rec APRSLogRecord) error {
	if !l.Enabled() {
		return nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	row := rec.ToCSVRow()
	var errs []error

	if l.dir != "" {
		if err := l.writeToDailyFile(rec.Time.UTC(), row); err != nil {
			errs = append(errs, err)
		}
	}

	if l.stdoutWriter != nil {
		if err := l.stdoutWriter.Write(row); err != nil {
			errs = append(errs, fmt.Errorf("csv stdout write error: %w", err))
		} else {
			l.stdoutWriter.Flush()
			if err := l.stdoutWriter.Error(); err != nil {
				errs = append(errs, fmt.Errorf("csv stdout flush error: %w", err))
			}
		}
	}

	return errors.Join(errs...)
}

func (l *CSVLogger) writeToDailyFile(utcTime time.Time, row []string) error {
	dateStr := utcTime.Format("2006-01-02")
	if l.currentFile == nil || l.currentDate != dateStr {
		if err := l.rotateFileLocked(dateStr); err != nil {
			return err
		}
	}

	if err := l.fileWriter.Write(row); err != nil {
		return fmt.Errorf("csv file write error: %w", err)
	}
	l.fileWriter.Flush()
	if err := l.fileWriter.Error(); err != nil {
		return fmt.Errorf("csv file flush error: %w", err)
	}
	return nil
}

func (l *CSVLogger) rotateFileLocked(dateStr string) error {
	if l.currentFile != nil {
		l.fileWriter.Flush()
		_ = l.currentFile.Close()
		l.currentFile = nil
		l.fileWriter = nil
	}

	filePath := filepath.Join(l.dir, dateStr+".log")
	f, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("failed to open CSV log file (%s): %w", filePath, err)
	}

	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("failed to stat CSV log file (%s): %w", filePath, err)
	}

	w := csv.NewWriter(f)
	if info.Size() == 0 {
		if err := w.Write(DirewolfCSVHeader); err != nil {
			_ = f.Close()
			return fmt.Errorf("failed to write CSV header to %s: %w", filePath, err)
		}
		w.Flush()
		if err := w.Error(); err != nil {
			_ = f.Close()
			return fmt.Errorf("failed to flush CSV header to %s: %w", filePath, err)
		}
	}

	l.currentFile = f
	l.fileWriter = w
	l.currentDate = dateStr
	return nil
}

// Close flushes and closes any open daily log file.
func (l *CSVLogger) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	var errs []error
	if l.stdoutWriter != nil {
		l.stdoutWriter.Flush()
		if err := l.stdoutWriter.Error(); err != nil {
			errs = append(errs, err)
		}
	}
	if l.currentFile != nil {
		l.fileWriter.Flush()
		if err := l.fileWriter.Error(); err != nil {
			errs = append(errs, err)
		}
		if err := l.currentFile.Close(); err != nil {
			errs = append(errs, err)
		}
		l.currentFile = nil
		l.fileWriter = nil
	}
	return errors.Join(errs...)
}
