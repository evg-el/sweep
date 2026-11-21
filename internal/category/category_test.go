package category

import (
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
	ok := Category{ID: "x-test", Group: "g", Title: "t", Description: "d", Level: Safe, Roots: paths()}
	if err := validate(ok); err != nil {
		t.Fatal(err)
	}
	bad := []Category{
		{},
		{ID: "x", Group: "g", Title: "t", Description: "d", Level: "maybe", Roots: paths()},
		{ID: "x", Group: "g", Title: "t", Description: "d", Level: Safe},
		{ID: "user-temp", Group: "g", Title: "t", Description: "d", Level: Safe, Roots: paths()},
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
	if olderThan(day, now, regularOrDir)(f, entries[0]) {
		t.Error("fresh file passed the 24h filter")
	}
	if !olderThan(day, now.Add(25*time.Hour), regularOrDir)(f, entries[0]) {
		t.Error("old file rejected")
	}
	if got := paths("", "relative", dir)(); len(got) != 1 || got[0] != dir {
		t.Errorf("paths kept invalid roots: %v", got)
	}
	t.Setenv("npm_config_cache", dir)
	if npmCacheDir("def") != filepath.Join(dir, "_cacache") {
		t.Error("npm_config_cache ignored")
	}
}
