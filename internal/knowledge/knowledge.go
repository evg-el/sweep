// Package knowledge explains what a folder is. Rules are ordered; the first match wins,
// so specific paths come before the folders that contain them.
package knowledge

import (
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

// Kinds of folders.
const (
	Cache    = "cache"
	System   = "system"
	UserData = "user data"
	App      = "app"
	Unknown  = "unknown"
)

// Rule describes one known location.
type Rule struct {
	OS          string // "darwin", "windows" or "" for both
	Pattern     string // ~ = home, %VAR% = environment, * = one name, ** = any depth; always "/"
	Kind        string
	Title       string
	Explanation string
	Action      string
	CategoryID  string // the sweep category that cleans it, if any
}

// Match is the explanation for one path.
type Match struct {
	Rule
	Inherited bool // matched a parent folder, not the path itself
}

const keep = "Keep — this is your data."

// Rules is the knowledge base.
var Rules = []Rule{
	// Developer caches and tools, both systems. Specific before general.
	{"", "**/node_modules", Cache, "npm dependencies", "Packages of the project in the parent folder; npm install brings them back.", "sweep clean --ids node-modules (stale projects only)", "node-modules"},
	{"", "**/.git", UserData, "Git history", "The full history of a repository.", "Keep; `git gc` can compact it.", ""},
	{"", "**/.venv", Cache, "Python virtual environment", "Packages of the project in the parent folder; uv sync or pip install recreates it.", "Delete it in projects you no longer use.", ""},
	{"", "**/steamapps/common", UserData, "Steam games", "Installed games.", "Uninstall games from Steam.", ""},
	{"", "~/.npm", Cache, "npm cache", "Package tarballs npm downloaded.", "sweep clean --ids npm-cache", "npm-cache"},
	{"", "~/.cache/uv", Cache, "uv cache", "Python packages and interpreters uv downloaded.", "sweep clean --ids uv-cache", "uv-cache"},
	{"", "~/.cache/huggingface", Cache, "Hugging Face models", "AI models and datasets downloaded by Hugging Face tools.", "huggingface-cli delete-cache", ""},
	{"", "~/.cache", Cache, "Command-line tool caches", "Caches of developer tools; each tool rebuilds its own.", "Check which tool owns the biggest subfolder.", ""},
	{"", "~/.cargo/registry", Cache, "Cargo registry", "Crates Cargo downloaded.", "sweep clean --ids cargo-cache", "cargo-cache"},
	{"", "~/.rustup", App, "Rust toolchains", "Installed Rust compilers.", "rustup toolchain list, then rustup toolchain uninstall <old>", ""},
	{"", "~/.gradle", Cache, "Gradle caches", "Dependencies and build caches of Gradle.", "sweep clean --ids gradle-cache", "gradle-cache"},
	{"", "~/.m2", Cache, "Maven repository", "Artifacts Maven downloaded.", "sweep clean --ids maven-repo", "maven-repo"},
	{"", "~/go/pkg/mod", Cache, "Go module cache", "Go modules downloaded for your projects.", "sweep clean --ids go-mod-cache", "go-mod-cache"},
	{"", "~/.vscode/extensions", App, "VS Code extensions", "Installed extensions; old versions can pile up.", "Remove unused extensions in VS Code.", ""},
	{"", "~/.ollama/models", App, "Ollama models", "Local AI models.", "ollama list, then ollama rm <model>", ""},
	{"", "~/.claude", App, "Claude Code data", "Sessions, project memory and settings of Claude Code.", "Keep.", ""},

	// macOS.
	{"darwin", "~/.Trash", Cache, "Trash", "Files you already deleted.", "sweep clean --ids trash", "trash"},
	{"darwin", "~/Library/Caches/Google/Chrome", Cache, "Chrome cache", "Web cache of Chrome.", "sweep clean --ids chrome-cache", "chrome-cache"},
	{"darwin", "~/Library/Caches/Homebrew", Cache, "Homebrew cache", "Downloaded bottles and old versions.", "sweep clean --ids homebrew", "homebrew"},
	{"darwin", "~/Library/Caches/pip", Cache, "pip cache", "Wheels pip downloaded.", "sweep clean --ids pip-cache", "pip-cache"},
	{"darwin", "~/Library/Caches/go-build", Cache, "Go build cache", "Compiled Go packages.", "sweep clean --ids go-build-cache", "go-build-cache"},
	{"darwin", "~/Library/Caches/Yarn", Cache, "Yarn cache", "Packages Yarn downloaded.", "sweep clean --ids yarn-cache", "yarn-cache"},
	{"darwin", "~/Library/Caches/CocoaPods", Cache, "CocoaPods cache", "Pods CocoaPods downloaded.", "sweep clean --ids cocoapods", "cocoapods"},
	{"darwin", "~/Library/Caches", Cache, "App caches", "Caches apps rebuild when needed.", "sweep clean --ids user-caches", "user-caches"},
	{"darwin", "~/Library/Logs", Cache, "App logs", "Log files of apps.", "sweep clean --ids user-logs", "user-logs"},
	{"darwin", "~/Library/Developer/Xcode/DerivedData", Cache, "Xcode DerivedData", "Build products and indexes.", "sweep clean --ids xcode-derived-data", "xcode-derived-data"},
	{"darwin", "~/Library/Developer/Xcode/Archives", App, "Xcode archives", "Archived app builds with their debug symbols.", "sweep clean --ids xcode-archives", "xcode-archives"},
	{"darwin", "~/Library/Developer/Xcode/iOS DeviceSupport", Cache, "iOS DeviceSupport", "Debug symbols for every device you connected.", "sweep clean --ids ios-device-support", "ios-device-support"},
	{"darwin", "~/Library/Developer/CoreSimulator", App, "iOS Simulator", "Simulator devices and their data.", "xcrun simctl delete unavailable", ""},
	{"darwin", "~/Library/Developer", App, "Developer tools data", "Data of Xcode and other developer tools.", "Check which subfolder is largest.", ""},
	{"darwin", "~/Library/Application Support/MobileSync/Backup", UserData, "iPhone and iPad backups", "Local device backups.", "Finder → device → Manage Backups…", "ios-backups"},
	{"darwin", "~/Library/Containers/com.docker.docker", Cache, "Docker Desktop disk", "Images, containers, build cache and volumes of Docker Desktop.", "sweep clean --ids docker, then lower the disk limit in Docker Desktop.", "docker-vm"},
	{"darwin", "~/Library/Application Support/Code/CachedExtensionVSIXs", Cache, "VS Code extension downloads", "Installer packages of extensions VS Code already installed.", "Safe to delete the folder while VS Code is closed.", ""},
	{"darwin", "~/Library/Caches/Google", Cache, "Google app caches", "Caches of Chrome and other Google apps.", "For the Chrome part: sweep clean --ids chrome-cache.", ""},
	{"darwin", "~/Library/Application Support/Google/Chrome", App, "Chrome profiles", "History, extensions and some caches of Chrome.", "Keep; sweep clean --ids chrome-cache clears only the caches inside.", ""},
	{"darwin", "~/Library/Application Support/Steam", UserData, "Steam", "Steam games and their data.", "Uninstall games from Steam.", ""},
	{"darwin", "~/Library/Mobile Documents", UserData, "iCloud Drive", "Local copies of iCloud files.", "Turn on Optimize Mac Storage in iCloud settings.", ""},
	{"darwin", "~/Library/CloudStorage", UserData, "Cloud drives", "Dropbox, Google Drive or OneDrive files.", "Make files online-only in that app.", ""},
	{"darwin", "~/Library/Mail", UserData, "Mail", "Messages and attachments of Apple Mail.", keep, ""},
	{"darwin", "~/Library/Messages", UserData, "Messages", "Messages and attachments.", "Messages → Settings → Keep messages: 1 Year.", ""},
	{"darwin", "~/Library/Containers", App, "App data (sandboxed)", "Data of App Store and sandboxed apps.", "Check which app is largest.", ""},
	{"darwin", "~/Library/Group Containers", App, "Shared app data", "Data shared between apps of one developer.", "Check which app is largest.", ""},
	{"darwin", "~/Library/Application Support", App, "App data", "Data and settings of apps.", "Check which app is largest.", ""},
	{"darwin", "~/Library", System, "Library", "App data, caches and settings.", "Look inside; do not delete it as a whole.", ""},
	{"darwin", "~/Pictures/*.photoslibrary", UserData, "Photos library", "Your photos and videos.", "Turn on Optimize Mac Storage in Photos.", ""},
	{"darwin", "~/Movies", UserData, "Movies", "Your videos.", keep, ""},
	{"darwin", "~/Parallels", UserData, "Virtual machines", "Parallels VMs.", "Delete VMs you no longer use from Parallels.", ""},
	{"darwin", "/Applications", App, "Applications", "Installed apps.", "Uninstall apps you no longer use.", ""},
	{"darwin", "/System", System, "macOS", "The operating system.", "Never delete.", ""},
	{"darwin", "/Library", System, "System Library", "Shared app data and system components.", "Do not delete manually.", ""},

	// Both: user folders.
	{"", "~/Downloads", UserData, "Downloads", "Files you downloaded.", "Review it; sweep clean --ids old-installers moves only old installers to the Trash.", ""},
	{"", "~/Documents", UserData, "Documents", "Your documents.", keep, ""},
	{"", "~/Desktop", UserData, "Desktop", "Files on your desktop.", keep, ""},
	{"", "~/Pictures", UserData, "Pictures", "Your pictures.", keep, ""},
	{"", "~/Music", UserData, "Music", "Your music.", keep, ""},
	{"", "~/VirtualBox VMs", UserData, "Virtual machines", "VirtualBox VMs.", "Delete VMs you no longer use from VirtualBox.", ""},

	// Windows.
	{"windows", "%LOCALAPPDATA%/Temp", Cache, "Temp files", "Temporary files of apps.", "sweep clean --ids user-temp", "user-temp"},
	{"windows", "%LOCALAPPDATA%/Docker/wsl", Cache, "Docker Desktop disk", "Images, containers, build cache and volumes.", "sweep clean --ids docker, then compact the VHDX.", "wsl-vhdx"},
	{"windows", "%LOCALAPPDATA%/Packages/*/LocalState", App, "Store app data", "Data of Microsoft Store apps; WSL Linux disks live here.", "wsl --shutdown, then compact ext4.vhdx.", ""},
	{"windows", "%LOCALAPPDATA%/Google/Chrome/User Data", App, "Chrome profiles", "History, extensions and caches of Chrome.", "Keep; sweep clean --ids chrome-cache clears only the caches inside.", ""},
	{"windows", "%LOCALAPPDATA%/Microsoft/Edge/User Data", App, "Edge profiles", "History, extensions and caches of Edge.", "Keep; sweep clean --ids edge-cache clears only the caches inside.", ""},
	{"windows", "%LOCALAPPDATA%/npm-cache", Cache, "npm cache", "Package tarballs npm downloaded.", "sweep clean --ids npm-cache", "npm-cache"},
	{"windows", "%LOCALAPPDATA%/CrashDumps", Cache, "Crash dumps", "Memory dumps of crashed apps.", "sweep clean --ids crash-dumps", "crash-dumps"},
	{"windows", "%LOCALAPPDATA%", App, "Local app data", "Data and caches of apps.", "Check which app is largest.", ""},
	{"windows", "%APPDATA%", App, "Roaming app data", "Settings and data of apps.", "Check which app is largest.", ""},
	{"windows", "~/OneDrive", UserData, "OneDrive", "Files synced with OneDrive.", "Make files online-only in OneDrive.", ""},
	{"windows", "~/Videos", UserData, "Videos", "Your videos.", keep, ""},
	{"windows", "%SystemRoot%/Installer", System, "MSI repair cache", "Needed to repair and uninstall programs.", "Never delete manually.", ""},
	{"windows", "%SystemRoot%/WinSxS", System, "Component store", "Windows components and updates.", "Clean only via DISM: sweep clean --ids component-store", "component-store"},
	{"windows", "%SystemRoot%/SoftwareDistribution", System, "Windows Update files", "Update downloads and history.", "sweep clean --ids wu-download (as administrator)", "wu-download"},
	{"windows", "%SystemRoot%/Temp", Cache, "System temp files", "Temporary files of Windows and installers.", "sweep clean --ids win-temp (as administrator)", "win-temp"},
	{"windows", "%SystemRoot%", System, "Windows", "The operating system.", "Never delete.", ""},
	{"windows", "%SystemDrive%/Windows.old", System, "Previous Windows", "Kept so you can roll back a feature update.", "Settings → System → Storage → Temporary files.", "windows-old"},
	{"windows", "%ProgramFiles%", App, "Program Files", "Installed programs.", "Settings → Apps → uninstall unused ones.", ""},
	{"windows", "%ProgramFiles(x86)%", App, "Program Files (x86)", "Installed 32-bit programs.", "Settings → Apps → uninstall unused ones.", ""},
	{"windows", "%ProgramData%", App, "ProgramData", "Data shared by all users' programs.", "Do not delete manually.", ""},
	{"windows", "%SystemDrive%/Users", UserData, "User profiles", "Folders of every user on this PC.", "Look inside your own profile.", ""},
}

type compiled struct {
	re   *regexp.Regexp
	rule Rule
}

var (
	once  sync.Once
	rules []compiled
)

// compile turns patterns into anchored, case-insensitive regexes. Rules whose
// variables are unset on this machine are dropped.
func compile(home, goos string, getenv func(string) string) []compiled {
	varRe := regexp.MustCompile(`%[A-Za-z()0-9_]+%`)
	var out []compiled
	for _, r := range Rules {
		if r.OS != "" && r.OS != goos {
			continue
		}
		p, ok := r.Pattern, true
		if p == "~" || strings.HasPrefix(p, "~/") {
			if home == "" {
				continue
			}
			p = slash(home) + p[1:]
		}
		p = varRe.ReplaceAllStringFunc(p, func(v string) string {
			val := getenv(strings.Trim(v, "%"))
			if val == "" {
				ok = false
			}
			return slash(val)
		})
		if !ok {
			continue
		}
		q := regexp.QuoteMeta(strings.ToLower(strings.TrimSuffix(p, "/")))
		q = strings.ReplaceAll(q, `\*\*/`, `(?:.*/)?`)
		q = strings.ReplaceAll(q, `\*\*`, `.*`)
		q = strings.ReplaceAll(q, `\*`, `[^/]*`)
		out = append(out, compiled{regexp.MustCompile("^" + q + "$"), r})
	}
	return out
}

// slash uses "/" for both systems' separators, so rules match the same on macOS and Windows.
func slash(p string) string { return strings.ReplaceAll(p, `\`, "/") }

func match(list []compiled, path string) Match {
	p := strings.TrimSuffix(strings.ToLower(slash(path)), "/")
	for inherited := false; ; inherited = true {
		for _, c := range list {
			if c.re.MatchString(p) {
				return Match{Rule: c.rule, Inherited: inherited}
			}
		}
		parent := p[:max(strings.LastIndex(p, "/"), 0)]
		if parent == p || parent == "" || strings.HasSuffix(parent, ":") {
			return Match{Rule: Rule{Kind: Unknown}}
		}
		p = parent
	}
}

// Explain returns what path is. A path inside a known folder inherits its explanation
// (Inherited is true); a path nobody knows gets Kind Unknown and no category.
func Explain(path string) Match {
	once.Do(func() {
		home, _ := os.UserHomeDir()
		rules = compile(home, runtime.GOOS, os.Getenv)
	})
	return match(rules, path)
}
