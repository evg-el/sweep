package category

import (
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"time"
)

func npmDefault() string { return home(".npm") }

func userTemp(now time.Time) {
	Register(Category{
		ID: "user-temp", Group: "system", Title: "User temp files",
		Description: "Temporary files apps left in your private temp folder, older than 24 hours.",
		Level:       Safe,
		Roots:       fixed(os.TempDir()),
		Filter:      olderThan(tempAge, now, regularOrDir),
	})
}

func bin() {
	Register(Category{
		ID: "trash", Group: "system", Title: "Trash",
		Description: "Files you already moved to the Trash.",
		Level:       Safe,
		Roots:       fixed(home(".Trash")),
	})
}

// Caches owned by another category or by macOS itself; user-caches skips them.
var cacheOwners = []string{
	"Google", "BraveSoftware", "Microsoft Edge", "Arc", "Firefox", "Homebrew", "pip", "Yarn", "go-build", "CocoaPods",
	"com.apple.", "CloudKit", "GeoServices", "FamilyCircle", "Animoji", "GameKit", "PassKit", "askpermissiond",
}

func ownedCache(name string) bool {
	for _, o := range cacheOwners {
		if strings.HasPrefix(name, o) {
			return true
		}
	}
	return false
}

// topName returns the first path component below root.
func topName(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return ""
	}
	return strings.SplitN(rel, string(filepath.Separator), 2)[0]
}

// chromium registers a Chromium browser's caches across all profiles.
func chromium(id, title, cacheDir, supportDir, process string) {
	Register(Category{
		ID: id, Group: "browser", Title: title,
		Description: title + ", all profiles. Cookies, history, passwords and sessions are never touched.",
		Level:       Safe,
		Running:     []string{process},
		Roots: func() []string {
			return append(valid(home("Library", "Caches", cacheDir)),
				globDirs(
					home("Library", "Application Support", supportDir, "*", "GPUCache"),
					home("Library", "Application Support", supportDir, "*", "Code Cache"),
				)...)
		},
	})
}

func platformCategories(now time.Time) {
	caches := home("Library", "Caches")
	Register(Category{
		ID: "user-caches", Group: "system", Title: "App caches",
		Description: "Caches of third-party apps in ~/Library/Caches. Apps rebuild them, but may start slower or re-download content once.",
		Level:       Review,
		Roots:       fixed(caches),
		Filter:      func(path string, _ fs.DirEntry) bool { return !ownedCache(topName(caches, path)) },
		Notes:       []string{"macOS system caches and caches with their own category are excluded."},
	})
	logs := home("Library", "Logs")
	Register(Category{
		ID: "user-logs", Group: "system", Title: "App logs",
		Description: "Log files of apps in ~/Library/Logs older than 7 days.",
		Level:       Safe,
		Roots:       fixed(logs),
		Filter: olderThan(days(7), now, func(path string, d fs.DirEntry) bool {
			top := topName(logs, path)
			return top != "Sweep" && top != "DiagnosticReports" && regularOrDir(path, d)
		}),
	})
	Register(Category{
		ID: "crash-reports", Group: "system", Title: "Crash reports",
		Description: "Crash and diagnostic reports of your apps. Only useful when sending a bug report.",
		Level:       Safe,
		Roots:       fixed(home("Library", "Logs", "DiagnosticReports")),
	})

	chromium("chrome-cache", "Chrome cache", filepath.Join("Google", "Chrome"), filepath.Join("Google", "Chrome"), "Google Chrome")
	chromium("brave-cache", "Brave cache", filepath.Join("BraveSoftware", "Brave-Browser"), filepath.Join("BraveSoftware", "Brave-Browser"), "Brave Browser")
	chromium("edge-cache", "Edge cache", "Microsoft Edge", "Microsoft Edge", "Microsoft Edge")
	chromium("arc-cache", "Arc cache", "Arc", filepath.Join("Arc", "User Data"), "Arc")
	Register(Category{
		ID: "firefox-cache", Group: "browser", Title: "Firefox cache",
		Description: "Firefox cache, all profiles. Cookies, history, passwords and sessions are never touched.",
		Level:       Safe,
		Running:     []string{"firefox"},
		Roots:       func() []string { return globDirs(home("Library", "Caches", "Firefox", "Profiles", "*", "cache2")) },
	})

	dev := func(id, title, desc string, level Level, root string, notes ...string) {
		Register(Category{ID: id, Group: "developer", Title: title, Description: desc, Level: level, Roots: fixed(root), Notes: notes})
	}
	xcode := home("Library", "Developer", "Xcode")
	dev("xcode-derived-data", "Xcode DerivedData", "Xcode build products and indexes. Rebuilt on the next build.", Safe,
		filepath.Join(xcode, "DerivedData"))
	dev("xcode-archives", "Xcode archives", "Archived app builds from Product → Archive.", Review,
		filepath.Join(xcode, "Archives"), "You lose the dSYMs needed to symbolicate crashes of those old builds.")
	dev("ios-device-support", "iOS DeviceSupport", "Debug symbols copied from every iPhone or iPad you connected.", Review,
		filepath.Join(xcode, "iOS DeviceSupport"), "Xcode copies them again the next time you connect that device.")
	dev("simulator-caches", "Simulator caches", "Caches of the iOS Simulator. Rebuilt on the next launch.", Safe,
		home("Library", "Developer", "CoreSimulator", "Caches"))

	Register(Category{
		ID: "homebrew", Group: "developer", Title: "Homebrew cache",
		Description: "Downloaded bottles and old versions of Homebrew packages.",
		Level:       Safe,
		Tool:        []string{"brew", "cleanup", "--prune=all"},
		Roots:       func() []string { return valid(toolDir("brew", "--cache")) },
		Notes:       []string{"Size is the download cache; brew cleanup also removes old installed versions."},
	})
	Register(Category{
		ID: "cocoapods", Group: "developer", Title: "CocoaPods cache",
		Description: "Pods CocoaPods downloaded. Re-downloaded on the next pod install.",
		Level:       Safe,
		Tool:        []string{"pod", "cache", "clean", "--all"},
		Roots:       fixed(filepath.Join(caches, "CocoaPods")),
	})

	oldInstallers(now, ".dmg", ".pkg", ".zip", ".iso")

	report := func(id, title, desc string, c Category, action string) {
		c.ID, c.Group, c.Title, c.Description, c.Level = id, "report", title, desc, Report
		c.Notes = []string{action}
		Register(c)
	}
	report("safari-cache", "Safari cache", "Safari's web cache. Protected by macOS; Sweep only measures it.",
		Category{Roots: fixed(filepath.Join(caches, "com.apple.Safari"))},
		"Safari → Settings → Advanced → Show features for web developers, then Develop → Empty Caches.")
	report("docker-vm", "Docker Desktop disk", "The virtual disk that holds all Docker images, containers and volumes.",
		Category{Custom: fileReport(fixed(home("Library", "Containers", "com.docker.docker", "Data", "vms", "0", "data", "Docker.raw")))},
		"Clean the docker category first, then Docker Desktop → Settings → Resources → lower the disk limit, or Troubleshoot → Clean / Purge data.")
	report("ios-backups", "iPhone and iPad backups", "Local backups made by Finder or iTunes.",
		Category{Roots: fixed(home("Library", "Application Support", "MobileSync", "Backup"))},
		"Finder → select the device → Manage Backups… → delete the ones you no longer need.")
	report("tm-snapshots", "Time Machine local snapshots", "Hourly snapshots macOS keeps on the internal disk.",
		Category{Custom: &Custom{Method: "report", Measure: localSnapshots}},
		"macOS frees them automatically when space runs low. To free now: tmutil thinlocalsnapshots / 999999999999 4")
}

// localSnapshots counts local Time Machine snapshots; their size is not reported by macOS.
func localSnapshots() (int64, int, error) {
	out, err := osexec.Command("tmutil", "listlocalsnapshots", "/").Output()
	if err != nil {
		return 0, 0, ErrNotFound
	}
	n := strings.Count(string(out), "com.apple.TimeMachine.")
	if n == 0 {
		return 0, 0, ErrNotFound
	}
	return 0, n, nil
}
