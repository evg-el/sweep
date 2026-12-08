package platform

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// Deny is the hard denylist; Except carves allowed folders out of it.
func Deny() (deny, except []string) {
	deny = []string{
		"/System", "/usr", "/bin", "/sbin", "/Library", "/Applications", "/private", "/var", "/etc", "/tmp", "/Volumes", "/cores",
		inHome("Documents"), inHome("Desktop"), inHome("Pictures"), inHome("Movies"), inHome("Music"),
		inHome("Library", "Mobile Documents"), inHome("Library", "CloudStorage"),
		inHome("Library", "Mail"), inHome("Library", "Messages"),
	}
	except = []string{"/private/var/folders", "/var/folders"}
	return deny, except
}

// LogDir is where the audit log lives.
func LogDir() string { return inHome("Library", "Logs", "Sweep") }

// Elevated reports whether the process runs as root.
func Elevated() bool { return os.Geteuid() == 0 }

// Drives reports the boot volume.
// shortcut: boot volume only, add mounted /Volumes/* when external drives matter.
func Drives() []Drive {
	var s syscall.Statfs_t
	if err := syscall.Statfs("/", &s); err != nil {
		return []Drive{}
	}
	return []Drive{{Root: "/", TotalBytes: s.Blocks * uint64(s.Bsize), FreeBytes: s.Bavail * uint64(s.Bsize)}}
}

// BlockedHint explains a permission error on this OS.
const BlockedHint = "macOS privacy protection blocked access. Grant Full Disk Access to your terminal in System Settings → Privacy & Security → Full Disk Access, then restart the terminal."

// Running reports whether a process with one of these exact names runs.
func Running(names []string) bool {
	for _, n := range names {
		if exec.Command("pgrep", "-xq", n).Run() == nil {
			return true
		}
	}
	return false
}

// Trash moves path to the user's Trash through Finder, so "Put Back" works.
// The path goes in as an argument, never into the script text.
func Trash(path string) error {
	out, err := exec.Command("osascript",
		"-e", "on run argv",
		"-e", `tell application "Finder" to delete (POSIX file (item 1 of argv))`,
		"-e", "end run", path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("move to Trash: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Allocated is the space a file really takes on disk (sparse VM disks and iCloud placeholders are smaller than their size).
func Allocated(fi os.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Blocks * 512
	}
	return fi.Size()
}

// Device identifies the volume a file is on, so a walk can stay on one disk.
func Device(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Dev)
	}
	return 0
}

// DefaultTopPath is where `sweep top` starts. The home folder, because walking / on macOS
// counts the data volume twice through firmlinks.
func DefaultTopPath() string { return Home() }

// ReportDir is where HTML disk maps are written.
func ReportDir() string { return inHome("Library", "Application Support", "Sweep", "reports") }

// Open shows a file in the default app (the browser for HTML).
func Open(path string) error { return exec.Command("open", path).Run() }
