// Package category holds the registry of cleanup categories.
package category

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// Level is how safe a category is to clean.
type Level string

const (
	Safe   Level = "safe"   // regenerates automatically, no user data
	Review Level = "review" // recoverable but costs something
	Report Level = "report" // size and instructions only; never deleted
)

// Category describes one kind of reclaimable space. Exactly one cleaning method applies:
// Tool (official command), Custom (OS API) or, when both are nil, file-based deletion under Roots.
type Category struct {
	ID, Group, Title, Description string
	Level                         Level
	RequiresAdmin                 bool
	Roots                         func() []string                       // the only places deletion may happen
	Filter                        func(path string, d fs.DirEntry) bool // nil keeps everything
	Tool                          []string                              // argv of the official cleaner
	Custom                        *Custom
	Running                       []string     // process names; cleaning is blocked while any runs
	ToTrash                       bool         // user files go to Trash / Recycle Bin instead of being deleted
	Before                        func() error // runs before a file-based clean (e.g. stop a service)
	After                         func()       // always runs after Before succeeded, even if cleaning failed
	Notes                         []string
}

// Custom is an OS-API category such as the Windows Recycle Bin.
type Custom struct {
	Measure func() (bytes int64, items int, err error)
	Clean   func() error
	Method  string
}

var registry = map[string]Category{}

// Register adds c; it panics on a duplicate or incomplete definition so mistakes fail at startup.
func Register(c Category) {
	if err := validate(c); err != nil {
		panic(err)
	}
	registry[c.ID] = c
}

func validate(c Category) error {
	switch {
	case c.ID == "" || c.Title == "" || c.Description == "" || c.Group == "":
		return fmt.Errorf("category %q: id, group, title and description are required", c.ID)
	case c.Level != Safe && c.Level != Review && c.Level != Report:
		return fmt.Errorf("category %q: bad level %q", c.ID, c.Level)
	case c.Roots == nil && c.Custom == nil:
		return fmt.Errorf("category %q: needs Roots or Custom", c.ID)
	case registry[c.ID].ID != "":
		return fmt.Errorf("category %q: duplicate id", c.ID)
	}
	return nil
}

// All returns every category for this OS, sorted by group then ID.
func All() []Category {
	out := make([]Category, 0, len(registry))
	for _, c := range registry {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Get returns the category with id.
func Get(id string) (Category, bool) {
	c, ok := registry[id]
	return c, ok
}

// Method is the human-readable cleaning method for JSON output.
func (c Category) Method() string {
	switch {
	case c.Level == Report:
		return "report"
	case c.Custom != nil:
		return c.Custom.Method
	case c.Tool != nil:
		return "tool:" + strings.Join(c.Tool, " ")
	}
	return "files"
}
