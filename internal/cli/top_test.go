package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSizeTree(t *testing.T) {
	root := t.TempDir()
	put := func(rel string, size int) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("a/b/c/big.bin", 64<<10)
	put("a/small.bin", 4<<10)
	put("top.bin", 4<<10)
	_ = os.Symlink(filepath.Join(root, "a"), filepath.Join(root, "link")) // must not be followed

	sizes, total, skipped, err := sizeTree(root, 2)
	if err != nil || skipped != 0 {
		t.Fatal(err, skipped)
	}
	a, ab := sizes[filepath.Join(root, "a")], sizes[filepath.Join(root, "a", "b")]
	if a <= ab || ab < 64<<10 || total < a {
		t.Fatalf("a=%d a/b=%d total=%d", a, ab, total)
	}
	if _, deeper := sizes[filepath.Join(root, "a", "b", "c")]; deeper {
		t.Fatal("depth 2 exceeded")
	}
	if _, linked := sizes[filepath.Join(root, "link")]; linked {
		t.Fatal("followed a symlink")
	}
	if _, _, _, err := sizeTree(filepath.Join(root, "missing"), 2); err == nil {
		t.Fatal("missing root accepted")
	}
}

func TestTopCommand(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "x", "f"), make([]byte, 8192), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("top", "--path", root, "--json", "-n", "1")
	var v topOutput
	if code != exitOK || json.Unmarshal([]byte(out), &v) != nil || len(v.Folders) != 1 || v.Folders[0].Path != filepath.Join(root, "x") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if code, out, _ := run("top", "--path", root); code != exitOK || out == "" {
		t.Fatal(code)
	}
	if code, _, _ := run("top", "--depth", "0"); code != exitUsage {
		t.Fatal("depth 0 accepted")
	}
	if code, _, _ := run("top", "--path", filepath.Join(root, "missing")); code != exitUsage {
		t.Fatal("missing path accepted")
	}
}
