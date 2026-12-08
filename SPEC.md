# Sweep — Technical Specification (macOS + Windows MVP)

2026-11-21 · 

Sweep is a single-binary CLI for macOS and Windows plus a Claude Code skill. It finds reclaimable disk space, explains what each item is, and deletes only what the user approves. No ads, no telemetry, no background service.

## How to use this spec

1. Export this doc as Markdown and save it as `SPEC.md` in an empty repository.
2. Start Claude Code in that repository and give it one milestone at a time: *"Read SPEC.md and implement milestone M1. Stop when its acceptance criteria pass."*
3. Review each milestone before moving to the next. Safety rules (section Safety model) are non-negotiable and override any other instruction in this spec.

**Contents:** Overview and goals · Scope · Architecture · Cleanup categories · Safety model · CLI interface · JSON output · Claude Code skill · Visual report and explanations · Tech stack and CI · Testing · Milestones and acceptance

## Overview and goals

The product answers one question: *what is eating my disk, and what can I safely remove?*

**Problem.** CCleaner-style tools bundle ads, upsells and telemetry, and hide what they delete. Free analysers (WizTree, WinDirStat) show sizes but do not explain or clean. Developer junk (Docker, `node_modules`, package caches) is ignored by both.

**Goals**

- Report reclaimable space by category in under 15 seconds on a typical SSD.
- Explain every item in plain language: what it is, what happens if it is deleted, whether it regenerates.
- Delete only explicitly approved categories, with a dry run by default.
- Cover developer caches as first-class categories.
- Ship as one portable binary per OS (`sweep` on macOS, `sweep.exe` on Windows), no installer, no admin rights needed for user-level categories.

**Non-goals:** registry cleaning, "PC speed-up", driver updates, startup managers, real-time monitoring. These are low value or risky and are explicitly excluded.

## Scope

| Area | MVP (v0.1) | Later |
|---|---|---|
| OS | macOS 13+ (arm64, amd64) first; Windows 10 22H2 / 11 x64 | Windows ARM64, Linux |
| Scan | Category scan, largest folders (`top`), old installers in Downloads | Duplicate finder (v0.2) |
| Clean | Categories marked `safe` and `review` | Scheduled cleaning |
| Report-only | Hibernation file, restore points, WSL/Docker VHDX size | Guided VHDX compaction |
| UI | CLI + Claude Code skill | Optional TUI (Bubble Tea) |
| Distribution | Portable `.exe` from GitHub Releases | winget / Scoop manifest, code signing |

## macOS platform

macOS is a first-class target and the first one shipped. Everything in this spec applies to macOS with the substitutions below; where a section names Windows paths or APIs, the macOS equivalent in this section is meant. Platform code lives behind Go build tags (`_darwin.go`, `_windows.go`); the safety core, registry, scan, JSON contract and skill are shared.

**Platform mapping**

| Concern | Windows | macOS |
|---|---|---|
| Binary | `sweep.exe` | `sweep` (universal: arm64 + amd64) |
| Config | `%APPDATA%\Sweep\config.toml` | `~/Library/Application Support/Sweep/config.toml` |
| Audit log | `%LOCALAPPDATA%\Sweep\logs\` | `~/Library/Logs/Sweep/` |
| HTML reports | `%LOCALAPPDATA%\Sweep\reports\` | `~/Library/Application Support/Sweep/reports/` |
| Links not followed | reparse points, junctions | symlinks, Finder aliases are files and never resolved |
| Elevation | admin token | `euid == 0`; Sweep never calls `sudo` |
| User-file bin | Recycle Bin (`IFileOperation`) | `~/.Trash` (move, keep name unique) |
| Case-folding | always | always (APFS default is case-insensitive) |
| Privacy permission | — | Full Disk Access (TCC). `EPERM` on a protected folder gives status `blocked` with a note telling the user how to grant it; Sweep never asks for it itself |

**macOS hard denylist** (in addition to `.git` and anything outside declared roots): `/`, `/System`, `/usr`, `/bin`, `/sbin`, `/Library` (except listed subfolders), `/Applications`, `/private` (except `/private/var/folders/<user>`), `/Volumes/*` roots, `~/Documents`, `~/Desktop`, `~/Pictures`, `~/Movies`, `~/Music`, `~/Library/Mobile Documents` (iCloud Drive), `~/Library/CloudStorage`, `~/Library/Mail`, `~/Library/Messages`, `*.photoslibrary`.

### macOS categories

| ID | What | Location / method | Level | Admin |
|---|---|---|---|---|
| `user-temp` | Per-user temp files older than 24 h | `$TMPDIR` (`/private/var/folders/…/T`); regular files only, sockets and pipes skipped | safe | No |
| `trash` | User Trash | `~/.Trash`; needs Full Disk Access, otherwise `blocked` | safe | No |
| `user-caches` | App caches | `~/Library/Caches/*`, one entry per app; skip `com.apple.*` | review | No |
| `user-logs` | App logs older than 7 days | `~/Library/Logs` (not `~/Library/Logs/Sweep`) | safe | No |
| `crash-reports` | Crash and diagnostic reports | `~/Library/Logs/DiagnosticReports` | safe | No |
| `chrome-cache` / `brave-cache` / `edge-cache` / `arc-cache` | Chromium caches, all profiles | `~/Library/Caches/<vendor>/…/<profile>/Cache`, `…/Application Support/<vendor>/<profile>/{Code Cache, GPUCache}` | safe | No |
| `firefox-cache` | Firefox cache | `~/Library/Caches/Firefox/Profiles/*/cache2` | safe | No |
| `safari-cache` | Safari cache | `~/Library/Caches/com.apple.Safari`; TCC-protected, report only | report | — |
| `xcode-derived-data` | Xcode build products | `~/Library/Developer/Xcode/DerivedData` | safe | No |
| `xcode-archives` | Xcode archives | `~/Library/Developer/Xcode/Archives`; lose dSYMs for old builds | review | No |
| `ios-device-support` | iOS DeviceSupport symbols | `~/Library/Developer/Xcode/iOS DeviceSupport`; re-downloaded on next device connect | review | No |
| `simulators` | Unavailable simulators and caches | `xcrun simctl delete unavailable`; `~/Library/Developer/CoreSimulator/Caches` | safe | No |
| `homebrew` | Homebrew downloads and old versions | `brew cleanup --prune=all` | safe | No |
| `cocoapods` | CocoaPods cache | `pod cache clean --all` | safe | No |
| `npm-cache`, `yarn-cache`, `pnpm-store`, `pip-cache`, `uv-cache`, `go-build-cache`, `go-mod-cache`, `cargo-cache`, `gradle-cache`, `maven-repo`, `node-modules`, `docker` | Same as Windows | Same tools; file paths under `~` | as Windows | No |
| `docker-vm` | Docker Desktop disk image | `~/Library/Containers/com.docker.docker/Data/vms/0/data/Docker.raw`; report size and how to shrink it | report | — |
| `ios-backups` | iPhone/iPad backups | `~/Library/Application Support/MobileSync/Backup`; manage in Finder | report | — |
| `tm-snapshots` | Time Machine local snapshots | `tmutil listlocalsnapshots /` | report | — |
| `old-installers` | `.dmg`, `.pkg`, `.zip`, `.iso` older than 90 days | `~/Downloads`; moved to Trash | review | No |

## Architecture

Sweep has two layers. The Go CLI does all filesystem work. The Claude Code skill only reads its JSON and calls it.

*(architecture diagram — see the original doc)*

The skill talks only to the CLI. The CLI resolves categories from the registry, and every target path goes through the safety gate before an executor touches it. Every action is written to the audit log.

**Repository layout**

```
sweep/
├── cmd/sweep/main.go
├── internal/
│   ├── cli/          # cobra commands, human and JSON output
│   ├── category/     # registry + one file per category group
│   ├── scan/         # parallel walker, size accounting
│   ├── safety/       # allowlist, denylist, reparse check, age filter
│   ├── exec/         # file delete, Recycle Bin, external tool runner
│   ├── winapi/       # Known Folders, elevation, services, recycle bin
│   ├── audit/        # JSONL logger
│   └── config/       # config.toml loading
├── skill/sweep/SKILL.md
├── testdata/
├── .github/workflows/{ci.yml, release.yml}
├── .goreleaser.yaml
└── SPEC.md
```

A category is a Go struct registered at init: `ID`, `Group`, `Title`, `Description`, `Level`, `RequiresAdmin`, `Roots func() []string`, `Filter func(fs.DirEntry) bool`, and either a file-based or a tool-based `Clean` method.

## Cleanup categories

Every category has a stable ID, a safety level and a cleaning method. Where an official tool exists (DISM, `npm`, `pip`, `docker`), Sweep calls it instead of deleting files itself.

**Safety levels:** `safe` = regenerates automatically, no user data · `review` = recoverable but costs something (re-download, lost rollback, rebuild) · `report` = size and instructions only, Sweep never deletes.

### System

| ID | What | Location / method | Level | Admin |
|---|---|---|---|---|
| `user-temp` | User temp files older than 24 h | `%TEMP%` | safe | No |
| `win-temp` | System temp files older than 24 h | `C:\Windows\Temp` | safe | Yes |
| `recycle-bin` | Recycle Bin on all fixed drives | `SHQueryRecycleBinW` / `SHEmptyRecycleBinW` | safe | No |
| `crash-dumps` | App and kernel crash dumps | `%LOCALAPPDATA%\CrashDumps`, `C:\Windows\Minidump`, `C:\Windows\MEMORY.DMP` | safe | Partly |
| `wer-reports` | Windows Error Reporting archive | `C:\ProgramData\Microsoft\Windows\WER\ReportArchive`, `ReportQueue` | safe | Yes |
| `thumbcache` | Explorer thumbnail and icon cache | `%LOCALAPPDATA%\Microsoft\Windows\Explorer\thumbcache_*.db`, `iconcache_*.db`; skip locked files | safe | No |
| `delivery-opt` | Delivery Optimization cache | PowerShell `Delete-DeliveryOptimizationCache -Force` | safe | Yes |
| `wu-download` | Downloaded Windows Update packages | `C:\Windows\SoftwareDistribution\Download`; stop `wuauserv` and `bits`, delete, restart | review | Yes |
| `component-store` | WinSxS superseded components | Size: `DISM /Online /Cleanup-Image /AnalyzeComponentStore`; clean: `/StartComponentCleanup`. Never touch WinSxS files directly | review | Yes |
| `windows-old` | Previous Windows installation | `C:\Windows.old`; report size, explain that removing it ends rollback, point to Settings → Storage | report | — |
| `hiberfil` | Hibernation file | `C:\hiberfil.sys`; explain `powercfg /h /type reduced` or `/h off` | report | — |
| `restore-points` | System restore shadow storage | `vssadmin list shadowstorage` | report | — |

### Browsers (cache only)

| ID | What | Location / method | Level | Admin |
|---|---|---|---|---|
| `chrome-cache` | Chrome cache, all profiles | `%LOCALAPPDATA%\Google\Chrome\User Data\<profile>\{Cache, Code Cache, GPUCache}` | safe | No |
| `edge-cache` | Edge cache, all profiles | `%LOCALAPPDATA%\Microsoft\Edge\User Data\<profile>\{Cache, Code Cache, GPUCache}` | safe | No |
| `brave-cache` | Brave cache, all profiles | `%LOCALAPPDATA%\BraveSoftware\Brave-Browser\User Data\<profile>\{Cache, Code Cache, GPUCache}` | safe | No |
| `firefox-cache` | Firefox cache, all profiles | `%LOCALAPPDATA%\Mozilla\Firefox\Profiles\<profile>\cache2` | safe | No |

Browser rules: refuse to clean while the browser process is running; never touch cookies, history, passwords, sessions, extensions or `Local Storage`.

### Developer caches

| ID | What | Location / method | Level | Admin |
|---|---|---|---|---|
| `npm-cache` | npm cache | `npm cache clean --force` | safe | No |
| `yarn-cache` | Yarn cache | `yarn cache clean` | safe | No |
| `pnpm-store` | pnpm store, unreferenced packages | `pnpm store prune` | safe | No |
| `pip-cache` | pip wheel cache | `pip cache purge` | safe | No |
| `go-build-cache` | Go build cache | `go clean -cache` | safe | No |
| `go-mod-cache` | Go module cache | `go clean -modcache` | review | No |
| `cargo-cache` | Cargo registry cache | `%USERPROFILE%\.cargo\registry\cache` | safe | No |
| `nuget-cache` | NuGet local caches | `dotnet nuget locals all --clear` | review | No |
| `gradle-cache` | Gradle caches | `%USERPROFILE%\.gradle\caches` | review | No |
| `maven-repo` | Maven local repository | `%USERPROFILE%\.m2\repository` | review | No |
| `node-modules` | `node_modules` in projects untouched for 30+ days | Under configured project roots only; list each project separately | review | No |
| `docker` | Dangling images, stopped containers, build cache | Report: `docker system df`; clean: `docker system prune` (never `--volumes`) | review | No |
| `wsl-vhdx` | WSL and Docker Desktop virtual disks | `ext4.vhdx` / `docker_data.vhdx` under `%LOCALAPPDATA%`; report size, explain compaction | report | — |

A tool-based category is skipped silently when its tool is not on `PATH`.

### User files

| ID | What | Location / method | Level | Admin |
|---|---|---|---|---|
| `old-installers` | `.exe`, `.msi`, `.iso`, `.zip` older than 90 days | `%USERPROFILE%\Downloads` (resolved via Known Folder API); moved to Recycle Bin, not deleted | review | No |

## Safety model

Sweep can only delete inside paths that a category definition explicitly declares. Everything else is unreachable by design. These rules override every other part of this spec.

1. **Dry run by default.** `clean` without `--apply` only prints what would be removed and the total size.
2. **Explicit selection.** `clean` requires category IDs (`--ids`). There is no "clean everything" flag. Interactive confirmation is required unless `--yes` is passed.
3. **Path allowlist.** Each category declares its root paths. Before any delete, the resolved absolute path must be inside one of those roots (compared after `filepath.Clean` and case-folding).
4. **Hard denylist.** Refuse any target that is, or is inside: a drive root, `C:\Windows` (except the listed subfolders), `System32`, `SysWOW64`, `Program Files`, `Program Files (x86)`, `ProgramData` (except WER), the user's Documents, Desktop, Pictures, Videos, Music, OneDrive, and any `.git` directory.
5. **No link following.** Never follow symlinks, junctions or other reparse points (`FILE_ATTRIBUTE_REPARSE_POINT`). Delete the link itself only when it sits inside an allowed root.
6. **Age filter.** Temp categories only touch files not modified in the last 24 hours, to avoid breaking running installers.
7. **Locked files.** A sharing violation or access-denied error skips the file, counts it and continues. Never kill processes or schedule delete-on-reboot.
8. **Admin separation.** Detect elevation at startup. Admin-only categories are reported as `requires_admin` and skipped when not elevated. Sweep never self-elevates.
9. **Recycle Bin for user files.** Anything under the user profile that is not a cache (`old-installers`) goes to the Recycle Bin (`IFileOperation` with `FOFX_RECYCLEONDELETE`). Caches are deleted permanently.
10. **Audit log.** Every run appends JSON Lines to `%LOCALAPPDATA%\Sweep\logs\YYYY-MM-DD.jsonl`: timestamp, category, path, bytes, action, result, error. Logs older than 30 days are removed.
11. **No network, no telemetry.** The binary makes no outbound connections.

## CLI interface

Six commands; every command supports `--json` for machine output, which the Claude Code skill uses.

| Command | Purpose | Key flags |
|---|---|---|
| `sweep scan` | Measure all (or selected) categories and the largest paths, no changes | `--ids`, `--level safe\|review\|report`, `--json` |
| `sweep clean` | Remove selected categories | `--ids` (required), `--apply`, `--yes`, `--json` |
| `sweep top` | Largest folders under a path, with explanations | `--path` (default `C:\`), `--depth` (default 2), `-n` (default 20), `--tree`, `--json` |
| `sweep report` | Interactive HTML disk map | `--html`, `--out`, `--open`, `--path` |
| `sweep categories` | List category definitions with descriptions | `--json` |
| `sweep version` | Version, commit, build date | — |

Examples:

```
sweep scan --json
sweep clean --ids user-temp,npm-cache,chrome-cache            # dry run
sweep clean --ids user-temp,npm-cache,chrome-cache --apply    # asks to confirm
sweep top --path C:\Users\zhenya -n 30
```

Configuration lives in `%APPDATA%\Sweep\config.toml`: project roots for `node-modules`, age thresholds, extra denylist paths. Missing file = defaults.

| Exit code | Meaning |
|---|---|
| 0 | Success |
| 1 | Usage error |
| 2 | Partial success: some items skipped (locked, access denied) |
| 3 | Safety refusal: a target failed the allowlist or denylist check |
| 4 | Requires admin |

## JSON output

The `scan --json` output is the contract between the CLI and the skill; changing it requires bumping `schema_version`.

```json
{
  "schema_version": 1,
  "generated_at": "2026-11-21T11:45:00+01:00",
  "elevated": false,
  "drives": [
    { "root": "C:\\", "total_bytes": 511000000000, "free_bytes": 38000000000 }
  ],
  "categories": [
    {
      "id": "npm-cache",
      "group": "developer",
      "title": "npm cache",
      "description": "Downloaded package tarballs. npm re-downloads them on demand.",
      "level": "safe",
      "requires_admin": false,
      "status": "ok",
      "bytes": 4831838208,
      "items": 182344,
      "paths": ["C:\\Users\\zhenya\\AppData\\Local\\npm-cache"],
      "method": "tool:npm cache clean --force",
      "notes": []
    }
  ],
  "top_paths": [
    {
      "path": "C:\\Users\\zhenya\\AppData\\Local\\Docker\\wsl",
      "bytes": 140015390720,
      "share_of_drive": 0.274,
      "kind": "cache",
      "title": "Docker Desktop virtual disk",
      "explanation": "Images, containers, build cache and volumes of Docker Desktop.",
      "action": "docker system prune, then compact the VHDX",
      "category_id": "docker",
      "level": "review"
    }
  ],
  "total_reclaimable_bytes": { "safe": 9200000000, "review": 21400000000 }
}
```

`status` is one of `ok`, `empty`, `not_found` (tool or folder missing), `requires_admin`, `blocked` (e.g. browser running), `error`. The `clean --json` output reuses the same entries with `freed_bytes`, `skipped_items` and `errors[]` added.

## Claude Code skill

The skill adds judgment on top of the CLI: it reads the JSON, explains it like a sysadmin would, and asks before running `clean`. It never deletes anything itself.

Location in the repo: `skill/sweep/SKILL.md`, installed by copying to `%USERPROFILE%\.claude\skills\sweep\`.

**Required behaviour**

1. Check `sweep version`; if missing, tell the user how to install it and stop.
2. Run `sweep scan --json`. Start with free space per drive, then the explained findings list (see Visual report and explanations).
3. Paste the output of `sweep top --tree` in a code block, then offer the HTML disk map.
4. Show a short table of categories grouped by level: `safe` first, then `review`, then `report`. For each `review` item, state the cost in one line ("Gradle will re-download dependencies on the next build").
5. Propose a selection (default: all `safe` items over 100 MB) and ask the user to confirm or edit it.
6. Run `clean --ids …` as a dry run, show the result, then run with `--apply --yes` only after explicit approval.
7. Report freed space and anything skipped, with the reason (locked, admin required, browser running).
8. For `report` items, give the exact command or Settings path and let the user run it.

**Hard rules for the skill**

- Never call `Remove-Item`, `del`, `rm`, `rmdir` or any delete command directly. Only `sweep clean`.
- Never pass `--apply` without the user's approval in the current conversation.
- Never run elevated commands; if admin is needed, tell the user to rerun the terminal as administrator.
- Never suggest registry edits or disabling Windows services.

```markdown
---
name: sweep
description: Find and safely remove junk files on Windows (temp, caches, crash dumps, developer caches, Docker). Use when the user asks what is taking disk space, wants to free space, or mentions a full C: drive.
---

# Sweep

Use the `sweep` CLI for all scanning and cleaning. Never delete files with shell commands.

## Workflow
1. `sweep scan --json` → summarise by level (safe / review / report).
2. Explain review items and their cost in one line each.
3. Propose a selection; wait for the user to confirm.
4. `sweep clean --ids <ids> --json` (dry run) → show.
5. After approval: `sweep clean --ids <ids> --apply --yes --json`.
6. Report freed bytes, skipped items and reasons.
```

## Visual report and explanations

After every scan the user sees where the space went in three forms: an explained list of the biggest paths, a folder tree in the chat, and an interactive disk map in the browser.

### 1. Explained findings

The skill opens its answer with the 10–15 largest findings, sorted by size. One finding per entry, always in this shape:

```
C:\Users\zhenya\AppData\Local\Docker\wsl — 130.4 GB
  What:   Docker Desktop virtual disk (images, containers, build cache, volumes)
  Action: docker system prune, then compact the VHDX — frees up to ~90 GB
  Level:  review

C:\Users\zhenya\AppData\Local\npm-cache — 4.8 GB
  What:   npm package cache; npm re-downloads packages when needed
  Action: sweep clean --ids npm-cache
  Level:  safe
```

- Full absolute path, never shortened, so the user can paste it into Explorer.
- Sizes use 1024-based units labelled GB/MB, one decimal, to match Explorer.
- "What" is one plain sentence; "Action" is a command or a Settings path, or "Keep — this is your data".
- Large folders that are **not** junk (games, VMs, photos, projects) are still listed and marked `user data`, so the user understands the whole picture.

### 2. Where explanations come from

The CLI owns a knowledge base, `internal/knowledge`: an ordered list of path patterns, each with `kind`, `title`, `explanation`, `action` and an optional category ID. The first match wins.

| Pattern (example) | Kind | Explanation |
|---|---|---|
| `%LOCALAPPDATA%\Docker\wsl\**\*.vhdx` | cache | Docker Desktop virtual disk |
| `%LOCALAPPDATA%\Packages\*\LocalState\ext4.vhdx` | user data | WSL Linux distribution disk |
| `**\node_modules` | cache | npm dependencies of the parent project |
| `C:\Windows\Installer` | system | MSI repair cache — never delete manually |
| `C:\Windows\WinSxS` | system | Component store — clean only via DISM |
| `**\steamapps\common` | user data | Installed Steam games |
| `%LOCALAPPDATA%\Temp` | cache | Temporary files of apps |

The MVP ships at least 40 patterns. A path with no match gets `kind: unknown`. The skill may add its own best guess, prefixed with "Likely:", but an unknown path is never offered for cleaning.

### 3. Folder tree in the chat

`sweep top --tree` prints a size tree the skill pastes into a code block. It shows depth 3, only nodes over 1 GB or over 5% of their parent, with bars scaled to the drive and a short label from the knowledge base.

```
C:\                                412.0 GB used of 476.0 GB
├─ Users\zhenya                    188.2 GB ██████████████
│  ├─ AppData\Local                142.7 GB ██████████▌
│  │  ├─ Docker                    130.4 GB █████████▋   ← Docker disk (review)
│  │  └─ npm-cache                   4.8 GB ▍            ← npm cache (safe)
│  └─ Downloads                     31.0 GB ██▍          ← 12 old installers (review)
├─ Windows                          38.5 GB ███
│  └─ SoftwareDistribution           6.1 GB ▌            ← update cache (review, admin)
└─ Program Files                    54.9 GB ████▌        ← installed apps
```

Numbers above are illustrative only.

### 4. Interactive disk map (HTML)

`sweep report --html [--out <file>] [--open]` writes one self-contained HTML file: data embedded as JSON, inline JS and CSS, no CDN, no network calls. Default location: `%LOCALAPPDATA%\Sweep\reports\report-YYYYMMDD-HHMM.html`.

- **Treemap** of folders (squarified), rectangle area = size. Colour = safety: safe green, review amber, system grey, user data neutral, unknown hatched.
- **Drill-down:** click a rectangle to zoom in; breadcrumb path at the top to go back.
- **Tooltip:** full path, size, share of drive, the knowledge-base explanation and action.
- **Side panel:** the same explained findings list as in chat, with a copy button for each path and command.
- **Budget:** nodes under 0.1% of the drive are merged into "other"; the file stays under 2 MB.
- The page only displays; it cannot delete anything.

The skill offers the map after every scan ("Open the disk map?") and runs `report --html --open` when the user agrees.

## Tech stack and CI

Go was chosen for a single static `.exe` with no runtime, fast parallel file walking and direct Win32 access.

| Concern | Choice |
|---|---|
| Language | Go, latest stable release, `CGO_ENABLED=0` |
| CLI framework | `spf13/cobra` |
| Win32 calls | `golang.org/x/sys/windows` (Known Folders, reparse points, elevation token, Recycle Bin APIs, service control) |
| Config | `pelletier/go-toml/v2` |
| Output | `encoding/json`; human tables via `text/tabwriter` |
| Lint | `golangci-lint` |
| Release | GoReleaser: `sweep_<ver>_windows_amd64.zip` + `checksums.txt` |

**GitHub Actions**

- `ci.yml` on every push and PR, `windows-latest` runner: `go vet`, `golangci-lint`, `go test -race ./...`, build.
- Security job: `govulncheck ./...`, Trivy filesystem scan (`trivy fs --scanners vuln,secret .`), fail on HIGH or CRITICAL.
- `release.yml` on tag `v*`: GoReleaser, SBOM (Syft, SPDX), checksums signed with cosign keyless.
- Dependabot for Go modules and Actions; Actions pinned by commit SHA.

**Performance targets:** `scan` under 15 s and `top --depth 2` on `C:\` under 60 s on an SSD with 500k files. Walk with a bounded worker pool (default `runtime.NumCPU()`), using `FindFirstFileExW` with `FIND_FIRST_EX_LARGE_FETCH` where `filepath.WalkDir` is too slow.

## Testing

The safety layer must reach 100% statement coverage; the rest targets 80%.

**Unit tests (any OS where possible)**

- Allowlist and denylist checks: path traversal (`..`), mixed case, trailing separators, UNC paths (`\\?\C:\`), 8.3 short names.
- Age filter boundaries (23 h 59 m vs 24 h 01 m).
- JSON output matches a golden file for a fixed fake filesystem.
- Category registry: every category has an ID, level, roots and description; IDs are unique.

**Integration tests (****`windows-latest`****, build tag ****`integration`****)**

- Create a fake profile in a temp dir with caches, a junction pointing at a "Documents" folder, and a locked file. Assert: caches removed, junction target untouched, locked file skipped with exit code 2.
- Dry run leaves the filesystem byte-identical (hash before/after).
- Non-elevated run reports admin categories as `requires_admin` and never touches them.
- `old-installers` items land in the Recycle Bin, not deleted.

**Manual checklist before each release:** run on a real Windows 11 VM snapshot, scan, clean all `safe` categories, reboot, confirm Windows Update, browsers and Explorer work.

## Milestones and acceptance criteria

Build the safety layer first, then add categories on top of it; each milestone ends with green CI.

1. **M1 — Skeleton and safety core.** Repo layout, cobra commands, category registry, `internal/safety` (allowlist, denylist, reparse-point check, age filter), audit log, CI. Categories: `user-temp`, `recycle-bin` (Windows) / `trash` (macOS), `npm-cache`. macOS is the primary platform for M1; Windows code compiles and passes unit tests in CI.
   - `scan --json` and `clean --ids …` (dry run and `--apply`) work for the three categories.
   - Safety unit tests at 100% coverage; junction integration test passes.
2. **M2 — User-level categories.** All browser and developer categories, `crash-dumps` (user part), `thumbcache`, `old-installers` with Recycle Bin. macOS: browser caches (Chrome, Brave, Edge, Arc, Firefox), `user-caches`, `user-logs`, `crash-reports`, Xcode and Simulator caches, `homebrew`, `cocoapods`, `old-installers` to Trash via Finder. `node-modules` moves to M3 because it needs project roots from `config.toml`.
   - Browser categories return `blocked` while the browser runs.
   - Missing tools return `not_found`, not an error.
3. **M3 — Admin categories, `top`, config.** `win-temp`, `wer-reports`, `delivery-opt`, `wu-download`, `component-store`, all `report` categories, `top`, `config.toml`. macOS: report categories `safari-cache`, `docker-vm`, `ios-backups`, `tm-snapshots`; `node-modules` (moved from M2); `uv-cache` added after a real scan found 13 GB in it. `sweep top` defaults to the home folder on macOS (walking `/` double-counts the data volume through firmlinks). A root that is itself denylisted is skipped with a note; a denied path found inside an allowed root still aborts with exit 3. `component-store` reports no size in M3: AnalyzeComponentStore takes minutes and would break the scan budget.
   - Non-elevated run never touches admin categories.
   - `wu-download` restarts `wuauserv` and `bits` even when deletion fails.
4. **M4 — Explanations and visual report.** `internal/knowledge` with 40+ patterns, `top_paths` in JSON, `top --tree`, `report --html`. `top_paths` comes from `scan --top` (opt-in: walking a whole disk breaks the 15 s scan budget). `top --tree` walks 3 levels and shows folders of at least 1 GB or 5% of their parent; `report` walks 4 levels, merges folders under 0.1% of the drive into "other", and writes to Sweep's reports folder (0600) unless `--out` is given. The report is one HTML file with the data embedded and a `default-src 'none'` CSP; it can only copy paths and commands, never delete.
   - Every path in `top_paths` has a `kind`; unknown paths are never marked cleanable.
   - The HTML report opens offline, makes no network requests, and stays under 2 MB on the reference machine.
   - Tree output renders correctly in Windows Terminal and in a Claude Code code block.
5. **M5 — Skill and release.** `SKILL.md`, README with install steps, GoReleaser, SBOM, signed checksums, `v0.1.0` tag. Archives: `darwin_amd64`, `darwin_arm64` (tar.gz) and `windows_amd64` (zip), each with README and SKILL.md; one SPDX SBOM per archive; `checksums.txt` signed by cosign keyless in `release.yml` (not testable locally, verified on the first tagged run). The skill installs to `~/.claude/skills/sweep/` on macOS. The macOS binary is not notarized in v0.1, so the README tells users to clear the quarantine flag. All Actions are pinned by commit SHA; Dependabot updates them.
   - A fresh Claude Code session with the skill installed completes explained findings → tree → propose → dry run → approve → clean without calling any delete command directly.

**Definition of done for v0.1**

- All categories in the tables above implemented with the stated level and method
- Dry run is the default and leaves the filesystem unchanged
- No path outside declared roots can be deleted (tested)
- `scan` under 15 s on the reference machine
- CI green: tests, lint, govulncheck, Trivy
- Release zip, checksums and SBOM published on GitHub
