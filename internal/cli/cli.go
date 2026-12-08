// Package cli wires the cobra commands.
package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/evg-el/sweep/internal/audit"
	"github.com/evg-el/sweep/internal/category"
	"github.com/evg-el/sweep/internal/config"
	"github.com/evg-el/sweep/internal/platform"
)

// Set by -ldflags at release time.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

const schemaVersion = 1

// Exit codes from the spec.
const (
	exitOK      = 0
	exitUsage   = 1
	exitPartial = 2
	exitRefused = 3
	exitAdmin   = 4
)

type exitError struct {
	code int
	msg  string
}

func (e exitError) Error() string { return e.msg }

// Execute runs the CLI and returns the process exit code.
func Execute(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	root := newRoot(stdin, stdout)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.Execute()
	var ee exitError
	switch {
	case err == nil:
		return exitOK
	case errors.As(err, &ee):
		if ee.msg != "" {
			fmt.Fprintln(stderr, "sweep:", ee.msg)
		}
		return ee.code
	default:
		fmt.Fprintln(stderr, "sweep:", err)
		return exitUsage
	}
}

func newRoot(stdin io.Reader, stdout io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           "sweep",
		Short:         "Find reclaimable disk space, explain it, and delete only what you approve",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			c, err := config.Load(config.Path())
			if err != nil {
				return exitError{exitUsage, err.Error()}
			}
			config.Active = c
			return nil
		},
	}
	root.AddCommand(scanCmd(stdout), cleanCmd(stdin, stdout), topCmd(stdout), reportCmd(stdout), categoriesCmd(stdout), versionCmd(stdout))
	return root
}

func selectCategories(ids []string, level string) ([]category.Category, error) {
	if level != "" && level != "safe" && level != "review" && level != "report" {
		return nil, exitError{exitUsage, "--level must be safe, review or report"}
	}
	var out []category.Category
	if len(ids) == 0 {
		out = category.All()
	} else {
		for _, id := range ids {
			c, ok := category.Get(strings.TrimSpace(id))
			if !ok {
				return nil, exitError{exitUsage, fmt.Sprintf("unknown category %q (see: sweep categories)", id)}
			}
			out = append(out, c)
		}
	}
	if level == "" {
		return out, nil
	}
	kept := out[:0]
	for _, c := range out {
		if string(c.Level) == level {
			kept = append(kept, c)
		}
	}
	return kept, nil
}

type scanOutput struct {
	SchemaVersion int              `json:"schema_version"`
	GeneratedAt   string           `json:"generated_at"`
	Elevated      bool             `json:"elevated"`
	Applied       *bool            `json:"applied,omitempty"`
	Drives        []platform.Drive `json:"drives"`
	Categories    []Entry          `json:"categories"`
	TopPaths      []Folder         `json:"top_paths"` // only with scan --top: walking a whole disk breaks the 15 s budget
	Total         map[string]int64 `json:"total_reclaimable_bytes"`
}

func openLog() *audit.Log {
	l, err := audit.Open(platform.LogDir(), time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, "sweep: audit log unavailable:", err)
	}
	return l
}

func runAll(cats []category.Category, apply bool) (scanOutput, int) {
	log := openLog()
	defer func() { _ = log.Close() }()
	en := newEngine(log)
	out := scanOutput{
		SchemaVersion: schemaVersion, GeneratedAt: time.Now().Format(time.RFC3339), Elevated: en.elevated,
		Drives: platform.Drives(), Categories: []Entry{}, TopPaths: []Folder{}, Total: map[string]int64{"safe": 0, "review": 0},
	}
	// Categories are independent; measure them in parallel and keep the input order.
	entries := make([]Entry, len(cats))
	errs := make([]error, len(cats))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, c := range cats {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			entries[i], errs[i] = en.run(c, apply)
		}()
	}
	wg.Wait()
	code := exitOK
	for i, e := range entries {
		switch {
		case errs[i] != nil:
			code = exitRefused
		case e.Status == "requires_admin" && apply && code < exitAdmin:
			code = exitAdmin
		case apply && e.SkippedItems != nil && *e.SkippedItems > 0 && code == exitOK:
			code = exitPartial
		}
		if e.Status == "ok" && (e.Level == "safe" || e.Level == "review") {
			out.Total[e.Level] += e.Bytes
		}
		out.Categories = append(out.Categories, e)
	}
	return out, code
}

func scanCmd(stdout io.Writer) *cobra.Command {
	var ids []string
	var level string
	var asJSON, withTop bool
	cmd := &cobra.Command{
		Use:   "scan",
		Short: "Measure categories without changing anything",
		RunE: func(*cobra.Command, []string) error {
			cats, err := selectCategories(ids, level)
			if err != nil {
				return err
			}
			out, code := runAll(cats, false)
			if withTop {
				top, _, err := largest(platform.DefaultTopPath(), 2, 15)
				if err != nil {
					return exitError{exitUsage, err.Error()}
				}
				out.TopPaths = top.Folders
			}
			print(stdout, out, asJSON)
			if code != exitOK {
				return exitError{code: code}
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&ids, "ids", nil, "comma-separated category IDs")
	cmd.Flags().StringVar(&level, "level", "", "only safe, review or report")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable output")
	cmd.Flags().BoolVar(&withTop, "top", false, "also list the 15 largest folders, explained (slower: walks the whole home folder or system drive)")
	return cmd
}

func cleanCmd(stdin io.Reader, stdout io.Writer) *cobra.Command {
	var ids []string
	var apply, yes, asJSON bool
	cmd := &cobra.Command{
		Use:   "clean",
		Short: "Remove selected categories (dry run unless --apply)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if len(ids) == 0 {
				return exitError{exitUsage, "--ids is required; there is no clean-everything option"}
			}
			cats, err := selectCategories(ids, "")
			if err != nil {
				return err
			}
			if apply && !yes {
				preview, _ := runAll(cats, false)
				var total int64
				for _, e := range preview.Categories {
					total += e.Bytes
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "Permanently remove %s from %s? [y/N] ", human(total), strings.Join(ids, ", "))
				line, _ := bufio.NewReader(stdin).ReadString('\n')
				if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
					return exitError{exitUsage, "cancelled"}
				}
			}
			out, code := runAll(cats, apply)
			out.Applied = &apply
			print(stdout, out, asJSON)
			if code != exitOK {
				return exitError{code: code}
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&ids, "ids", nil, "comma-separated category IDs (required)")
	cmd.Flags().BoolVar(&apply, "apply", false, "actually delete (default is a dry run)")
	cmd.Flags().BoolVar(&yes, "yes", false, "skip the confirmation prompt")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable output")
	return cmd
}

func categoriesCmd(stdout io.Writer) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "categories",
		Short: "List category definitions",
		RunE: func(*cobra.Command, []string) error {
			type def struct {
				ID            string `json:"id"`
				Group         string `json:"group"`
				Title         string `json:"title"`
				Description   string `json:"description"`
				Level         string `json:"level"`
				RequiresAdmin bool   `json:"requires_admin"`
				Method        string `json:"method"`
			}
			defs := []def{}
			for _, c := range category.All() {
				defs = append(defs, def{c.ID, c.Group, c.Title, c.Description, string(c.Level), c.RequiresAdmin, c.Method()})
			}
			if asJSON {
				return writeJSON(stdout, defs)
			}
			tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tLEVEL\tADMIN\tDESCRIPTION")
			for _, d := range defs {
				fmt.Fprintf(tw, "%s\t%s\t%v\t%s\n", d.ID, d.Level, d.RequiresAdmin, d.Description)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable output")
	return cmd
}

func versionCmd(stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version, commit and build date",
		Run: func(*cobra.Command, []string) {
			fmt.Fprintf(stdout, "sweep %s (commit %s, built %s)\n", Version, Commit, Date)
		},
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func print(w io.Writer, out scanOutput, asJSON bool) {
	if asJSON {
		_ = writeJSON(w, out)
		return
	}
	for _, d := range out.Drives {
		fmt.Fprintf(w, "%s  %s free of %s\n\n", d.Root, human(int64(d.FreeBytes)), human(int64(d.TotalBytes)))
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	header := "ID\tLEVEL\tSTATUS\tSIZE\tITEMS"
	if out.Applied != nil && *out.Applied {
		header += "\tFREED\tSKIPPED"
	}
	fmt.Fprintln(tw, header)
	for _, e := range out.Categories {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d", e.ID, e.Level, e.Status, human(e.Bytes), e.Items)
		if e.FreedBytes != nil {
			fmt.Fprintf(tw, "\t%s\t%d", human(*e.FreedBytes), *e.SkippedItems)
		}
		fmt.Fprintln(tw)
	}
	_ = tw.Flush()
	for _, e := range out.Categories {
		if e.Status == "not_found" || e.Status == "empty" {
			continue
		}
		for _, n := range e.Notes {
			fmt.Fprintf(w, "\n%s: %s", e.ID, n)
		}
	}
	if out.Applied != nil && !*out.Applied {
		fmt.Fprint(w, "\nDry run: nothing was deleted. Add --apply to remove.")
	}
	fmt.Fprintf(w, "\nReclaimable: %s safe, %s review\n", human(out.Total["safe"]), human(out.Total["review"]))
	if len(out.TopPaths) > 0 {
		fmt.Fprintln(w, "\nLargest folders:")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		for _, f := range out.TopPaths {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", human(f.Bytes), f.Path, label(f))
		}
		_ = tw.Flush()
	}
}

// human formats bytes with 1024-based units and one decimal, like Finder and Explorer.
func human(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}
