// Package exec measures and deletes files under a category's roots, and runs official cleaner tools.
package exec

import (
	"errors"
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"

	"github.com/evg-el/sweep/internal/audit"
	"github.com/evg-el/sweep/internal/safety"
)

// Result is what a walk found or removed.
type Result struct {
	Bytes   int64    // bytes matched (dry run) or freed (apply)
	Items   int      // files matched or removed
	Skipped int      // locked, permission denied, vanished
	Errors  []string // first few skip reasons
}

const maxErrors = 10

func (r *Result) skip(path string, err error) {
	r.Skipped++
	if len(r.Errors) < maxErrors {
		r.Errors = append(r.Errors, path+": "+err.Error())
	}
}

// Files walks root without following links. Every entry that keep accepts is counted and,
// with apply, passed to remove (os.Remove if nil) after gate.Check. A refused path aborts the walk with safety.ErrRefused.
func Files(category, root string, gate safety.Gate, keep func(string, fs.DirEntry) bool, remove func(string) error, apply bool, log *audit.Log) (Result, error) {
	if remove == nil {
		remove = os.Remove
	}
	var res Result
	if err := gate.CheckRoot(root); err != nil {
		if errors.Is(err, safety.ErrRefused) {
			return res, errors.Join(ErrRootProtected, err)
		}
		return res, err
	}
	gate = gate.Prepare()
	var dirs []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			res.skip(path, err)
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if path == root {
			return nil
		}
		if safety.Protected(d.Name()) { // a .git folder, or the .git file of a worktree or tool cache
			res.skip(path, errors.New("protected, left untouched"))
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if keep != nil && !keep(path, d) {
			return nil
		}
		if err := gate.Check(path); err != nil {
			log.Write(audit.Record{Category: category, Path: path, Action: "delete", Result: "refused", Error: err.Error()})
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		info, err := d.Info()
		if err != nil {
			res.skip(path, err)
			return nil
		}
		size := info.Size()
		if apply {
			if err := remove(path); err != nil {
				res.skip(path, err)
				log.Write(audit.Record{Category: category, Path: path, Bytes: size, Action: "delete", Result: "skipped", Error: err.Error()})
				return nil
			}
			log.Write(audit.Record{Category: category, Path: path, Bytes: size, Action: "delete", Result: "ok"})
		}
		res.Bytes += size
		res.Items++
		return nil
	})
	if apply {
		// Deepest first; os.Remove fails on a non-empty dir, which is the point.
		for i := len(dirs) - 1; i >= 0; i-- {
			_ = os.Remove(dirs[i])
		}
	}
	return res, err
}

// ErrRootProtected means a whole root is denylisted or a link; the caller skips it.
var ErrRootProtected = errors.New("protected location, skipped")

// ErrToolMissing means the category's tool is not on PATH.
var ErrToolMissing = errors.New("tool not found on PATH")

// Tool runs argv and returns its combined output.
func Tool(argv []string) (string, error) {
	path, err := osexec.LookPath(argv[0])
	if err != nil {
		return "", ErrToolMissing
	}
	cmd := osexec.Command(path, argv[1:]...)
	// shortcut: uv otherwise waits 300 s for a busy cache lock; other tools ignore this variable.
	cmd.Env = append(os.Environ(), "UV_LOCK_TIMEOUT=10")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// HasTool reports whether argv[0] is on PATH.
func HasTool(argv []string) bool {
	_, err := osexec.LookPath(argv[0])
	return err == nil
}
