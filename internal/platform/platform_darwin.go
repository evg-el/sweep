package platform

import (
	"os"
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
