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

	"sweep/internal/platform"
)

// Folder is one row of `sweep top`.
type Folder struct {
	Path         string  `json:"path"`
	Bytes        int64   `json:"bytes"`
	ShareOfDrive float64 `json:"share_of_drive"`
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
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "top",
		Short: "Largest folders under a path (read-only)",
		RunE: func(*cobra.Command, []string) error {
			if depth < 1 || n < 1 {
				return exitError{exitUsage, "--depth and -n must be at least 1"}
			}
			abs, err := filepath.Abs(path)
			if err != nil {
				return exitError{exitUsage, err.Error()}
			}
			sizes, total, skipped, err := sizeTree(abs, depth)
			if err != nil {
				return exitError{exitUsage, err.Error()}
			}
			var drive uint64
			if d := platform.Drives(); len(d) > 0 {
				drive = d[0].TotalBytes
			}
			out := topOutput{SchemaVersion: schemaVersion, Path: abs, TotalBytes: total, Skipped: skipped, Folders: []Folder{}}
			for p, b := range sizes {
				f := Folder{Path: p, Bytes: b}
				if drive > 0 {
					f.ShareOfDrive = float64(b) / float64(drive)
				}
				out.Folders = append(out.Folders, f)
			}
			sort.Slice(out.Folders, func(i, j int) bool {
				if out.Folders[i].Bytes != out.Folders[j].Bytes {
					return out.Folders[i].Bytes > out.Folders[j].Bytes
				}
				return out.Folders[i].Path < out.Folders[j].Path
			})
			if len(out.Folders) > n {
				out.Folders = out.Folders[:n]
			}
			if asJSON {
				return writeJSON(stdout, out)
			}
			fmt.Fprintf(stdout, "%s  %s\n\n", abs, human(total))
			tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', tabwriter.AlignRight)
			for _, f := range out.Folders {
				fmt.Fprintf(tw, "%s\t%.1f%%\t  %s\n", human(f.Bytes), f.ShareOfDrive*100, f.Path)
			}
			_ = tw.Flush()
			if skipped > 0 {
				fmt.Fprintf(stdout, "\n%d folders could not be read (permissions); sizes above leave them out.\n", skipped)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&path, "path", platform.DefaultTopPath(), "folder to measure")
	cmd.Flags().IntVar(&depth, "depth", 2, "how many levels of folders to list")
	cmd.Flags().IntVarP(&n, "n", "n", 20, "how many folders to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable output")
	return cmd
}
