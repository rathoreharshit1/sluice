<!-- sluice:begin (generated from SLUICE.md; edit that file, not this block) -->
# Project rules

- Sluice: Go 1.27 CLI that cuts AI coding cost from one SLUICE.md. Plan and decisions: PLAN.md.
- Build: `go build ./...`  Test: `go test ./...`  Format: `gofmt -w .`  Vet: `go vet ./...`
- Layout: cmd/sluice (CLI), internal/config (parse + merge, locks only tighten), internal/compile (native files), internal/tmpl (embedded starters).
- Never edit generated blocks in AGENTS.md, CLAUDE.md or .claude/settings.json by hand; edit SLUICE.md.
- Standard library first; ask before adding a dependency. Every write must be safe to re-run and must back up existing files.

## Working style (Sluice)

- Answer directly: no preamble, filler or recap. Use full sentences.
- Keep code, commands, paths, numbers and error messages exactly as they are. Never drop a negation.
- For destructive operations and security warnings, explain fully in plain prose.
- Read files by line range and cite `file:line`; avoid reading whole files over 400 lines.

## Project tools (Sluice)

- Code map: `.sluice/map.md` lists every source file with its functions/classes (`name:line`) and internal imports. Check it first to find code, then read only the lines you need.
- Rules upkeep: when you learn a lasting project fact (build/test command, convention, pitfall) that these rules lack, end your reply with one suggested line (15 words max) for the "Project rules" section of `SLUICE.md`.
<!-- sluice:end -->
