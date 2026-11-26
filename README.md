# Sluice

Cut your AI coding cost from one file. Sluice works with **Claude Code**, **Codex** and **Cursor**.

You write your preferences once in `SLUICE.md`. Sluice turns them into the settings each AI tool understands, so the AI uses cheaper models, thinks only as hard as needed, reads less, and follows your project rules.

## What it does

- **Model control and lock:** choose the default model (Haiku, Sonnet, Opus), which models are allowed, and a cap on thinking effort. Locks only tighten: a project can never loosen a global lock.
- **Short command output:** noisy results (test logs, installs) are shortened before the AI reads them. Errors are always kept, and the full copy is one command away (`sluice recall`).
- **Lean project rules:** write rules once, share them with every tool, get a warning when they grow too big.
- **Code map:** a small index of every file, its functions and imports, so the AI finds code without searching.
- **Cost audit:** where your tokens and money went, with the top 3 fixes. Reads your local Claude Code and Codex logs.
- **Self-updating rules:** the AI can suggest (or add) a rule line when it learns something lasting.
- **Simple page:** `sluice ui` opens a small browser page for people who prefer not to use the terminal.

Everything stays on your machine. Sluice sends no telemetry.

## Install

**Windows (PowerShell):**

```powershell
powershell -ExecutionPolicy Bypass -File install.ps1
```

**macOS / Linux:**

```sh
sh install.sh
```

The installer puts `sluice` in `~/.sluice/bin` and adds it to your PATH (Windows does this for you). Run it inside this folder with Go installed to build from source; otherwise it downloads the latest release and checks its SHA-256 checksum before installing.

After installing, **fully restart VS Code and your terminals** once, so they see the new PATH. Without this the AI tools cannot run Sluice's hooks, and `sluice` will show a `FIX` line.

You can also build it yourself: `go build ./cmd/sluice` (Go 1.27 or newer).

## Quick start

```sh
cd your-project
sluice init      # creates SLUICE.md and the files the AI tools read
sluice           # health check: every line should say OK
sluice ui        # or use the browser page instead of the terminal
```

Edit `SLUICE.md` to change settings and write your project rules, then run `sluice sync` (it also runs by itself at each Claude Code session start).

## Commands

| Command | What it does |
|---|---|
| `sluice` | Health check, savings and current settings. Start here. |
| `sluice init` / `init --global` | Set up this project / all projects. |
| `sluice sync` | Apply edits from `SLUICE.md` now. |
| `sluice ui` | Open the simple browser page (`--no-open`, `--port N`). |
| `sluice audit` | Tokens and money report. `--days N`, `--project`, `--json`. |
| `sluice stats` | An anonymous summary (no paths or prompts) you can copy and share. Nothing is sent anywhere. |
| `sluice recall <id>` | Show the full output of a command Sluice shortened (kept 24 hours). |
| `sluice uninstall` | Remove Sluice from this project and restore your settings. `--global`, `--purge`, `--dry-run`. |
| `sluice version` / `help` | Version and credits / help. |

Every write is safe to re-run, and existing files are backed up under `~/.sluice/backups` first.

## The files

| File | Purpose |
|---|---|
| `SLUICE.md` | The only file you edit: settings on top, project rules below. |
| `AGENTS.md`, `CLAUDE.md`, `.claude/settings.json` | Generated for the AI tools. Do not edit by hand. |
| `.sluice/map.md` | The code map, refreshed every session. |

Settings can live in `~/.sluice/SLUICE.md` (global), `./SLUICE.md` (project, commit it) and `./SLUICE.local.md` (personal, not committed). Later scopes win, except locks.

The full manual with every setting explained is in `Sluice-Manual.pdf`.

## Develop

```sh
go build ./...
go vet ./...
go test ./...
scripts/build-release.ps1    # builds release files for all platforms into dist/
```

Sluice uses only the Go standard library plus `gopkg.in/yaml.v3`.

## License and credits

Copyright (c) 2026 Harshit Singh Rathore. Released under the [MIT License](LICENSE). Third-party notices are in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Developed by **Harshit Singh Rathore**

- LinkedIn: https://www.linkedin.com/in/harshit-singh-rathore-6a5395154/
- GitHub: https://github.com/rathoreharshit1
- Project (sample address, to be replaced): https://github.com/rathoreharshit1/sluice
