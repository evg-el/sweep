package category

import (
	"fmt"
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/evg-el/sweep/internal/platform"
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
		Filter:      olderThan(tempAge, now, regularOrDir),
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
		ID: "crash-dumps", Group: "system", Title: "Crash dumps",
		Description: "Memory dumps apps and Windows wrote when they crashed. Only useful when sending a bug report.",
		Level:       Safe,
		Roots: func() []string {
			if platform.Elevated() {
				return valid(localAppData("CrashDumps"), sysRoot("Minidump"))
			}
			return valid(localAppData("CrashDumps"))
		},
		Notes: []string{"C:\\Windows\\Minidump is included only when run as administrator; MEMORY.DMP is left to Disk Cleanup."},
	})
	admin(now)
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
	reports()
}

func sysRoot(parts ...string) string {
	v := os.Getenv("SystemRoot")
	if v == "" {
		return ""
	}
	return filepath.Join(append([]string{v}, parts...)...)
}

func sysDrive(parts ...string) string {
	v := os.Getenv("SystemDrive")
	if v == "" {
		return ""
	}
	return filepath.Join(append([]string{v + `\`}, parts...)...)
}

func run(name string, args ...string) error { return osexec.Command(name, args...).Run() }

func admin(now time.Time) {
	reg := func(c Category) {
		c.Group, c.RequiresAdmin = "system", true
		Register(c)
	}
	reg(Category{ID: "win-temp", Title: "System temp files", Level: Safe,
		Description: "Temporary files in C:\\Windows\\Temp older than 24 hours.",
		Roots:       fixed(sysRoot("Temp")), Filter: olderThan(tempAge, now, regularOrDir)})
	reg(Category{ID: "wer-reports", Title: "Windows Error Reporting", Level: Safe,
		Description: "Archived and queued error reports that were already sent or will never be.",
		Roots: func() []string {
			pd := os.Getenv("ProgramData")
			if pd == "" {
				return []string{}
			}
			return valid(filepath.Join(pd, "Microsoft", "Windows", "WER", "ReportArchive"), filepath.Join(pd, "Microsoft", "Windows", "WER", "ReportQueue"))
		}})
	reg(Category{ID: "delivery-opt", Title: "Delivery Optimization cache", Level: Safe,
		Description: "Update pieces Windows keeps to share with other PCs.",
		Tool:        []string{"powershell", "-NoProfile", "-Command", "Delete-DeliveryOptimizationCache -Force"},
		Roots:       fixed(sysRoot("ServiceProfiles", "NetworkService", "AppData", "Local", "Microsoft", "Windows", "DeliveryOptimization", "Cache"))})
	reg(Category{ID: "wu-download", Title: "Downloaded Windows updates", Level: Review,
		Description: "Update packages already installed or waiting to install.",
		Roots:       fixed(sysRoot("SoftwareDistribution", "Download")),
		Notes:       []string{"An update that has not installed yet will download again."},
		// Services are restarted even if deleting fails: Windows Update must never be left stopped.
		Before: func() error {
			_ = run("net", "stop", "wuauserv")
			_ = run("net", "stop", "bits")
			return nil
		},
		After: func() {
			_ = run("net", "start", "bits")
			_ = run("net", "start", "wuauserv")
		}})
	reg(Category{ID: "component-store", Title: "Component store (WinSxS)", Level: Review,
		Description: "Superseded Windows components. Cleaned only by DISM; WinSxS files are never touched directly.",
		Notes:       []string{"You can no longer uninstall updates that were superseded. Size needs: Dism /Online /Cleanup-Image /AnalyzeComponentStore (takes minutes)."},
		Custom: &Custom{
			Method: "tool:Dism /Online /Cleanup-Image /StartComponentCleanup",
			// shortcut: no size, AnalyzeComponentStore takes minutes and would break the 15 s scan budget.
			Measure: func() (int64, int, error) { return 0, 1, nil },
			Clean:   func() error { return run("Dism.exe", "/Online", "/Cleanup-Image", "/StartComponentCleanup") },
		}})
}

func reports() {
	report := func(id, title, desc string, c Category, action string) {
		c.ID, c.Group, c.Title, c.Description, c.Level = id, "report", title, desc, Report
		c.Notes = []string{action}
		Register(c)
	}
	report("windows-old", "Previous Windows installation", "Kept after a feature update so you can roll back.",
		Category{Roots: fixed(sysDrive("Windows.old"))},
		"Removing it ends rollback. Settings → System → Storage → Temporary files → Previous Windows installation(s).")
	report("hiberfil", "Hibernation file", "Holds memory contents for hibernate and Fast Startup.",
		Category{Custom: fileReport(fixed(sysDrive("hiberfil.sys")))},
		"As administrator: powercfg /h /type reduced (keeps Fast Startup) or powercfg /h off (disables hibernate).")
	report("restore-points", "System restore points", "Shadow copies used by System Restore.",
		Category{RequiresAdmin: true, Custom: &Custom{Method: "report", Measure: shadowStorage}},
		"System Properties → System Protection → Configure → Delete, or lower Max Usage.")
	report("wsl-vhdx", "WSL and Docker virtual disks", "Virtual disks that grow but never shrink on their own.",
		Category{Custom: fileReport(func() []string {
			if localAppData() == "" {
				return nil
			}
			return globDirs(localAppData("Packages", "*", "LocalState", "ext4.vhdx"), localAppData("Docker", "wsl", "*", "*.vhdx"))
		})},
		"wsl --shutdown, then compact: Optimize-VHD -Mode Full (Hyper-V) or diskpart → select vdisk file=… → compact vdisk.")
}

// shadowStorage sums "Used Shadow Copy Storage space" from vssadmin (needs admin).
func shadowStorage() (int64, int, error) {
	out, err := osexec.Command("vssadmin", "list", "shadowstorage").Output()
	if err != nil {
		return 0, 0, ErrNotFound
	}
	var total int64
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		if _, v, ok := strings.Cut(line, "Used Shadow Copy Storage space:"); ok {
			total += parseSize(v, 1024)
			n++
		}
	}
	if n == 0 {
		return 0, 0, ErrNotFound
	}
	return total, n, nil
}
