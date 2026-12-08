package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evg-el/sweep/internal/category"
	"github.com/evg-el/sweep/internal/exec"
	"github.com/evg-el/sweep/internal/safety"
)

func fakeCat(roots ...string) category.Category {
	return category.Category{ID: "fake", Group: "test", Title: "Fake", Description: "d", Level: category.Safe,
		Roots: func() []string { return roots }}
}

func TestEngineApplyFreesBytes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "cache")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "f"), make([]byte, 10), 0o600); err != nil {
		t.Fatal(err)
	}
	en := engine{}
	e, err := en.run(fakeCat(root, filepath.Join(root, "..", "missing")), true)
	if err != nil || e.Status != "ok" || e.FreedBytes == nil || *e.FreedBytes != 10 || *e.SkippedItems != 0 {
		t.Fatalf("%+v %v", e, err)
	}
	e, _ = en.run(fakeCat(root), false)
	if e.Status != "empty" || e.FreedBytes != nil {
		t.Fatalf("after clean: %+v", e)
	}
}

func TestEngineStatuses(t *testing.T) {
	en := engine{}
	if e, _ := en.run(fakeCat(filepath.Join(t.TempDir(), "nope")), false); e.Status != "not_found" {
		t.Errorf("missing root: %s", e.Status)
	}
	admin := fakeCat(t.TempDir())
	admin.RequiresAdmin = true
	if e, _ := en.run(admin, true); e.Status != "requires_admin" {
		t.Errorf("admin: %s", e.Status)
	}
	tool := fakeCat(t.TempDir())
	tool.Tool = []string{"definitely-not-a-tool-xyz"}
	if e, _ := en.run(tool, true); e.Status != "not_found" {
		t.Errorf("tool: %s", e.Status)
	}
	custom := fakeCat()
	custom.Custom = &category.Custom{Method: "api:x",
		Measure: func() (int64, int, error) { return 5, 1, nil },
		Clean:   func() error { return errors.New("boom") }}
	if e, _ := en.run(custom, true); e.Status != "error" {
		t.Errorf("custom clean error: %s", e.Status)
	}
	custom.Custom.Clean = func() error { return nil }
	if e, _ := en.run(custom, true); e.Status != "ok" || *e.FreedBytes != 5 {
		t.Errorf("custom: %+v", e)
	}
	report := fakeCat(t.TempDir())
	report.Level = category.Report
	if e, _ := en.run(report, true); *e.FreedBytes != 0 {
		t.Error("report category must never be cleaned")
	}
}

func TestEngineSkipsDeniedRoot(t *testing.T) {
	root := t.TempDir()
	en := engine{deny: []string{root}}
	e, err := en.run(fakeCat(root), true)
	if err != nil || e.Status != "not_found" || len(e.Notes) == 0 {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestEngineRefusesDeniedFileInsideRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "keep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep", "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	en := engine{deny: []string{filepath.Join(root, "keep")}}
	e, err := en.run(fakeCat(root), true)
	if !errors.Is(err, safety.ErrRefused) || e.Status != "error" {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestEngineBlocksWhileAppRuns(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := fakeCat(root)
	c.Running = []string{"Browser"}
	en := engine{running: func([]string) bool { return true }}
	e, _ := en.run(c, true)
	if e.Status != "blocked" || *e.FreedBytes != 0 {
		t.Fatalf("%+v", e)
	}
	if _, err := os.Stat(filepath.Join(root, "f")); err != nil {
		t.Fatal("cleaned while the app was running")
	}
}

func TestEngineTrashNeverFallsBackToDelete(t *testing.T) {
	root := t.TempDir()
	f := filepath.Join(root, "old.dmg")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := fakeCat(root)
	c.ToTrash = true
	e, _ := (engine{}).run(c, true) // no trash hook available
	if *e.SkippedItems != 1 {
		t.Fatalf("%+v", e)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatal("user file deleted without a Trash")
	}
	var moved string
	e, _ = engine{trash: func(p string) error { moved = p; return nil }}.run(c, true)
	if moved != f || *e.FreedBytes != 1 {
		t.Fatalf("moved=%q %+v", moved, e)
	}
}

func TestEngineCustomBlockedAndMissing(t *testing.T) {
	c := fakeCat()
	c.Custom = &category.Custom{Method: "x", Measure: func() (int64, int, error) {
		return 0, 0, errors.Join(category.ErrBlocked, errors.New("Docker is not running"))
	}}
	if e, _ := (engine{}).run(c, false); e.Status != "blocked" || e.Notes[len(e.Notes)-1] != "Docker is not running" {
		t.Fatalf("%+v", e)
	}
	c.Custom.Measure = func() (int64, int, error) { return 0, 0, exec.ErrToolMissing }
	if e, _ := (engine{}).run(c, false); e.Status != "not_found" {
		t.Fatalf("%+v", e)
	}
}

func TestAfterRunsEvenWhenCleaningFails(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "keep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep", "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var calls []string
	c := fakeCat(root)
	c.Before = func() error { calls = append(calls, "stop"); return nil }
	c.After = func() { calls = append(calls, "start") }
	en := engine{deny: []string{filepath.Join(root, "keep")}} // forces a refusal mid-clean
	if _, err := en.run(c, true); err == nil {
		t.Fatal("expected refusal")
	}
	if len(calls) != 2 || calls[1] != "start" {
		t.Fatalf("services not restarted: %v", calls)
	}
	calls = nil
	if _, err := en.run(c, false); err == nil || len(calls) != 0 {
		t.Fatalf("dry run must not stop services: %v", calls)
	}
	c.Before = func() error { return errors.New("cannot stop") }
	if e, _ := en.run(c, true); e.Status != "error" {
		t.Fatalf("%+v", e)
	}
}

func TestEngineToolFailureAndNoise(t *testing.T) {
	if !exec.HasTool([]string{"sh"}) {
		t.Skip("needs sh")
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src", ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := fakeCat(root)
	c.Tool = []string{"sh", "-c", "exit 0"}
	if e, _ := (engine{}).run(c, true); e.Status != "ok" || len(e.Errors) != 0 || *e.SkippedItems != 0 {
		t.Errorf("tool category reported walk noise: %+v", e)
	}
	c.Tool = []string{"sh", "-c", "echo 'Cache is currently in-use' >&2; exit 2"}
	if e, _ := (engine{}).run(c, true); e.Status != "blocked" || len(e.Errors) != 1 || e.Errors[0] != "Cache is currently in-use" {
		t.Errorf("lock: %+v", e)
	}
	c.Tool = []string{"sh", "-c", "echo boom >&2; exit 3"}
	if e, _ := (engine{}).run(c, true); e.Status != "error" || e.Errors[0] != "exit status 3: boom" {
		t.Errorf("failure: %+v", e)
	}
}


func TestShortName(t *testing.T) {
	long := strings.Repeat("a", 30) + strings.Repeat("b", 30)
	if s := shortName(long); len([]rune(s)) != maxName || !strings.HasPrefix(s, "aaa") || !strings.HasSuffix(s, "bbb") {
		t.Fatal(s)
	}
	if shortName("short") != "short" {
		t.Fatal("short name changed")
	}
}
