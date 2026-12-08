# Sweep

Find what is taking your disk space, understand it, and delete only what you approve. One binary for macOS and Windows, plus a Claude Code skill that explains the results and runs the cleanup with your OK.

- **Read-only by default.** `scan`, `top` and `report` never change anything; `clean` is a dry run until `--apply`.
- **Allowlist, not heuristics.** Each category deletes only inside its own cache folders. Your documents, photos, keychains, `.git` folders and system paths are on a denylist that is checked for every file. Links are never followed.
- **Explains, doesn't guess.** Every large folder gets a kind (cache, app, system, your data, unknown) and a plain explanation. Unknown folders are never offered for cleaning.
- **No telemetry, no network, no background service.** Every deletion is written to a local audit log.

## Install

Download the archive for your system from the [Releases](../../releases) page:

| System | File |
|---|---|
| macOS, Apple Silicon | `sweep_<version>_darwin_arm64.tar.gz` |
| macOS, Intel | `sweep_<version>_darwin_amd64.tar.gz` |
| Windows, x64 | `sweep_<version>_windows_amd64.zip` |

Also download `checksums.txt`, `checksums.txt.sig` and `checksums.txt.pem`.

**Verify** (recommended). The checksum file is signed with [cosign](https://docs.sigstore.dev/) keyless signing by the release workflow:

```bash
cosign verify-blob checksums.txt --signature checksums.txt.sig --certificate checksums.txt.pem \
  --certificate-identity-regexp 'https://github.com/.+/sweep/.github/workflows/release.yml@refs/(tags/v.+|heads/main)' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

```bash
shasum -a 256 --ignore-missing -c checksums.txt
```

**macOS:**

```bash
tar xzf sweep_*_darwin_arm64.tar.gz
xattr -d com.apple.quarantine sweep 2>/dev/null; true
sudo install -m 0755 sweep /usr/local/bin/sweep
sweep version
```

The binary is not notarized yet, so a browser-downloaded copy needs the quarantine flag removed (the `xattr` line). Some categories (Trash, Safari cache) need Full Disk Access for your terminal: System Settings → Privacy & Security → Full Disk Access.

**Windows (PowerShell):**

```powershell
Expand-Archive sweep_*_windows_amd64.zip -DestinationPath $env:LOCALAPPDATA\Programs\sweep
[Environment]::SetEnvironmentVariable('Path', "$env:Path;$env:LOCALAPPDATA\Programs\sweep", 'User')
# open a new terminal, then:
sweep version
```

Admin-only categories (Windows Update cache, WER reports, Windows temp) need a terminal started with "Run as administrator".

**From source** (Go 1.27 or newer):

```bash
git clone https://github.com/evg-el/sweep.git && cd sweep && go build -o sweep ./cmd/sweep
```

## Use

```bash
sweep scan                                      # what can be freed, by safety level
sweep scan --top --json                         # the same plus the largest folders, explained
sweep top --tree                                # size tree of your home folder (macOS) or system drive (Windows)
sweep top --path ~/Library -n 30                # largest folders under a path
sweep report --open                             # interactive disk map in the browser (offline file)
sweep clean --ids npm-cache,user-temp           # dry run: shows what would go
sweep clean --ids npm-cache,user-temp --apply   # asks to confirm, then deletes
sweep categories                                # every category and what it covers
```

Levels: **safe** (caches that rebuild themselves), **review** (costs something: re-downloads, old installers, browser caches), **report** (Sweep only measures and tells you the command, e.g. Docker disk, iOS backups, Windows.old).

Exit codes: `0` ok, `1` usage error, `2` partly done (some files locked or denied), `3` safety refusal, `4` needs admin.

## Claude Code skill

The skill lets Claude scan, explain the findings, show the tree and the disk map, propose a selection, dry-run it and clean only after you say yes. It never deletes anything itself.

macOS:

```bash
mkdir -p ~/.claude/skills/sweep && cp skill/sweep/SKILL.md ~/.claude/skills/sweep/
```

Windows:

```powershell
New-Item -ItemType Directory -Force $env:USERPROFILE\.claude\skills\sweep | Out-Null
Copy-Item skill\sweep\SKILL.md $env:USERPROFILE\.claude\skills\sweep\
```

`SKILL.md` is also inside every release archive. Then ask Claude something like "what is taking my disk space?".

## Configuration

Optional. `~/Library/Application Support/Sweep/config.toml` on macOS, `%APPDATA%\Sweep\config.toml` on Windows:

```toml
project_roots = ["~/code", "~/work"]   # where node-modules looks for old projects
temp_min_age_hours = 24                 # temp files younger than this stay
node_modules_min_age_days = 30          # projects untouched for this long
extra_deny = ["~/code/keep-this"]       # never delete anything under these paths
```

Audit log: `~/Library/Logs/Sweep/` on macOS, `%LOCALAPPDATA%\Sweep\logs\` on Windows (JSON lines, kept 30 days).

## Release

Push a `v*` tag (if the push does not start the workflow: `gh workflow run release.yml -f tag=v<version>`); `.github/workflows/release.yml` runs GoReleaser, which builds the archives, writes an SPDX SBOM per archive (Syft) and signs `checksums.txt` with cosign keyless. Local dry run: `goreleaser release --snapshot --clean --skip=sign`.

The full design is in [SPEC.md](SPEC.md).

## License

MIT — see [LICENSE](LICENSE).
