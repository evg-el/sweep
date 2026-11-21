package category

import (
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const day = 24 * time.Hour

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

func paths(p ...string) func() []string {
	return func() []string {
		out := []string{}
		for _, x := range p {
			if x != "" && filepath.IsAbs(x) {
				out = append(out, x)
			}
		}
		return out
	}
}

// npmCacheDir follows npm's own rule: $npm_config_cache, else the OS default.
func npmCacheDir(def string) string {
	if v := os.Getenv("npm_config_cache"); v != "" {
		return filepath.Join(v, "_cacache")
	}
	return def
}

func init() {
	now := time.Now()
	userTemp(now)
	bin()
	Register(Category{
		ID: "npm-cache", Group: "developer", Title: "npm cache",
		Description: "Downloaded package tarballs. npm re-downloads them on demand.",
		Level:       Safe,
		Roots:       paths(npmCacheDir(npmDefault())),
		Tool:        []string{"npm", "cache", "clean", "--force"},
	})
}
