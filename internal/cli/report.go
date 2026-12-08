package cli

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/evg-el/sweep/internal/platform"
)

//go:embed report.html
var reportTemplate string

const reportDepth = 4

// node is one rectangle of the treemap; short keys keep the file small.
type node struct {
	Name  string  `json:"n"`
	Path  string  `json:"p,omitempty"` // empty for "other"
	Bytes int64   `json:"s"`
	Kind  string  `json:"k"`
	Title string  `json:"t,omitempty"`
	Expl  string  `json:"e,omitempty"`
	Act   string  `json:"a,omitempty"`
	Cat   string  `json:"c,omitempty"`
	Level string  `json:"l,omitempty"`
	Kids  []*node `json:"ch,omitempty"`
}

type reportData struct {
	Root        *node    `json:"root"`
	Findings    []Folder `json:"findings"`
	DriveTotal  uint64   `json:"drive_total"`
	DriveUsed   uint64   `json:"drive_used"`
	GeneratedAt string   `json:"generated_at"`
	Skipped     int      `json:"skipped"`
}

// buildTree turns folder sizes into a treemap tree. Folders under 0.1% of the drive are
// merged into one "other" rectangle per parent, which also holds the parent's own files.
func buildTree(root string, total int64, sizes map[string]int64, drive uint64) *node {
	children := map[string][]string{}
	for p := range sizes {
		children[filepath.Dir(p)] = append(children[filepath.Dir(p)], p)
	}
	minBytes := int64(float64(drive) * 0.001)
	var build func(path string, bytes int64) *node
	build = func(path string, bytes int64) *node {
		f := explain(path, bytes, drive)
		n := &node{Name: filepath.Base(path), Path: path, Bytes: bytes, Kind: f.Kind, Title: f.Title, Expl: f.Explanation, Act: f.Action, Cat: f.CategoryID, Level: f.Level}
		kids := children[path]
		sort.Slice(kids, func(i, j int) bool { return sizes[kids[i]] > sizes[kids[j]] })
		var kept int64
		for _, k := range kids {
			if sizes[k] < minBytes || sizes[k] <= 0 {
				continue
			}
			n.Kids = append(n.Kids, build(k, sizes[k]))
			kept += sizes[k]
		}
		if len(n.Kids) > 0 && bytes-kept > 0 {
			n.Kids = append(n.Kids, &node{Name: "other", Bytes: bytes - kept, Kind: "other"})
		}
		return n
	}
	r := build(root, total)
	r.Name = root
	return r
}

// findings are the largest folders up to depth 2, the same list the skill shows in chat.
func findings(root string, sizes map[string]int64, drive uint64, n int) []Folder {
	var paths []string
	for p := range sizes {
		rel, err := filepath.Rel(root, p)
		if err == nil && strings.Count(rel, string(filepath.Separator)) < 2 {
			paths = append(paths, p)
		}
	}
	sort.Slice(paths, func(i, j int) bool { return sizes[paths[i]] > sizes[paths[j]] })
	out := []Folder{}
	for i := 0; i < len(paths) && i < n; i++ {
		out = append(out, explain(paths[i], sizes[paths[i]], drive))
	}
	return out
}

// renderReport writes the self-contained HTML page. json.Marshal escapes <, > and &,
// so folder names cannot break out of the script tag.
func renderReport(w io.Writer, data reportData) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, strings.Replace(reportTemplate, "__SWEEP_DATA__", string(b), 1))
	return err
}

func reportCmd(stdout io.Writer) *cobra.Command {
	var path, out string
	var open, html bool
	cmd := &cobra.Command{
		Use:   "report",
		Short: "Write an interactive HTML disk map (offline, read-only)",
		RunE: func(*cobra.Command, []string) error {
			abs, err := filepath.Abs(path)
			if err != nil {
				return exitError{exitUsage, err.Error()}
			}
			sizes, total, skipped, err := sizeTree(abs, reportDepth)
			if err != nil {
				return exitError{exitUsage, err.Error()}
			}
			drive, used := driveSize()
			data := reportData{
				Root: buildTree(abs, total, sizes, drive), Findings: findings(abs, sizes, drive, 15),
				DriveTotal: drive, DriveUsed: used, GeneratedAt: time.Now().Format("2006-01-02 15:04"), Skipped: skipped,
			}
			if out == "" {
				out = filepath.Join(platform.ReportDir(), "report-"+time.Now().Format("20060102-1504")+".html")
			}
			if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
				return exitError{exitUsage, err.Error()}
			}
			f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
			if err != nil {
				return exitError{exitUsage, err.Error()}
			}
			if err := renderReport(f, data); err != nil {
				_ = f.Close()
				return exitError{exitUsage, err.Error()}
			}
			if err := f.Close(); err != nil {
				return exitError{exitUsage, err.Error()}
			}
			fmt.Fprintln(stdout, out)
			if open {
				if err := platform.Open(out); err != nil {
					return exitError{exitUsage, "could not open the report: " + err.Error()}
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&path, "path", platform.DefaultTopPath(), "folder to map")
	cmd.Flags().StringVar(&out, "out", "", "output file (default: Sweep's reports folder)")
	cmd.Flags().BoolVar(&open, "open", false, "open the report in the browser")
	cmd.Flags().BoolVar(&html, "html", true, "HTML output (the only format)")
	return cmd
}
