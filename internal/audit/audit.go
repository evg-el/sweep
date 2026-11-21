// Package audit appends one JSON line per action to a daily log file.
package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Record is one logged action.
type Record struct {
	Time     time.Time `json:"timestamp"`
	Category string    `json:"category"`
	Path     string    `json:"path,omitempty"`
	Bytes    int64     `json:"bytes"`
	Action   string    `json:"action"` // delete, dry_run, tool
	Result   string    `json:"result"` // ok, skipped, refused, error
	Error    string    `json:"error,omitempty"`
}

// Log writes to <dir>/YYYY-MM-DD.jsonl. A nil *Log discards records.
type Log struct {
	mu  sync.Mutex
	f   *os.File
	enc *json.Encoder
}

const keepDays = 30

// Open creates dir, removes logs older than 30 days and opens today's file.
func Open(dir string, now time.Time) (*Log, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	prune(dir, now)
	f, err := os.OpenFile(filepath.Join(dir, now.Format("2006-01-02")+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &Log{f: f, enc: json.NewEncoder(f)}, nil
}

func prune(dir string, now time.Time) {
	entries, _ := os.ReadDir(dir)
	cutoff := now.AddDate(0, 0, -keepDays)
	for _, e := range entries {
		day, err := time.ParseInLocation("2006-01-02", strings.TrimSuffix(e.Name(), ".jsonl"), now.Location())
		if err == nil && strings.HasSuffix(e.Name(), ".jsonl") && day.Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// Write appends r; errors are ignored because a failed log line must not stop a clean half-way.
func (l *Log) Write(r Record) {
	if l == nil {
		return
	}
	if r.Time.IsZero() {
		r.Time = time.Now()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.enc.Encode(r)
}

// Close closes the file.
func (l *Log) Close() error {
	if l == nil {
		return nil
	}
	return l.f.Close()
}
