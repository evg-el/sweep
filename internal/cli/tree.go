package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/evg-el/sweep/internal/knowledge"
)

const barCells = 30 // a full bar is all used space on the drive

// bar draws bytes as a share of used drive space, with eighth-block precision.
func bar(bytes int64, used uint64) string {
	if used == 0 || bytes <= 0 {
		return ""
	}
	eighths := int(float64(bytes) / float64(used) * barCells * 8)
	if eighths == 0 {
		eighths = 1
	}
	s := strings.Repeat("█", eighths/8)
	if r := eighths % 8; r > 0 {
		s += string([]rune("▏▎▍▌▋▊▉")[r-1])
	}
	return s
}

const maxName = 40 // keeps the tree readable in a chat code block

// shortName cuts long folder names in the middle so both ends stay recognisable.
func shortName(s string) string {
	r := []rune(s)
	if len(r) <= maxName {
		return s
	}
	return string(r[:maxName/2-1]) + "…" + string(r[len(r)-maxName/2:])
}

// renderTree prints folders over 1 GB or 5% of their parent as a tree with size bars and labels.
func renderTree(w io.Writer, root string, total int64, sizes map[string]int64) {
	driveTotal, used := driveSize()
	children := map[string][]string{}
	for p := range sizes {
		children[filepath.Dir(p)] = append(children[filepath.Dir(p)], p)
	}
	type row struct{ left, size, bar, label string }
	var rows []row
	var walk func(dir string, parent int64, prefix string)
	walk = func(dir string, parent int64, prefix string) {
		var kids []string
		for _, k := range children[dir] {
			if sizes[k] >= 1<<30 || float64(sizes[k]) >= 0.05*float64(parent) {
				kids = append(kids, k)
			}
		}
		sort.Slice(kids, func(i, j int) bool { return sizes[kids[i]] > sizes[kids[j]] })
		for i, k := range kids {
			branch, next := "├─ ", "│  "
			if i == len(kids)-1 {
				branch, next = "└─ ", "   "
			}
			f := explain(k, sizes[k], driveTotal)
			l := ""
			if m := knowledge.Explain(k); !m.Inherited && m.Kind != knowledge.Unknown { // children of a labelled folder stay quiet
				l = "← " + label(f)
			}
			rows = append(rows, row{prefix + branch + shortName(filepath.Base(k)), human(sizes[k]), bar(sizes[k], used), l})
			walk(k, sizes[k], prefix+next)
		}
	}
	walk(root, total, "")

	width, barWidth := utf8.RuneCountInString(root), 0
	for _, r := range rows {
		width = max(width, utf8.RuneCountInString(r.left))
		barWidth = max(barWidth, utf8.RuneCountInString(r.bar))
	}
	pad := func(s string, n int) string { return s + strings.Repeat(" ", max(n-utf8.RuneCountInString(s), 0)) }
	fmt.Fprintf(w, "%s  %9s   (drive: %s used of %s)\n", pad(root, width), human(total), human(int64(used)), human(int64(driveTotal)))
	for _, r := range rows {
		line := fmt.Sprintf("%s  %9s %s", pad(r.left, width), r.size, pad(r.bar, barWidth))
		if r.label != "" {
			line += "  " + r.label
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
}
