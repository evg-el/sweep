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

	"github.com/evg-el/sweep/internal/config"
	sweepexec "github.com/evg-el/sweep/internal/exec"
	"github.com/evg-el/sweep/internal/platform"
)

const day = 24 * time.Hour

// ErrNotFound means nothing of this category exists on this machine.
var ErrNotFound = errors.New("not found")

// ErrBlocked means the category exists but cannot be measured right now (e.g. Docker is not running).
var ErrBlocked = errors.New("blocked")

// regularOrDir keeps files, dirs and links; sockets, pipes and devices belong to running processes.
func regularOrDir(_ string, d fs.DirEntry) bool {
	t := d.Type()
	return t.IsRegular() || t.IsDir() || t&fs.ModeSymlink != 0
}

// olderThan wraps a filter with the age rule; now is fixed per run so a scan and a clean agree.
// age is read on every call, so values from config.toml apply.
func olderThan(age func() time.Duration, now time.Time, next func(string, fs.DirEntry) bool) func(string, fs.DirEntry) bool {
	return func(path string, d fs.DirEntry) bool {
		if next != nil && !next(path, d) {
			return false
		}
		info, err := d.Info()
		return err == nil && now.Sub(info.ModTime()) >= age()
	}
}

func days(n int) func() time.Duration { return func() time.Duration { return time.Duration(n) * day } }

func tempAge() time.Duration { return config.Active.TempMinAge() }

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
		Filter:      topLevelOnly(dl, olderThan(days(90), now, hasExt(exts...))),
		ToTrash:     true,
	})
}

// parseSize reads sizes such as "1.25GB", "512kB (40%)" or "2.1 GB"; base is 1000 (docker) or 1024 (Windows tools).
func parseSize(s string, base float64) int64 {
	s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
	if i := strings.Index(s, "("); i >= 0 {
		s = s[:i]
	}
	mult := map[string]float64{"TB": base * base * base * base, "GB": base * base * base, "MB": base * base, "kB": base, "KB": base, "B": 1}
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

// fileReport measures single files the user must deal with themselves (report level).
func fileReport(files func() []string) *Custom {
	return &Custom{Method: "report", Measure: func() (int64, int, error) {
		var total int64
		n := 0
		for _, f := range files() {
			fi, err := os.Lstat(f)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				continue
			case errors.Is(err, fs.ErrPermission):
				return 0, 0, errors.Join(ErrBlocked, errors.New(strings.TrimSuffix(platform.BlockedHint, ".")))
			case err != nil:
				return 0, 0, err
			}
			total += platform.Allocated(fi)
			n++
		}
		if n == 0 {
			return 0, 0, ErrNotFound
		}
		return total, n, nil
	}}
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
					if b := parseSize(line, 1000); b > 0 {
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

// findNodeModules returns node_modules folders under roots whose project was not touched for minAge.
// shortcut: searches 6 levels deep; raise maxDepth if monorepos nest deeper.
func findNodeModules(roots []string, minAge time.Duration, now time.Time) []string {
	const maxDepth = 6
	out := []string{}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			if strings.Count(rel, string(filepath.Separator)) >= maxDepth {
				return filepath.SkipDir
			}
			name := d.Name()
			if name == "node_modules" {
				if projectAge(filepath.Dir(path), now) >= minAge {
					out = append(out, path)
				}
				return filepath.SkipDir
			}
			if path != root && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		})
	}
	return valid(out...)
}

// projectAge is the time since anything at the top of the project (other than node_modules) changed.
func projectAge(project string, now time.Time) time.Duration {
	entries, err := os.ReadDir(project)
	if err != nil {
		return 0
	}
	var newest time.Time
	for _, e := range entries {
		if e.Name() == "node_modules" {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	}
	return now.Sub(newest)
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
	tool("uv-cache", "uv cache", "Python packages and interpreters uv downloaded. Re-downloaded when a project needs them.", Safe,
		[]string{"uv", "cache", "clean"}, func() []string { return valid(toolDir("uv", "cache", "dir")) })
	tool("go-build-cache", "Go build cache", "Compiled Go packages. Go rebuilds them on the next build.", Safe,
		[]string{"go", "clean", "-cache"}, func() []string { return valid(toolDir("go", "env", "GOCACHE")) })
	tool("go-mod-cache", "Go module cache", "Downloaded Go modules.", Review,
		[]string{"go", "clean", "-modcache"}, func() []string { return valid(toolDir("go", "env", "GOMODCACHE")) },
		"Every Go project re-downloads its modules on the next build.")

	Register(Category{
		ID: "node-modules", Group: "developer", Title: "Stale node_modules",
		Description: "node_modules of projects you have not touched for 30+ days (set project_roots in config.toml first). npm install brings them back.",
		Level:       Review,
		Roots: func() []string {
			return findNodeModules(config.Active.ProjectRoots, config.Active.NodeModulesMinAge(), now)
		},
		Notes: []string{"Searches project_roots from " + config.Path() + "; nothing is searched until you set it."},
	})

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
