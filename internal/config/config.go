// Package config loads config.toml. A missing file means defaults.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Config is the user-editable settings file.
type Config struct {
	ProjectRoots          []string `toml:"project_roots"`             // searched for node_modules
	TempMinAgeHours       int      `toml:"temp_min_age_hours"`        // temp files younger than this are kept
	NodeModulesMinAgeDays int      `toml:"node_modules_min_age_days"` // projects touched more recently are kept
	ExtraDeny             []string `toml:"extra_deny"`                // paths Sweep must never touch
}

// Defaults match the spec.
func Defaults() Config {
	return Config{ProjectRoots: []string{}, TempMinAgeHours: 24, NodeModulesMinAgeDays: 30, ExtraDeny: []string{}}
}

// Active is what categories read at scan time; the CLI replaces it after Load.
var Active = Defaults()

// Path is <user config dir>/Sweep/config.toml: ~/Library/Application Support on macOS, %APPDATA% on Windows.
func Path() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Sweep", "config.toml")
}

// TempMinAge is the age filter for temp categories.
func (c Config) TempMinAge() time.Duration { return time.Duration(c.TempMinAgeHours) * time.Hour }

// NodeModulesMinAge is how long a project must be untouched before its node_modules is offered.
func (c Config) NodeModulesMinAge() time.Duration {
	return time.Duration(c.NodeModulesMinAgeDays) * 24 * time.Hour
}

// Load reads path. Unknown keys are errors, so a typo never silently disables a safety setting.
func Load(path string) (Config, error) {
	c := Defaults()
	body, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	dec := toml.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if c.TempMinAgeHours < 1 || c.NodeModulesMinAgeDays < 1 {
		return c, fmt.Errorf("%s: temp_min_age_hours and node_modules_min_age_days must be at least 1", path)
	}
	for _, list := range []*[]string{&c.ProjectRoots, &c.ExtraDeny} {
		for i, p := range *list {
			p = expand(p)
			if !filepath.IsAbs(p) {
				return c, fmt.Errorf("%s: %q is not an absolute path", path, (*list)[i])
			}
			(*list)[i] = filepath.Clean(p)
		}
	}
	return c, nil
}

func expand(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return p
}
