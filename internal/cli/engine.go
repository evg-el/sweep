package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/evg-el/sweep/internal/audit"
	"github.com/evg-el/sweep/internal/category"
	"github.com/evg-el/sweep/internal/config"
	"github.com/evg-el/sweep/internal/exec"
	"github.com/evg-el/sweep/internal/platform"
	"github.com/evg-el/sweep/internal/safety"
)

// Entry is one category in scan and clean JSON output. Changing it requires bumping schemaVersion.
type Entry struct {
	ID            string   `json:"id"`
	Group         string   `json:"group"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Level         string   `json:"level"`
	RequiresAdmin bool     `json:"requires_admin"`
	Status        string   `json:"status"` // ok, empty, not_found, requires_admin, blocked, error
	Bytes         int64    `json:"bytes"`
	Items         int      `json:"items"`
	Paths         []string `json:"paths"`
	Method        string   `json:"method"`
	Notes         []string `json:"notes"`
	FreedBytes    *int64   `json:"freed_bytes,omitempty"`
	SkippedItems  *int     `json:"skipped_items,omitempty"`
	Errors        []string `json:"errors,omitempty"`
	Breakdown     []Part   `json:"breakdown,omitempty"` // per path, when a category has several (projects, profiles)
}

// Part is the size of one path of a category.
type Part struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

type engine struct {
	deny, except []string
	elevated     bool
	log          *audit.Log
	running      func(names []string) bool // nil means nothing is running
	trash        func(path string) error
}

func newEngine(log *audit.Log) engine {
	d, e := platform.Deny()
	d = append(d, config.Active.ExtraDeny...)
	return engine{deny: d, except: e, elevated: platform.Elevated(), log: log, running: platform.Running, trash: platform.Trash}
}

// run measures c and, with apply, cleans it. The error is non-nil only for a safety refusal.
func (en engine) run(c category.Category, apply bool) (e Entry, err error) {
	e = Entry{
		ID: c.ID, Group: c.Group, Title: c.Title, Description: c.Description, Level: string(c.Level),
		RequiresAdmin: c.RequiresAdmin, Paths: []string{}, Method: c.Method(), Notes: append([]string{}, c.Notes...),
	}
	requested := apply // a clean reports freed_bytes even when nothing could be freed
	apply = apply && c.Level != category.Report
	var freed int64
	var skipped int
	defer func() {
		if requested {
			e.FreedBytes, e.SkippedItems = &freed, &skipped
		}
	}()

	if c.RequiresAdmin && !en.elevated {
		e.Status = "requires_admin"
		return e, nil
	}
	// Checked before Roots: tool categories ask the tool where its cache is.
	if c.Tool != nil && !exec.HasTool(c.Tool) {
		e.Status = "not_found"
		return e, nil
	}
	blocked := len(c.Running) > 0 && en.running != nil && en.running(c.Running)
	if blocked {
		apply = false
	}

	if c.Custom != nil {
		b, n, err := c.Custom.Measure()
		switch {
		case errors.Is(err, exec.ErrToolMissing), errors.Is(err, category.ErrNotFound):
			e.Status = "not_found"
			return e, nil
		case errors.Is(err, category.ErrBlocked):
			e.Status = "blocked"
			e.Notes = append(e.Notes, strings.TrimPrefix(err.Error(), category.ErrBlocked.Error()+"\n"))
			return e, nil
		case err != nil:
			return fail(e, err), nil
		}
		e.Bytes, e.Items = b, n
		if apply && n > 0 {
			if err := c.Custom.Clean(); err != nil {
				en.log.Write(audit.Record{Category: c.ID, Bytes: b, Action: "api", Result: "error", Error: err.Error()})
				return fail(e, err), nil
			}
			en.log.Write(audit.Record{Category: c.ID, Bytes: b, Action: "api", Result: "ok"})
			freed = b
		}
		return status(e), nil
	}

	if c.Roots != nil {
		e.Paths = c.Roots()
	}
	// Files are deleted directly only for file-based categories; tool categories are measured, then the tool cleans.
	walkApply := apply && c.Tool == nil
	remove := os.Remove
	if c.ToTrash {
		// Never fall back to a permanent delete for user files.
		remove = func(string) error { return errors.New("no Trash available") }
		if en.trash != nil {
			remove = en.trash
		}
	}
	if walkApply && c.Before != nil {
		if err := c.Before(); err != nil {
			return fail(e, err), nil
		}
		if c.After != nil {
			defer c.After()
		}
	}
	gate := safety.Gate{Roots: e.Paths, Deny: en.deny, Except: en.except}
	found := 0
	for _, root := range e.Paths {
		r, err := exec.Files(c.ID, root, gate, c.Filter, remove, walkApply, en.log)
		switch {
		case errors.Is(err, exec.ErrRootProtected):
			e.Notes = append(e.Notes, "Skipped protected location: "+root)
			continue
		case errors.Is(err, safety.ErrRefused):
			return fail(e, err), err
		case errors.Is(err, fs.ErrNotExist):
			continue
		case errors.Is(err, fs.ErrPermission):
			found++
			e.Status = "blocked"
			e.Notes = append(e.Notes, platform.BlockedHint)
			continue
		case err != nil:
			return fail(e, err), nil
		}
		found++
		e.Bytes += r.Bytes
		e.Items += r.Items
		if len(e.Paths) > 1 && r.Bytes > 0 {
			e.Breakdown = append(e.Breakdown, Part{root, r.Bytes})
		}
		if c.Tool == nil { // tool categories: the tool decides what to delete, so walk skips are not ours
			skipped += r.Skipped
			e.Errors = append(e.Errors, r.Errors...)
		}
		if walkApply {
			freed += r.Bytes
		}
	}
	if found == 0 {
		e.Status = "not_found"
		return e, nil
	}
	if blocked {
		e.Status = "blocked"
		e.Notes = append(e.Notes, "Quit "+strings.Join(c.Running, " / ")+" first; its cache is in use.")
	}
	if e.Status == "blocked" {
		return e, nil
	}

	if apply && c.Tool != nil && e.Items > 0 {
		before := e.Bytes
		out, err := exec.Tool(c.Tool)
		if err != nil {
			out = strings.TrimSpace(out)
			en.log.Write(audit.Record{Category: c.ID, Bytes: before, Action: "tool", Result: "error", Error: err.Error() + ": " + out})
			if lo := strings.ToLower(out); strings.Contains(lo, "in-use") || strings.Contains(lo, "in use") || strings.Contains(lo, "lock") {
				e.Status = "blocked"
				e.Notes = append(e.Notes, "Another "+c.Tool[0]+" process is using the cache; close it and run the clean again.")
				e.Errors = append(e.Errors, out)
				return e, nil
			}
			return fail(e, fmt.Errorf("%w: %s", err, out)), nil
		}
		after, _ := en.run(c, false)
		freed = before - after.Bytes
		en.log.Write(audit.Record{Category: c.ID, Bytes: freed, Action: "tool", Result: "ok"})
	}
	if apply && c.Tool == nil {
		en.log.Write(audit.Record{Category: c.ID, Bytes: freed, Action: "delete", Result: "summary"})
	}
	return status(e), nil
}

func fail(e Entry, err error) Entry {
	e.Status = "error"
	e.Errors = append(e.Errors, err.Error())
	return e
}

func status(e Entry) Entry {
	if e.Items == 0 {
		e.Status = "empty"
	} else {
		e.Status = "ok"
	}
	return e
}
