package exec

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"

	"github.com/evg-el/sweep/internal/safety"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeProfile builds <tmp>/profile/{cache/..., Documents/precious.txt} with a link from the cache into Documents.
func fakeProfile(t *testing.T) (root, docs string) {
	base := t.TempDir()
	root = filepath.Join(base, "profile", "cache")
	docs = filepath.Join(base, "profile", "Documents")
	write(t, filepath.Join(root, "a.bin"), "aaaa")
	write(t, filepath.Join(root, "sub", "deep", "b.bin"), "bb")
	write(t, filepath.Join(docs, "precious.txt"), "do not delete")
	if err := os.Symlink(docs, filepath.Join(root, "link-to-docs")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	return root, docs
}

func treeHash(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, _ error) error {
		info, _ := d.Info()
		body, _ := os.ReadFile(p)
		lines = append(lines, fmt.Sprintf("%s %v %x", p, info.Mode(), sha256.Sum256(body)))
		return nil
	})
	sort.Strings(lines)
	return fmt.Sprint(lines)
}

func TestApplyRemovesCacheButNeverFollowsLinks(t *testing.T) {
	root, docs := fakeProfile(t)
	gate := safety.Gate{Roots: []string{root}, Deny: []string{docs}}
	res, err := Files("test", root, gate, nil, nil, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Items != 3 || res.Skipped != 0 { // a.bin, b.bin, the link itself
		t.Fatalf("got %+v", res)
	}
	if _, err := os.ReadFile(filepath.Join(docs, "precious.txt")); err != nil {
		t.Fatal("link target was touched:", err)
	}
	left, _ := os.ReadDir(root)
	if len(left) != 0 {
		t.Fatalf("root not emptied: %v", left)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal("root itself must stay:", err)
	}
}

func TestDryRunLeavesFilesystemIdentical(t *testing.T) {
	root, _ := fakeProfile(t)
	parent := filepath.Dir(root)
	before := treeHash(t, parent)
	res, err := Files("test", root, safety.Gate{Roots: []string{root}}, nil, nil, false, nil)
	if err != nil || res.Items != 3 || res.Bytes == 0 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if after := treeHash(t, parent); after != before {
		t.Fatal("dry run changed the filesystem")
	}
}

func TestFilterKeepsRejectedFiles(t *testing.T) {
	root, _ := fakeProfile(t)
	keep := func(p string, d fs.DirEntry) bool { return filepath.Base(p) == "b.bin" || d.IsDir() }
	res, err := Files("test", root, safety.Gate{Roots: []string{root}}, keep, nil, true, nil)
	if err != nil || res.Items != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if _, err := os.Stat(filepath.Join(root, "a.bin")); err != nil {
		t.Fatal("filtered-out file was removed")
	}
}

func TestDeniedPathAbortsWithRefusal(t *testing.T) {
	root, _ := fakeProfile(t)
	gate := safety.Gate{Roots: []string{root}, Deny: []string{filepath.Join(root, "sub")}}
	_, err := Files("test", root, gate, nil, nil, true, nil)
	if !errors.Is(err, safety.ErrRefused) {
		t.Fatalf("want refusal, got %v", err)
	}
}

func TestMissingRoot(t *testing.T) {
	_, err := Files("test", filepath.Join(t.TempDir(), "nope"), safety.Gate{}, nil, nil, false, nil)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("got %v", err)
	}
}

func TestUndeletableFileIsSkippedAndCounted(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions as a normal user")
	}
	root := filepath.Join(t.TempDir(), "cache")
	locked := filepath.Join(root, "locked")
	write(t, filepath.Join(locked, "x.bin"), "x")
	write(t, filepath.Join(root, "ok.bin"), "o")
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	res, err := Files("test", root, safety.Gate{Roots: []string{root}}, nil, nil, true, nil)
	if err != nil || res.Items != 1 || res.Skipped != 1 || len(res.Errors) != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestTool(t *testing.T) {
	if HasTool([]string{"definitely-not-a-tool-xyz"}) {
		t.Fatal("phantom tool")
	}
	if _, err := Tool([]string{"definitely-not-a-tool-xyz"}); !errors.Is(err, ErrToolMissing) {
		t.Fatal(err)
	}
	if !HasTool([]string{"go"}) {
		t.Skip("go not on PATH")
	}
	if out, err := Tool([]string{"go", "version"}); err != nil || out == "" {
		t.Fatal(out, err)
	}
}

func TestProtectedFolderIsSkippedNotFatal(t *testing.T) {
	root := filepath.Join(t.TempDir(), "cache")
	write(t, filepath.Join(root, "src", ".git", "HEAD"), "ref")
	write(t, filepath.Join(root, "wt", ".git"), "gitdir: elsewhere") // .git as a file
	write(t, filepath.Join(root, "ok.bin"), "o")
	res, err := Files("test", root, safety.Gate{Roots: []string{root}}, nil, nil, true, nil)
	if err != nil || res.Items != 1 || res.Skipped != 2 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if _, err := os.Stat(filepath.Join(root, "src", ".git", "HEAD")); err != nil {
		t.Fatal(".git was touched")
	}
}

func TestCustomRemoveIsUsed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "dl")
	write(t, filepath.Join(root, "a.dmg"), "x")
	var moved []string
	trash := func(p string) error { moved = append(moved, p); return nil }
	res, err := Files("test", root, safety.Gate{Roots: []string{root}}, nil, trash, true, nil)
	if err != nil || res.Items != 1 || len(moved) != 1 {
		t.Fatalf("res=%+v moved=%v err=%v", res, moved, err)
	}
	if _, err := os.Stat(filepath.Join(root, "a.dmg")); err != nil {
		t.Fatal("os.Remove used instead of the trash hook")
	}
}
