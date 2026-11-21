// Package safety decides whether a path may be deleted. Every delete goes through Gate.Check.
package safety

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrRefused marks a target that failed the allowlist or denylist check (exit code 3).
var ErrRefused = errors.New("safety refusal")

// Gate holds the rules for one category.
type Gate struct {
	Roots  []string // a target must be strictly inside one of these
	Deny   []string // a target that is, or is inside, one of these is refused...
	Except []string // ...unless a longer Except entry also contains it
}

const sep = string(filepath.Separator)

// norm makes a path comparable: absolute, cleaned, case-folded.
func norm(p string) (string, error) {
	p = platformNorm(p)
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("%w: not an absolute path: %s", ErrRefused, p)
	}
	return strings.ToLower(filepath.Clean(p)), nil
}

func within(p, base string) bool {
	if p == base {
		return true
	}
	if !strings.HasSuffix(base, sep) {
		base += sep
	}
	return strings.HasPrefix(p, base)
}

// longest returns the length of the longest entry that contains p, or -1.
func longest(p string, list []string) int {
	best := -1
	for _, e := range list {
		if n, err := norm(e); err == nil && within(p, n) && len(n) > best {
			best = len(n)
		}
	}
	return best
}

func (g Gate) denied(p string) error {
	if filepath.Dir(p) == p {
		return fmt.Errorf("%w: volume root: %s", ErrRefused, p)
	}
	for _, part := range strings.Split(p, sep) {
		if part == ".git" || strings.HasSuffix(part, ".photoslibrary") {
			return fmt.Errorf("%w: protected folder %q in %s", ErrRefused, part, p)
		}
	}
	if longest(p, g.Deny) > longest(p, g.Except) {
		return fmt.Errorf("%w: denylisted: %s", ErrRefused, p)
	}
	return nil
}

// Check returns nil only if target may be deleted.
func (g Gate) Check(target string) error {
	t, err := norm(target)
	if err != nil {
		return err
	}
	inRoot := false
	for _, r := range g.Roots {
		if rn, err := norm(r); err == nil && t != rn && within(t, rn) {
			inRoot = true
			break
		}
	}
	if !inRoot {
		return fmt.Errorf("%w: outside declared roots: %s", ErrRefused, target)
	}
	return g.denied(t)
}

// CheckRoot refuses a root that is denylisted or is itself a link, so a walk never starts inside protected data.
func (g Gate) CheckRoot(root string) error {
	r, err := norm(root)
	if err != nil {
		return err
	}
	if err := g.denied(r); err != nil {
		return err
	}
	fi, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || isReparse(fi) {
		return fmt.Errorf("%w: root is a link: %s", ErrRefused, root)
	}
	return nil
}

// OldEnough reports whether a file modified at mod is at least minAge old at now.
func OldEnough(mod, now time.Time, minAge time.Duration) bool {
	return now.Sub(mod) >= minAge
}
