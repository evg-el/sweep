package category

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBuiltinsAreComplete(t *testing.T) {
	all := All()
	if len(all) < 3 {
		t.Fatalf("expected the M1 categories, got %d", len(all))
	}
	seen := map[string]bool{}
	for _, c := range all {
		if seen[c.ID] {
			t.Errorf("duplicate %s", c.ID)
		}
		seen[c.ID] = true
		if c.Roots == nil && c.Custom == nil {
			t.Errorf("%s has no cleaning method", c.ID)
		}
		if c.Method() == "" {
			t.Errorf("%s has no method label", c.ID)
		}
	}
	for _, id := range []string{"user-temp", "npm-cache"} {
		if _, ok := Get(id); !ok {
			t.Errorf("missing %s", id)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := Category{ID: "x-test", Group: "g", Title: "t", Description: "d", Level: Safe, Roots: fixed()}
	if err := validate(ok); err != nil {
		t.Fatal(err)
	}
	bad := []Category{
		{},
		{ID: "x", Group: "g", Title: "t", Description: "d", Level: "maybe", Roots: fixed()},
		{ID: "x", Group: "g", Title: "t", Description: "d", Level: Safe},
		{ID: "user-temp", Group: "g", Title: "t", Description: "d", Level: Safe, Roots: fixed()},
	}
	for _, c := range bad {
		if validate(c) == nil {
			t.Errorf("validate(%+v) passed", c)
		}
	}
}

func TestMethod(t *testing.T) {
	cases := map[string]Category{
		"report":               {Level: Report, Tool: []string{"x"}},
		"api:x":                {Level: Safe, Custom: &Custom{Method: "api:x"}},
		"tool:npm cache clean": {Level: Safe, Tool: []string{"npm", "cache", "clean"}},
		"files":                {Level: Safe},
	}
	for want, c := range cases {
		if got := c.Method(); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestOlderThanAndPaths(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "f")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	now := time.Now()
	if olderThan(days(1), now, regularOrDir)(f, entries[0]) {
		t.Error("fresh file passed the 24h filter")
	}
	if !olderThan(days(1), now.Add(25*time.Hour), regularOrDir)(f, entries[0]) {
		t.Error("old file rejected")
	}
	if got := valid("", "relative", dir); len(got) != 1 || got[0] != dir {
		t.Errorf("valid kept invalid roots: %v", got)
	}
	t.Setenv("SWEEP_TEST_DIR", dir)
	if envOr("SWEEP_TEST_DIR", "def", "x") != filepath.Join(dir, "x") || envOr("SWEEP_TEST_UNSET", "def") != "def" {
		t.Error("envOr")
	}
}

func TestHelpers(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.dmg", "b.TXT", "sub/c.dmg"} {
		p := filepath.Join(dir, n)
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	keep := topLevelOnly(dir, hasExt(".dmg"))
	got := map[string]bool{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, _ error) error {
		if p != dir && keep(p, d) {
			got[filepath.Base(p)] = true
		}
		return nil
	})
	if len(got) != 1 || !got["a.dmg"] {
		t.Errorf("topLevelOnly(hasExt) kept %v", got)
	}
	if g := globDirs(filepath.Join(dir, "*", "c.dmg")); len(g) != 1 {
		t.Errorf("globDirs %v", g)
	}
	if toolDir("definitely-not-a-tool-xyz") != "" || firstTool("definitely-not-a-tool-xyz", "go") != "go" ||
		firstTool("definitely-not-a-tool-xyz") != "definitely-not-a-tool-xyz" {
		t.Error("tool helpers")
	}
	if d := toolDir("go", "env", "GOROOT"); !filepath.IsAbs(d) {
		t.Errorf("toolDir(go env GOROOT) = %q", d)
	}
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{"1.5GB (40%)": 1_500_000_000, "512kB": 512_000, "0B": 0, "3MB": 3_000_000, "2TB": 2e12, "x": 0, "abcGB": 0}
	for in, want := range cases {
		if got := parseSize(in, 1000); got != want {
			t.Errorf("parseSize(%q)=%d want %d", in, got, want)
		}
	}
	if got := parseSize("2.00 GB (1%)", 1024); got != 2<<30 {
		t.Errorf("binary GB: %d", got)
	}
}

func TestFileReport(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "disk.img")
	if err := os.WriteFile(f, make([]byte, 8192), 0o600); err != nil {
		t.Fatal(err)
	}
	b, n, err := fileReport(func() []string { return []string{f, filepath.Join(dir, "missing")} }).Measure()
	if err != nil || n != 1 || b < 8192 {
		t.Fatalf("b=%d n=%d err=%v", b, n, err)
	}
	if _, _, err := fileReport(func() []string { return nil }).Measure(); err != ErrNotFound {
		t.Fatalf("empty: %v", err)
	}
}

func TestFindNodeModules(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	old := now.Add(-60 * day)
	mk := func(rel string, mod time.Time) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	mk("stale/package.json", old)
	mk("stale/node_modules/a/index.js", now)       // node_modules itself may be fresh
	mk("stale/node_modules/b/node_modules/c", now) // nested: reported once, not descended
	mk("fresh/package.json", now)
	mk("fresh/node_modules/a/index.js", now)
	mk(".hidden/p/package.json", old)
	mk(".hidden/p/node_modules/x", now)
	for _, d := range []string{"stale", "fresh", ".hidden/p"} {
		_ = os.Chtimes(filepath.Join(root, d), old, old) // dir mtimes changed when node_modules was created
	}
	got := findNodeModules([]string{root, filepath.Join(root, "missing")}, 30*day, now)
	if len(got) != 1 || got[0] != filepath.Join(root, "stale", "node_modules") {
		t.Fatalf("got %v", got)
	}
	if projectAge(filepath.Join(root, "missing"), now) != 0 {
		t.Error("missing project must count as fresh")
	}
}
