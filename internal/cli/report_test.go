package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/evg-el/sweep/internal/category"
	"github.com/evg-el/sweep/internal/knowledge"
)

func TestKnowledgeCategoriesExist(t *testing.T) {
	for _, r := range knowledge.Rules {
		if r.CategoryID == "" || (r.OS != "" && r.OS != runtime.GOOS) {
			continue
		}
		if _, ok := category.Get(r.CategoryID); !ok {
			t.Errorf("rule %s points at unknown category %s", r.Pattern, r.CategoryID)
		}
	}
}

func TestUnknownIsNeverCleanable(t *testing.T) {
	f := explain("/definitely/unknown/place", 10, 100)
	if f.Kind != knowledge.Unknown || f.CategoryID != "" || f.Level != "" {
		t.Fatalf("%+v", f)
	}
}

func fakeSizes(root string) (map[string]int64, int64) {
	return map[string]int64{
		filepath.Join(root, "big"):          800,
		filepath.Join(root, "big", "inner"): 700,
		filepath.Join(root, "tiny"):         1,
	}, 1000
}

func TestBuildTreeMergesSmallFolders(t *testing.T) {
	root := filepath.FromSlash("/r")
	sizes, total := fakeSizes(root)
	tree := buildTree(root, total, sizes, 10_000) // 0.1% of drive = 10 bytes
	if len(tree.Kids) != 2 || tree.Kids[0].Name != "big" || tree.Kids[1].Kind != "other" || tree.Kids[1].Bytes != 200 {
		t.Fatalf("%+v", tree.Kids)
	}
	if len(tree.Kids[0].Kids) != 2 || tree.Kids[0].Kids[1].Bytes != 100 {
		t.Fatalf("inner other missing: %+v", tree.Kids[0].Kids)
	}
	if f := findings(root, sizes, 10_000, 2); len(f) != 2 || f[0].Path != filepath.Join(root, "big") {
		t.Fatalf("%+v", f)
	}
}

func TestReportIsOfflineAndEscaped(t *testing.T) {
	root := filepath.FromSlash("/r")
	sizes, total := fakeSizes(root)
	sizes[filepath.Join(root, "</script><img src=x>")] = 50
	var buf bytes.Buffer
	data := reportData{Root: buildTree(root, total, sizes, 1000), Findings: findings(root, sizes, 1000, 15)}
	if err := renderReport(&buf, data); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	if strings.Count(html, "</script>") != 2 {
		t.Fatal("folder name escaped the data script")
	}
	if regexp.MustCompile(`(?i)(src|href)\s*=\s*["']?\s*(https?:)?//`).MatchString(html) || strings.Contains(html, "fetch(") {
		t.Fatal("report references the network")
	}
	if buf.Len() > 2<<20 {
		t.Fatalf("report is %d bytes", buf.Len())
	}
}

func TestReportCommand(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "x", "f"), make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "sub", "r.html")
	if code, stdout, _ := run("report", "--path", root, "--out", out); code != exitOK || strings.TrimSpace(stdout) != out {
		t.Fatal(code, stdout)
	}
	if b, err := os.ReadFile(out); err != nil || !strings.Contains(string(b), `"findings"`) {
		t.Fatal(err)
	}
	if code, _, _ := run("report", "--path", filepath.Join(root, "missing"), "--out", out); code != exitUsage {
		t.Fatal("missing path accepted")
	}
}

func TestTreeAndBar(t *testing.T) {
	if bar(0, 100) != "" || bar(1, 0) != "" || bar(1, 1_000_000) != "▏" || bar(100, 100) != strings.Repeat("█", barCells) {
		t.Fatal("bar")
	}
	root := filepath.FromSlash("/r")
	sizes, total := fakeSizes(root)
	var buf bytes.Buffer
	renderTree(&buf, root, total, sizes)
	out := buf.String()
	if !strings.Contains(out, "└─ big") || !strings.Contains(out, "   └─ inner") || strings.Contains(out, "tiny") {
		t.Fatalf("tree:\n%s", out)
	}
	if code, o, _ := run("top", "--tree", "--path", t.TempDir()); code != exitOK || o == "" {
		t.Fatal(code)
	}
}
