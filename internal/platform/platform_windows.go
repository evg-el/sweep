package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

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
		filepath.Join(win, "ServiceProfiles", "NetworkService", "AppData", "Local", "Microsoft", "Windows", "DeliveryOptimization", "Cache"),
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

// Running reports whether a process with one of these image names (e.g. chrome.exe) runs.
func Running(names []string) bool {
	out, err := exec.Command("tasklist", "/NH", "/FO", "CSV").Output()
	if err != nil {
		return false
	}
	list := strings.ToLower(string(out))
	for _, n := range names {
		if strings.Contains(list, `"`+strings.ToLower(n)+`"`) {
			return true
		}
	}
	return false
}

var procFileOp = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

type shFileOpStruct struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

const (
	foDelete     = 0x3
	fofSilent    = 0x4
	fofNoConfirm = 0x10
	fofAllowUndo = 0x40
	fofNoErrorUI = 0x400
)

// Trash moves path to the Recycle Bin.
// shortcut: SHFileOperationW instead of IFileOperation (COM); same result for single files.
func Trash(path string) error {
	from, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0) // double-null terminated list
	op := shFileOpStruct{wFunc: foDelete, pFrom: &from[0], fFlags: fofAllowUndo | fofNoConfirm | fofSilent | fofNoErrorUI}
	if r, _, _ := procFileOp.Call(uintptr(unsafe.Pointer(&op))); r != 0 || op.fAnyOperationsAborted != 0 {
		return fmt.Errorf("move to Recycle Bin failed: 0x%x", r)
	}
	return nil
}

// Allocated is the file size.
// shortcut: ignores sparse and compressed files; use GetCompressedFileSizeW if VHDX sizes look inflated.
func Allocated(fi os.FileInfo) int64 { return fi.Size() }

// Device identifies the volume a file is on.
// shortcut: always 0, so a walk may cross into mounted folders; compare volume serials if that shows up.
func Device(os.FileInfo) uint64 { return 0 }

// DefaultTopPath is where `sweep top` starts.
func DefaultTopPath() string { return os.Getenv("SystemDrive") + `\` }

// ReportDir is where HTML disk maps are written.
func ReportDir() string { return env("LOCALAPPDATA", "Sweep", "reports") }

// Open shows a file in the default app (the browser for HTML).
func Open(path string) error {
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", path).Run()
}
