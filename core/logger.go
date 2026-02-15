package core

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// LogLevel represents log severity for filtering.
type LogLevel string

const (
	LogLevelDebug LogLevel = "DEBUG"
	LogLevelInfo  LogLevel = "INFO"
	LogLevelWarn  LogLevel = "WARN"
	LogLevelError LogLevel = "ERROR"
)

// LogEntry is a single log line with level and timestamp for UI streaming.
type LogEntry struct {
	Time    time.Time `json:"time"`
	Level   LogLevel  `json:"level"`
	Message string   `json:"message"`
	Source  string   `json:"source"` // "openvpn", "app", "tun2socks"
}

// LogStreamCallback is called for each new log entry (e.g. to push to UI).
type LogStreamCallback func(entry LogEntry)

// Logger captures OpenVPN/stdout/stderr and streams to UI with optional file export.
type Logger struct {
	mu          sync.Mutex
	entries     []LogEntry
	maxEntries  int
	callbacks   []LogStreamCallback
	file        *os.File
	appDataDir  string
	parseLevel  func(line string) LogLevel
}

// NewLogger creates a logger with in-memory buffer and optional file output.
func NewLogger(appDataDir string, maxEntries int) *Logger {
	if maxEntries <= 0 {
		maxEntries = 10000
	}
	return &Logger{
		entries:    make([]LogEntry, 0, 512),
		maxEntries: maxEntries,
		appDataDir: appDataDir,
		parseLevel: parseOpenVPNLogLevel,
	}
}

func parseOpenVPNLogLevel(line string) LogLevel {
	if len(line) < 2 {
		return LogLevelInfo
	}
	// OpenVPN often prefixes with management or log level
	if len(line) >= 5 {
		switch line[:5] {
		case "NOTE:", "MANAG":
			return LogLevelInfo
		}
	}
	for i, r := range line {
		if r == ' ' || r == ':' {
			continue
		}
		rest := line[i:]
		if len(rest) >= 5 && (rest[:5] == "WARN " || rest[:5] == "WARN:") {
			return LogLevelWarn
		}
		if len(rest) >= 5 && (rest[:5] == "ERROR" || rest[:5] == "ERROR") {
			return LogLevelError
		}
		if len(rest) >= 4 && rest[:4] == "Fatal" {
			return LogLevelError
		}
		break
	}
	return LogLevelInfo
}

// AddCallback registers a listener for new log entries.
func (l *Logger) AddCallback(cb LogStreamCallback) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.callbacks = append(l.callbacks, cb)
}

// Log adds an app-level log entry.
func (l *Logger) Log(level LogLevel, source, msg string) {
	l.append(LogEntry{Time: time.Now(), Level: level, Message: msg, Source: source})
}

// AppendLine parses and appends a raw line (e.g. from OpenVPN stdout).
func (l *Logger) AppendLine(source, line string) {
	level := l.parseLevel(line)
	l.append(LogEntry{Time: time.Now(), Level: level, Message: line, Source: source})
}

func (l *Logger) append(entry LogEntry) {
	l.mu.Lock()
	l.entries = append(l.entries, entry)
	if len(l.entries) > l.maxEntries {
		l.entries = l.entries[len(l.entries)-l.maxEntries:]
	}
	callbacks := append([]LogStreamCallback(nil), l.callbacks...)
	if l.file != nil {
		_, _ = l.file.WriteString(entry.Time.Format(time.RFC3339) + " [" + string(entry.Level) + "] [" + entry.Source + "] " + entry.Message + "\n")
	}
	l.mu.Unlock()
	for _, cb := range callbacks {
		cb(entry)
	}
}

// GetEntries returns a copy of recent entries, optionally filtered by level.
func (l *Logger) GetEntries(levelFilter LogLevel, limit int) []LogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]LogEntry, 0, limit)
	if limit <= 0 {
		limit = len(l.entries)
	}
	for i := len(l.entries) - 1; i >= 0 && len(out) < limit; i-- {
		e := l.entries[i]
		if levelFilter != "" && e.Level != levelFilter {
			continue
		}
		out = append(out, e)
	}
	// Reverse so chronological
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// StartFileLogging opens a log file in app data dir. Call StopFileLogging on shutdown.
func (l *Logger) StartFileLogging(filename string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
	if l.appDataDir == "" {
		return nil
	}
	if err := os.MkdirAll(l.appDataDir, 0700); err != nil {
		return err
	}
	fpath := filepath.Join(l.appDataDir, filename)
	f, err := os.OpenFile(fpath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	l.file = f
	return nil
}

// StopFileLogging closes the log file.
func (l *Logger) StopFileLogging() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

// ExportLogs writes current in-memory entries to a file and returns path.
func (l *Logger) ExportLogs(destPath string) error {
	l.mu.Lock()
	entries := make([]LogEntry, len(l.entries))
	copy(entries, l.entries)
	l.mu.Unlock()

	f, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, e := range entries {
		_, _ = io.WriteString(f, e.Time.Format(time.RFC3339)+" ["+string(e.Level)+"] ["+e.Source+"] "+e.Message+"\n")
	}
	return nil
}

// Writer returns an io.Writer that appends each written line as a log entry for the given source.
func (l *Logger) Writer(source string) io.Writer {
	return &logWriter{logger: l, source: source}
}

type logWriter struct {
	logger *Logger
	source string
	buf    []byte
}

func (w *logWriter) Write(p []byte) (n int, err error) {
	w.buf = append(w.buf, p...)
	for {
		i := 0
		for i < len(w.buf) && w.buf[i] != '\n' && w.buf[i] != '\r' {
			i++
		}
		if i >= len(w.buf) {
			break
		}
		line := string(w.buf[:i])
		w.buf = w.buf[i+1:]
		if len(w.buf) > 0 && w.buf[0] == '\n' {
			w.buf = w.buf[1:]
		}
		if line != "" {
			w.logger.AppendLine(w.source, line)
		}
	}
	return len(p), nil
}

// StdLogger returns a standard log.Logger that writes to this Logger with source "app".
func (l *Logger) StdLogger(prefix string) *log.Logger {
	return log.New(l.Writer("app"), prefix, 0)
}
