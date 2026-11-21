package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteAndPrune(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 21, 10, 0, 0, 0, time.Local)
	old := filepath.Join(dir, "2026-10-01.jsonl")
	recent := filepath.Join(dir, "2026-11-01.jsonl")
	other := filepath.Join(dir, "notes.txt")
	for _, p := range []string{old, recent, other} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l, err := Open(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	l.Write(Record{Category: "npm-cache", Path: "/x", Bytes: 3, Action: "delete", Result: "ok"})
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("log older than 30 days kept")
	}
	for _, p := range []string{recent, other} {
		if _, err := os.Stat(p); err != nil {
			t.Error("pruned too much:", p)
		}
	}
	body, _ := os.ReadFile(filepath.Join(dir, "2026-11-21.jsonl"))
	var r Record
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(body))), &r); err != nil || r.Category != "npm-cache" || r.Time.IsZero() {
		t.Fatalf("bad record %q: %v", body, err)
	}
}

func TestNilLogIsSafe(t *testing.T) {
	var l *Log
	l.Write(Record{})
	if l.Close() != nil {
		t.Fatal("nil close")
	}
}

func TestOpenFailsOnFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(filepath.Join(f, "sub"), time.Now()); err == nil {
		t.Fatal("expected error")
	}
}
