package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func load(t *testing.T, body string) (Config, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

func TestMissingFileIsDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil || c.TempMinAge() != 24*time.Hour || c.NodeModulesMinAge() != 30*24*time.Hour {
		t.Fatalf("%+v %v", c, err)
	}
	if !strings.HasSuffix(Path(), filepath.Join("Sweep", "config.toml")) {
		t.Fatal(Path())
	}
}

func TestLoad(t *testing.T) {
	home, _ := os.UserHomeDir()
	apps := filepath.Join(t.TempDir(), "apps") + string(filepath.Separator)
	c, err := load(t, `
project_roots = ["~/code", '`+apps+`']
temp_min_age_hours = 48
extra_deny = ["~"]
`)
	if err != nil {
		t.Fatal(err)
	}
	if c.ProjectRoots[0] != filepath.Join(home, "code") || c.ProjectRoots[1] != filepath.Clean(apps) ||
		c.ExtraDeny[0] != home || c.TempMinAgeHours != 48 || c.NodeModulesMinAgeDays != 30 {
		t.Fatalf("%+v", c)
	}
}

func TestLoadRejects(t *testing.T) {
	for _, body := range []string{
		`project_root = ["/x"]`,      // typo: unknown key
		`temp_min_age_hours = 0`,     // would disable the age filter
		`extra_deny = ["relative"]`,  // not absolute
		`project_roots = "not list"`, // wrong type
	} {
		if _, err := load(t, body); err == nil {
			t.Errorf("accepted %q", body)
		}
	}
	dir := t.TempDir()
	if _, err := Load(dir); err == nil {
		t.Error("reading a directory must fail")
	}
}
