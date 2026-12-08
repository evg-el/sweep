package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"sync"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/evg-el/sweep/internal/category"
	"github.com/evg-el/sweep/internal/knowledge"
	"github.com/evg-el/sweep/internal/platform"
)

// Folder is one row of `sweep top` and of scan's top_paths, explained by the knowledge base.
type Folder struct {
	Path         string  `json:"path"`
	Bytes        int64   `json:"bytes"`
	ShareOfDrive float64 `json:"share_of_drive"`
	Kind         string  `json:"kind"` // cache, system, user data, app, unknown
	Title        string  `json:"title,omitempty"`
	Explanation  string  `json:"explanation,omitempty"`
	Action       string  `json:"action,omitempty"`
	CategoryID   string  `json:"category_id,omitempty"` // set only when a sweep category can clean it
	Level        string  `json:"level,omitempty"`
}

// explain describes path. An unknown path never gets a category, so it is never offered for cleaning;
// a path inside a known folder keeps the category only when that folder is a cache.
func explain(path string, bytes int64, drive uint64) Folder {
	m := knowledge.Explain(path)
	f := Folder{Path: path, Bytes: bytes, Kind: m.Kind, Title: m.Title, Explanation: m.Explanation, Action: m.Action}
	if drive > 0 {
		f.ShareOfDrive = float64(bytes) / float64(drive)
	}
	if m.Kind != knowledge.Unknown && (!m.Inherited || m.Kind == knowledge.Cache) {
		if c, ok := category.Get(m.CategoryID); ok {
			f.CategoryID, f.Level = c.ID, string(c.Level)
		}
	}
	return f
}

func driveSize() (total, used uint64) {
	if d := platform.Drives(); len(d) > 0 {
		return d[0].TotalBytes, d[0].TotalBytes - d[0].FreeBytes
	}
	return 0, 0
}

// largest measures path and returns the n largest folders up to depth, explained.
func largest(path string, depth, n int) (topOutput, map[string]int64, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return topOutput{}, nil, err
	}
	sizes, total, skipped, err := sizeTree(abs, depth)
	if err != nil {
		return topOutput{}, nil, err
	}
	drive, _ := driveSize()
	out := topOutput{SchemaVersion: schemaVersion, Path: abs, TotalBytes: total, Skipped: skipped, Folders: []Folder{}}
	type kv struct {
		p string
		b int64
	}
	all := make([]kv, 0, len(sizes))
	for p, b := range sizes {
		all = append(all, kv{p, b})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].b != all[j].b {
			return all[i].b > all[j].b
		}
		return all[i].p < all[j].p
	})
	for i := 0; i < len(all) && i < n; i++ {
		out.Folders = append(out.Folders, explain(all[i].p, all[i].b, drive))
	}
	return out, sizes, nil
}

type topOutput struct {
	SchemaVersion int      `json:"schema_version"`
	Path          string   `json:"path"`
	TotalBytes    int64    `json:"total_bytes"`
	Skipped       int      `json:"skipped"` // folders that could not be read
	Folders       []Folder `json:"folders"`
}

// sizeTree returns the on-disk size of every folder up to depth levels below root, and the root total.
// It stays on root's volume and never follows links. Folders are read in parallel at every level.
func sizeTree(root string, depth int) (map[string]int64, int64, int, error) {
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return nil, 0, 0, err
	}
	if !rootInfo.IsDir() {
		return nil, 0, 0, fmt.Errorf("%s is not a folder", root)
	}
	dev := platform.Device(rootInfo)

	var mu sync.Mutex
	sizes := map[string]int64{}
	var total int64
	skipped := 0
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4*runtime.NumCPU())

	// visit adds the files directly in dir to dir's listed ancestors (those at depth <= depth).
	var visit func(dir string, ancestors []string)
	visit = func(dir string, ancestors []string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			mu.Lock()
			skipped++
			mu.Unlock()
			return
		}
		var sum int64
		for _, e := range entries {
			info, err := e.Info()
			if err != nil {
				continue
			}
			if !e.IsDir() { // links are counted as the link itself, never followed
				sum += platform.Allocated(info)
				continue
			}
			if platform.Device(info) != dev {
				continue
			}
			p := filepath.Join(dir, e.Name())
			next := ancestors
			if len(ancestors) < depth {
				next = append(slices.Clip(ancestors), p)
			}
			select {
			case sem <- struct{}{}:
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() { <-sem }()
					visit(p, next)
				}()
			default:
				visit(p, next)
			}
		}
		mu.Lock()
		total += sum
		for _, a := range ancestors {
			sizes[a] += sum
		}
		mu.Unlock()
	}
	visit(root, nil)
	wg.Wait()
	return sizes, total, skipped, nil
}

func topCmd(stdout io.Writer) *cobra.Command {
	var path string
	var depth, n int
	var asJSON, tree bool
	cmd := &cobra.Command{
		Use:   "top",
		Short: "Largest folders under a path, explained (read-only)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if tree && !cmd.Flags().Changed("depth") {
				depth = 3
			}
			if depth < 1 || n < 1 {
				return exitError{exitUsage, "--depth and -n must be at least 1"}
			}
			out, sizes, err := largest(path, depth, n)
			if err != nil {
				return exitError{exitUsage, err.Error()}
			}
			switch {
			case asJSON:
				return writeJSON(stdout, out)
			case tree:
				renderTree(stdout, out.Path, out.TotalBytes, sizes)
			default:
				fmt.Fprintf(stdout, "%s  %s\n\n", out.Path, human(out.TotalBytes))
				tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
				for _, f := range out.Folders {
					fmt.Fprintf(tw, "%s\t%.1f%%\t%s\t%s\n", human(f.Bytes), f.ShareOfDrive*100, f.Path, label(f))
				}
				_ = tw.Flush()
			}
			if out.Skipped > 0 && !asJSON {
				fmt.Fprintf(stdout, "\n%d folders could not be read (permissions); sizes above leave them out.\n", out.Skipped)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&path, "path", platform.DefaultTopPath(), "folder to measure")
	cmd.Flags().IntVar(&depth, "depth", 2, "how many levels of folders to list (3 with --tree)")
	cmd.Flags().IntVarP(&n, "n", "n", 20, "how many folders to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable output")
	cmd.Flags().BoolVar(&tree, "tree", false, "print a size tree for pasting into a chat")
	return cmd
}

// label is the short note after a folder: what it is and, if sweep can clean it, at what level.
func label(f Folder) string {
	switch {
	case f.Kind == knowledge.Unknown:
		return ""
	case f.Level != "":
		return f.Title + " (" + f.Level + ")"
	default:
		return f.Title + " (" + f.Kind + ")"
	}
}
