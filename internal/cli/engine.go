package cli

import (
	"errors"
	"io/fs"

	"sweep/internal/audit"
	"sweep/internal/category"
	"sweep/internal/exec"
	"sweep/internal/platform"
	"sweep/internal/safety"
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
}

type engine struct {
	deny, except []string
	elevated     bool
	log          *audit.Log
}

func newEngine(log *audit.Log) engine {
	d, e := platform.Deny()
	return engine{deny: d, except: e, elevated: platform.Elevated(), log: log}
}

// run measures c and, with apply, cleans it. The error is non-nil only for a safety refusal.
func (en engine) run(c category.Category, apply bool) (e Entry, err error) {
	e = Entry{
		ID: c.ID, Group: c.Group, Title: c.Title, Description: c.Description, Level: string(c.Level),
		RequiresAdmin: c.RequiresAdmin, Paths: []string{}, Method: c.Method(), Notes: append([]string{}, c.Notes...),
	}
	if c.Roots != nil {
		e.Paths = c.Roots()
	}
	apply = apply && c.Level != category.Report
	var freed int64
	var skipped int
	defer func() {
		if apply {
			e.FreedBytes, e.SkippedItems = &freed, &skipped
		}
	}()

	if c.RequiresAdmin && !en.elevated {
		e.Status = "requires_admin"
		return e, nil
	}

	if c.Custom != nil {
		b, n, err := c.Custom.Measure()
		if err != nil {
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

	if c.Tool != nil && !exec.HasTool(c.Tool) {
		e.Status = "not_found"
		e.Notes = append(e.Notes, c.Tool[0]+" is not installed")
		return e, nil
	}

	// Files are deleted directly only for file-based categories; tool categories are measured, then the tool cleans.
	walkApply := apply && c.Tool == nil
	gate := safety.Gate{Roots: e.Paths, Deny: en.deny, Except: en.except}
	found := 0
	for _, root := range e.Paths {
		r, err := exec.Files(c.ID, root, gate, c.Filter, walkApply, en.log)
		switch {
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
		skipped += r.Skipped
		e.Errors = append(e.Errors, r.Errors...)
		if walkApply {
			freed += r.Bytes
		}
	}
	if found == 0 {
		e.Status = "not_found"
		return e, nil
	}
	if e.Status == "blocked" {
		return e, nil
	}

	if apply && c.Tool != nil && e.Items > 0 {
		before := e.Bytes
		out, err := exec.Tool(c.Tool)
		if err != nil {
			en.log.Write(audit.Record{Category: c.ID, Bytes: before, Action: "tool", Result: "error", Error: err.Error() + ": " + out})
			return fail(e, err), nil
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
