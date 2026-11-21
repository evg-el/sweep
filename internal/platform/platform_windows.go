package platform

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func env(k string, parts ...string) string {
	v := os.Getenv(k)
	if v == "" {
		return ""
	}
	return filepath.Join(append([]string{v}, parts...)...)
}

// Deny is the hard denylist; Except carves allowed folders out of it.
// shortcut: user folders come from %USERPROFILE%, switch to the Known Folder API when redirected folders matter (M2).
func Deny() (deny, except []string) {
	win := env("SystemRoot")
	deny = []string{
		win, env("ProgramFiles"), env("ProgramFiles(x86)"), env("ProgramData"),
		inHome("Documents"), inHome("Desktop"), inHome("Pictures"), inHome("Videos"), inHome("Music"), inHome("OneDrive"),
	}
	except = []string{
		filepath.Join(win, "Temp"), filepath.Join(win, "SoftwareDistribution", "Download"),
		filepath.Join(win, "Minidump"), filepath.Join(win, "MEMORY.DMP"),
		env("ProgramData", "Microsoft", "Windows", "WER"),
	}
	return deny, except
}

// LogDir is where the audit log lives.
func LogDir() string { return env("LOCALAPPDATA", "Sweep", "logs") }

// Elevated reports whether the process token is elevated.
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// Drives reports the system drive.
// shortcut: system drive only, enumerate fixed drives with GetLogicalDrives when needed.
func Drives() []Drive {
	root := os.Getenv("SystemDrive") + `\`
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return []Drive{}
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return []Drive{}
	}
	return []Drive{{Root: root, TotalBytes: total, FreeBytes: free}}
}

// BlockedHint explains a permission error on this OS.
const BlockedHint = "Access denied. Close the app that uses these files or rerun the terminal as administrator."
