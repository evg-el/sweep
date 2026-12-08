package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evg-el/sweep/internal/category"
)

func run(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Execute(args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"clean"},
		{"clean", "--ids", "no-such"},
		{"scan", "--level", "maybe"},
		{"bogus"},
	} {
		if code, _, _ := run(args...); code != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, exitUsage)
		}
	}
}

func TestApplyWithoutYesNeedsConfirmation(t *testing.T) {
	root := t.TempDir()
	keep := filepath.Join(root, "keep.bin")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	category.Register(category.Category{
		ID: "test-consent", Group: "system", Title: "Test", Description: "Test-only category.",
		Level: category.Safe, Roots: func() []string { return []string{root} },
	})
	code, _, stderr := run("clean", "--ids", "test-consent", "--apply") // stdin is empty: no consent
	if code != exitUsage || !strings.Contains(stderr, "cancelled") || !strings.Contains(stderr, "Permanently remove") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("file removed without consent")
	}
}

func TestScanJSONContract(t *testing.T) {
	code, out, _ := run("scan", "--json", "--ids", "user-temp")
	if code != exitOK {
		t.Fatalf("exit %d", code)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"schema_version", "generated_at", "elevated", "drives", "categories", "top_paths", "total_reclaimable_bytes"} {
		if _, ok := v[k]; !ok {
			t.Errorf("missing %s", k)
		}
	}
	cat := v["categories"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "group", "title", "description", "level", "requires_admin", "status", "bytes", "items", "paths", "method", "notes"} {
		if _, ok := cat[k]; !ok {
			t.Errorf("category missing %s", k)
		}
	}
}

func TestDryRunReportsWithoutFreeing(t *testing.T) {
	code, out, _ := run("clean", "--ids", "user-temp", "--json")
	if code != exitOK {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(out, "freed_bytes") || !strings.Contains(out, `"applied": false`) {
		t.Fatal(out)
	}
}

func TestCategoriesAndVersion(t *testing.T) {
	if code, out, _ := run("categories", "--json"); code != exitOK || !strings.Contains(out, "user-temp") {
		t.Fatal(code, out)
	}
	if code, out, _ := run("version"); code != exitOK || !strings.HasPrefix(out, "sweep dev") {
		t.Fatal(code, out)
	}
}

func TestHuman(t *testing.T) {
	cases := map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 5153960755: "4.8 GB"}
	for in, want := range cases {
		if got := human(in); got != want {
			t.Errorf("human(%d)=%q want %q", in, got, want)
		}
	}
}
