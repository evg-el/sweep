package cli

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"sweep/internal/category"
	"sweep/internal/safety"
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
	if e, _ := en.run(report, true); e.FreedBytes != nil {
		t.Error("report category must never be cleaned")
	}
}

func TestEngineRefusesDeniedRoot(t *testing.T) {
	root := t.TempDir()
	en := engine{deny: []string{root}}
	e, err := en.run(fakeCat(root), true)
	if !errors.Is(err, safety.ErrRefused) || e.Status != "error" {
		t.Fatalf("%+v %v", e, err)
	}
}
