package category

import (
	"errors"
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	sweepexec "sweep/internal/exec"
)

const day = 24 * time.Hour

// ErrBlocked means the category exists but cannot be measured right now (e.g. Docker is not running).
var ErrBlocked = errors.New("blocked")

// regularOrDir keeps files, dirs and links; sockets, pipes and devices belong to running processes.
func regularOrDir(_ string, d fs.DirEntry) bool {
	t := d.Type()
	return t.IsRegular() || t.IsDir() || t&fs.ModeSymlink != 0
}

// olderThan wraps a filter with the age rule; now is fixed per run so a scan and a clean agree.
func olderThan(age time.Duration, now time.Time, next func(string, fs.DirEntry) bool) func(string, fs.DirEntry) bool {
	return func(path string, d fs.DirEntry) bool {
		if next != nil && !next(path, d) {
			return false
		}
		info, err := d.Info()
		return err == nil && now.Sub(info.ModTime()) >= age
	}
}

// valid drops empty and relative roots, so a missing env var or tool answer never becomes "the current dir".
func valid(p ...string) []string {
	out := []string{}
	for _, x := range p {
		if x != "" && filepath.IsAbs(x) {
			out = append(out, filepath.Clean(x))
		}
	}
	return out
}

func fixed(p ...string) func() []string { return func() []string { return valid(p...) } }

func home(parts ...string) string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return ""
	}
	return filepath.Join(append([]string{h}, parts...)...)
}

// envOr returns $key joined with parts, or def when the variable is unset.
func envOr(key, def string, parts ...string) string {
	if v := os.Getenv(key); v != "" {
		return filepath.Join(append([]string{v}, parts...)...)
	}
	return def
}

// globDirs expands patterns into existing paths (profiles of a browser, for example).
func globDirs(patterns ...string) []string {
	var out []string
	for _, p := range patterns {
		m, _ := filepath.Glob(p)
		out = append(out, m...)
	}
	return valid(out...)
}

// toolDir asks a tool where its cache lives, e.g. `go env GOCACHE`; "" if it cannot answer.
func toolDir(argv ...string) string {
	out, err := osexec.Command(argv[0], argv[1:]...).Output()
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func firstTool(names ...string) string {
	for _, n := range names {
		if _, err := osexec.LookPath(n); err == nil {
			return n
		}
	}
	return names[0]
}

// topLevelOnly keeps direct children of root accepted by next; deeper entries are left alone.
func topLevelOnly(root string, next func(string, fs.DirEntry) bool) func(string, fs.DirEntry) bool {
	return func(path string, d fs.DirEntry) bool {
		return filepath.Dir(path) == root && next(path, d)
	}
}

func hasExt(exts ...string) func(string, fs.DirEntry) bool {
	return func(path string, d fs.DirEntry) bool {
		if !d.Type().IsRegular() {
			return false
		}
		e := strings.ToLower(filepath.Ext(path))
		for _, x := range exts {
			if e == x {
				return true
			}
		}
		return false
	}
}

func oldInstallers(now time.Time, exts ...string) {
	dl := home("Downloads")
	Register(Category{
		ID: "old-installers", Group: "user", Title: "Old installers in Downloads",
		Description: "Installer and archive files (" + strings.Join(exts, ", ") + ") in Downloads not changed for 90 days. They go to the Trash, not deleted.",
		Level:       Review,
		Roots:       fixed(dl),
		Filter:      topLevelOnly(dl, olderThan(90*day, now, hasExt(exts...))),
		ToTrash:     true,
	})
}

// parseDockerSize reads docker's SI sizes such as "1.25GB" or "512kB (40%)".
func parseDockerSize(s string) int64 {
	s = strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), " ", 2)[0])
	mult := map[string]float64{"TB": 1e12, "GB": 1e9, "MB": 1e6, "kB": 1e3, "KB": 1e3, "B": 1}
	for _, u := range []string{"TB", "GB", "MB", "kB", "KB", "B"} {
		if strings.HasSuffix(s, u) {
			f, err := strconv.ParseFloat(strings.TrimSuffix(s, u), 64)
			if err != nil {
				return 0
			}
			return int64(f * mult[u])
		}
	}
	return 0
}

func docker() {
	Register(Category{
		ID: "docker", Group: "developer", Title: "Docker unused data",
		Description: "Dangling images, stopped containers and build cache. Volumes are never touched.",
		Level:       Review,
		Notes:       []string{"Docker re-pulls images and rebuilds layers when you need them again."},
		Custom: &Custom{
			Method: "tool:docker system prune -f",
			Measure: func() (int64, int, error) {
				if _, err := osexec.LookPath("docker"); err != nil {
					return 0, 0, sweepexec.ErrToolMissing
				}
				out, err := osexec.Command("docker", "system", "df", "--format", "{{.Reclaimable}}").Output()
				if err != nil {
					return 0, 0, errors.Join(ErrBlocked, errors.New("docker is not running; start Docker Desktop to measure"))
				}
				var total int64
				items := 0
				for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					if b := parseDockerSize(line); b > 0 {
						total += b
						items++
					}
				}
				return total, items, nil
			},
			Clean: func() error {
				// --volumes is deliberately absent: volumes hold user data.
				return osexec.Command("docker", "system", "prune", "-f").Run()
			},
		},
	})
}

func init() {
	now := time.Now()
	userTemp(now)
	bin()
	platformCategories(now)
	docker()

	tool := func(id, title, desc string, level Level, clean []string, where func() []string, notes ...string) {
		Register(Category{ID: id, Group: "developer", Title: title, Description: desc, Level: level, Tool: clean, Roots: where, Notes: notes})
	}
	tool("npm-cache", "npm cache", "Downloaded package tarballs. npm re-downloads them on demand.", Safe,
		[]string{"npm", "cache", "clean", "--force"},
		func() []string { return valid(envOr("npm_config_cache", npmDefault(), "_cacache")) })
	tool("yarn-cache", "Yarn cache", "Packages Yarn downloaded. Re-downloaded on the next install.", Safe,
		[]string{"yarn", "cache", "clean"}, func() []string { return valid(toolDir("yarn", "cache", "dir")) })
	tool("pnpm-store", "pnpm store", "pnpm's shared package store. Prune removes only packages no project uses.", Safe,
		[]string{"pnpm", "store", "prune"}, func() []string { return valid(toolDir("pnpm", "store", "path")) },
		"Size is the whole store; prune frees only the unreferenced part.")
	pip := firstTool("pip", "pip3")
	tool("pip-cache", "pip cache", "Wheels and downloads pip cached. Re-downloaded when needed.", Safe,
		[]string{pip, "cache", "purge"}, func() []string { return valid(toolDir(pip, "cache", "dir")) })
	tool("go-build-cache", "Go build cache", "Compiled Go packages. Go rebuilds them on the next build.", Safe,
		[]string{"go", "clean", "-cache"}, func() []string { return valid(toolDir("go", "env", "GOCACHE")) })
	tool("go-mod-cache", "Go module cache", "Downloaded Go modules.", Review,
		[]string{"go", "clean", "-modcache"}, func() []string { return valid(toolDir("go", "env", "GOMODCACHE")) },
		"Every Go project re-downloads its modules on the next build.")

	file := func(id, title, desc string, level Level, where func() []string, notes ...string) {
		Register(Category{ID: id, Group: "developer", Title: title, Description: desc, Level: level, Roots: where, Notes: notes})
	}
	file("cargo-cache", "Cargo registry cache", "Downloaded crate archives. Cargo re-downloads them on demand.", Safe,
		func() []string { return valid(envOr("CARGO_HOME", home(".cargo"), "registry", "cache")) })
	file("gradle-cache", "Gradle caches", "Gradle dependencies and build caches.", Review,
		func() []string { return valid(envOr("GRADLE_USER_HOME", home(".gradle"), "caches")) },
		"Gradle re-downloads dependencies on the next build.")
	file("maven-repo", "Maven local repository", "Artifacts Maven downloaded.", Review,
		fixed(home(".m2", "repository")), "Maven re-downloads dependencies on the next build.")
}
