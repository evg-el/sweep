---
name: sweep
description: Find out what is taking disk space and safely free it on macOS or Windows (caches, temp files, logs, crash reports, browser caches, developer caches like npm/pip/uv/Go/Gradle/Xcode, Docker, old installers). Use when the user asks what is eating their disk, wants to free space, says the disk or C: drive is full, or asks about a large folder.
---

# Sweep

All scanning and cleaning goes through the `sweep` CLI. It measures, explains and deletes only inside allowlisted cache folders, and every deletion is a dry run until `--apply`.

## Hard rules

- Never delete, move or empty anything yourself: no `rm`, `rmdir`, `del`, `Remove-Item`, `trash`, `find -delete`, `docker prune` or similar. The only way to delete is `sweep clean`.
- Never pass `--apply` unless the user approved that exact list of category IDs in this conversation, after seeing the dry run.
- Never run `sudo`, an elevated shell, or anything that changes system settings, services or the registry. If a category needs admin, tell the user how to rerun it themselves.
- An item with `kind: unknown` is never offered for cleaning. You may add a guess, prefixed with "Likely:".
- Items with kind `user data` (photos, movies, projects, Downloads, VMs) are shown so the picture is complete, with the action "Keep — this is your data" or a suggestion the user reviews them by hand.

## Workflow

1. **Check the CLI.** Run `sweep version`. If it is missing, say how to install it (see the README of the sweep repository: download the release archive, verify the checksum, put `sweep` on PATH) and stop.

2. **Scan.** Run `sweep scan --top --json` (takes up to a minute with `--top`; without it, about 15 s). From the JSON:
   - Start with free space per drive (`drives[]`: `free_bytes` of `total_bytes`).
   - Then the **explained findings**: the 10–15 largest entries of `top_paths`, sorted by size, each in this shape:

     ```
     /Users/me/.cache/uv — 13.1 GB
       What:   uv package cache; uv re-downloads packages when needed
       Action: sweep clean --ids uv-cache
       Level:  safe
     ```

     Full absolute path, never shortened. Sizes in 1024-based GB/MB with one decimal. "What" is the `explanation`, "Action" the `action`, "Level" the `level` or, if empty, the `kind`.

3. **Tree.** Run `sweep top --tree` and paste its output unchanged inside a code block. Then ask: "Open the disk map?" If yes, run `sweep report --open` (on Windows the same command opens the default browser). The page is offline and read-only.

4. **Categories table.** Group `categories[]` with `status` `ok` and `bytes > 0` by level: `safe` first, then `review`, then `report`. One row each: ID, title, size. For each `review` item, state the cost in one line (for example "Gradle re-downloads dependencies on the next build", "old installers in Downloads go to the Trash"). Also mention, briefly:
   - `blocked`: the app is running (e.g. close Chrome), or macOS needs Full Disk Access for the terminal (System Settings → Privacy & Security → Full Disk Access). Use the note text from `notes[]`.
   - `requires_admin`: rerun the terminal as administrator (Windows) — never do it yourself.
   - `not_found` and `empty`: skip silently.

5. **Propose.** Default selection: all `safe` categories over 100 MB. Show it as a comma-separated ID list and ask the user to confirm or edit it. Do not include `report` categories — they have no cleaner.

6. **Dry run.** Run `sweep clean --ids <ids> --json` (no `--apply`). Show what would be removed per category and the total.

7. **Apply, only after approval.** When the user says yes to that list, run `sweep clean --ids <ids> --apply --yes --json`. If they change the list, dry-run the new list first.

8. **Report the result.** Total `freed_bytes`, then per category anything with `skipped_items > 0` or `errors[]`, with the reason (file in use, permission denied, app running). Exit codes: 0 ok, 2 partial (some items skipped), 3 safety refusal (a path failed the safety check — report it, do not work around it), 4 needs admin.

9. **Report-only items** (`level: report`, e.g. Docker disk, iOS backups, Time Machine local snapshots, Windows.old, hiberfil.sys): give the exact command or Settings path from `notes[]` / `top_paths[].action` and let the user run it.

## Other commands

- `sweep top --path <dir> --json` — largest folders under a folder the user asks about, with explanations.
- `sweep categories --json` — what each category ID covers.
- Config (project roots for `node-modules`, age thresholds, extra denied paths): `~/Library/Application Support/Sweep/config.toml` on macOS, `%APPDATA%\Sweep\config.toml` on Windows.
