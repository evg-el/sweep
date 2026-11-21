package safety

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func abs(parts ...string) string {
	vol := sep
	if runtime.GOOS == "windows" {
		vol = `C:\`
	}
	return filepath.Join(append([]string{vol}, parts...)...)
}

func TestCheck(t *testing.T) {
	g := Gate{
		Roots:  []string{abs("home", "u", "Cache"), abs("sys", "Temp"), "relative/root"},
		Deny:   []string{abs("sys"), abs("home", "u", "Cache", "keep"), "relative/deny"},
		Except: []string{abs("sys", "Temp")},
	}
	ok := []string{
		abs("home", "u", "Cache", "a.bin"),
		abs("home", "u", "Cache", "sub", "b"),
		abs("HOME", "U", "cache", "MixedCase"), // case-folded
		abs("home", "u", "Cache", "sub") + sep, // trailing separator
		abs("sys", "Temp", "x.tmp"),            // except beats a shorter deny
	}
	for _, p := range ok {
		if err := g.Check(p); err != nil {
			t.Errorf("Check(%q) = %v, want nil", p, err)
		}
	}
	refused := []string{
		abs("home", "u", "Cache"),                      // the root itself
		abs("home", "u", "Cache", "..", "Documents"),   // traversal
		abs("home", "u", "CacheEvil", "x"),             // prefix but not inside
		abs("home", "u", "Cache", "keep", "x"),         // longer deny beats root
		abs("home", "u", "Cache", "repo", ".git", "x"), // .git anywhere
		abs("home", "u", "Cache", "P.photoslibrary", "x"),
		abs("sys", "other"),
		abs("elsewhere"),
		"relative/root/x",
	}
	for _, p := range refused {
		if err := g.Check(p); !errors.Is(err, ErrRefused) {
			t.Errorf("Check(%q) = %v, want ErrRefused", p, err)
		}
	}
}

func TestVolumeRootRefused(t *testing.T) {
	g := Gate{Roots: []string{abs()}}
	if err := g.CheckRoot(abs()); !errors.Is(err, ErrRefused) {
		t.Fatalf("volume root: %v", err)
	}
}

func TestCheckRoot(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	link := filepath.Join(dir, "link")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	g := Gate{Deny: []string{filepath.Join(dir, "denied")}}
	if err := g.CheckRoot(real); err != nil {
		t.Errorf("real dir: %v", err)
	}
	if err := g.CheckRoot(filepath.Join(dir, "denied")); !errors.Is(err, ErrRefused) {
		t.Errorf("denied root: %v", err)
	}
	if err := g.CheckRoot(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing root: %v", err)
	}
	if err := g.CheckRoot("relative"); !errors.Is(err, ErrRefused) {
		t.Errorf("relative root: %v", err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if err := g.CheckRoot(link); !errors.Is(err, ErrRefused) {
		t.Errorf("symlinked root: %v", err)
	}
}

func TestOldEnough(t *testing.T) {
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	if OldEnough(now.Add(-(23*time.Hour + 59*time.Minute)), now, day) {
		t.Error("23h59m must be too young")
	}
	if !OldEnough(now.Add(-(24*time.Hour + time.Minute)), now, day) {
		t.Error("24h01m must be old enough")
	}
	if !OldEnough(now, now, 0) {
		t.Error("zero age always passes")
	}
}

func TestPreparedGateMatchesRaw(t *testing.T) {
	raw := Gate{
		Roots:  []string{abs("home", "u", "Cache"), "relative"},
		Deny:   []string{abs("home", "u", "Cache", "keep")},
		Except: []string{abs("home", "u", "Cache", "keep", "ok")},
	}
	prep := raw.Prepare()
	if len(prep.Roots) != 1 {
		t.Fatalf("relative root survived Prepare: %v", prep.Roots)
	}
	for _, p := range []string{
		abs("home", "u", "Cache", "a"),
		abs("home", "u", "Cache", "keep", "x"),
		abs("home", "u", "Cache", "keep", "ok", "y"),
		abs("other"),
	} {
		if (raw.Check(p) == nil) != (prep.Check(p) == nil) {
			t.Errorf("%s: raw=%v prepared=%v", p, raw.Check(p), prep.Check(p))
		}
	}
}

func TestProtected(t *testing.T) {
	for name, want := range map[string]bool{".git": true, ".GIT": true, "Photos Library.photoslibrary": true, "git": false, "cache": false} {
		if Protected(name) != want {
			t.Errorf("Protected(%q) != %v", name, want)
		}
	}
}
