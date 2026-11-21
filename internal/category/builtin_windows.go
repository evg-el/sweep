package category

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func localAppData(parts ...string) string {
	v := os.Getenv("LOCALAPPDATA")
	if v == "" {
		return ""
	}
	return filepath.Join(append([]string{v}, parts...)...)
}

func npmDefault() string { return localAppData("npm-cache") }

func userTemp(now time.Time) {
	Register(Category{
		ID: "user-temp", Group: "system", Title: "User temp files",
		Description: "Temporary files apps left in %TEMP%, older than 24 hours.",
		Level:       Safe,
		Roots:       fixed(os.TempDir()),
		Filter:      olderThan(day, now, regularOrDir),
	})
}

var (
	shell32     = windows.NewLazySystemDLL("shell32.dll")
	procQueryRB = shell32.NewProc("SHQueryRecycleBinW")
	procEmptyRB = shell32.NewProc("SHEmptyRecycleBinW")
)

type shQueryRBInfo struct {
	cbSize   uint32
	size     int64
	numItems int64
}

const sherbSilent = 0x1 | 0x2 | 0x4 // NOCONFIRMATION | NOPROGRESSUI | NOSOUND

func bin() {
	Register(Category{
		ID: "recycle-bin", Group: "system", Title: "Recycle Bin",
		Description: "Files you already deleted to the Recycle Bin, on all fixed drives.",
		Level:       Safe,
		Custom: &Custom{
			Method: "api:SHEmptyRecycleBinW",
			Measure: func() (int64, int, error) {
				info := shQueryRBInfo{cbSize: uint32(unsafe.Sizeof(shQueryRBInfo{}))}
				if hr, _, _ := procQueryRB.Call(0, uintptr(unsafe.Pointer(&info))); hr != 0 {
					return 0, 0, fmt.Errorf("SHQueryRecycleBinW: 0x%x", hr)
				}
				return info.size, int(info.numItems), nil
			},
			Clean: func() error {
				if hr, _, _ := procEmptyRB.Call(0, 0, sherbSilent); hr != 0 {
					return fmt.Errorf("SHEmptyRecycleBinW: 0x%x", hr)
				}
				return nil
			},
		},
	})
}

// chromium registers a Chromium browser's caches across all profiles.
func chromium(id, title, userData, process string) {
	Register(Category{
		ID: id, Group: "browser", Title: title,
		Description: title + ", all profiles. Cookies, history, passwords and sessions are never touched.",
		Level:       Safe,
		Running:     []string{process},
		Roots: func() []string {
			base := localAppData(userData, "User Data")
			if base == "" {
				return []string{}
			}
			return globDirs(filepath.Join(base, "*", "Cache"), filepath.Join(base, "*", "Code Cache"), filepath.Join(base, "*", "GPUCache"))
		},
	})
}

func platformCategories(now time.Time) {
	Register(Category{
		ID: "crash-dumps", Group: "system", Title: "App crash dumps",
		Description: "Memory dumps apps wrote when they crashed. Only useful when sending a bug report.",
		Level:       Safe,
		Roots:       fixed(localAppData("CrashDumps")),
		Notes:       []string{"System dumps (C:\\Windows\\Minidump, MEMORY.DMP) need admin and come in M3."},
	})
	Register(Category{
		ID: "thumbcache", Group: "system", Title: "Thumbnail and icon cache",
		Description: "Explorer's thumbnail and icon databases. Rebuilt as you browse folders; files in use are skipped.",
		Level:       Safe,
		Roots:       fixed(localAppData("Microsoft", "Windows", "Explorer")),
		Filter: func(path string, d fs.DirEntry) bool {
			n := strings.ToLower(d.Name())
			return d.Type().IsRegular() && strings.HasSuffix(n, ".db") && (strings.HasPrefix(n, "thumbcache_") || strings.HasPrefix(n, "iconcache_"))
		},
	})

	chromium("chrome-cache", "Chrome cache", filepath.Join("Google", "Chrome"), "chrome.exe")
	chromium("edge-cache", "Edge cache", filepath.Join("Microsoft", "Edge"), "msedge.exe")
	chromium("brave-cache", "Brave cache", filepath.Join("BraveSoftware", "Brave-Browser"), "brave.exe")
	Register(Category{
		ID: "firefox-cache", Group: "browser", Title: "Firefox cache",
		Description: "Firefox cache, all profiles. Cookies, history, passwords and sessions are never touched.",
		Level:       Safe,
		Running:     []string{"firefox.exe"},
		Roots: func() []string {
			if localAppData() == "" {
				return []string{}
			}
			return globDirs(localAppData("Mozilla", "Firefox", "Profiles", "*", "cache2"))
		},
	})

	oldInstallers(now, ".exe", ".msi", ".iso", ".zip")
}
