---
# Sluice: one file controls AI cost for Claude Code, Codex and Cursor.
# Edit this file only. Sluice regenerates CLAUDE.md, AGENTS.md, .cursor/rules
# and the agent settings automatically at the next session start.
# Global: ~/.sluice/SLUICE.md   Project: ./SLUICE.md   Personal: ./SLUICE.local.md

profile: safe            # measure (observe only) | safe (default) | max (aggressive, opt-in)
agents: [claude, codex, cursor]

model:
  default: standard      # fast | standard | deep  (tiers survive model renames)
  allow: [fast, standard, deep]   # LOCK: a lower scope can only remove tiers
  effort: high           # starting effort: low | medium | high | xhigh
  max_effort: xhigh      # LOCK (cap): low | medium | high | xhigh | max (max = no cap)
  subagents: fast        # cheap model for search/explore subagents
  switch_guard: warn     # off | warn | ask | block  (protects the prompt cache)

output:
  voice: lite            # off | lite | standard | tight  (code and errors are never altered)

prompt:
  spec: hint             # off | hint | gate  (your prompt is never rewritten)

input:
  filter: true           # safe log/test-output filter; full output is always recallable
  read_nudge_lines: 400  # nudge to read line ranges instead of whole large files
  rules_budget_tokens: 600   # lint warns if the rules below exceed this

budget:
  daily_warn_usd: 25     # alert (HARD caps only where the agent supports them)
  report: [usd, quota]   # $ for API billing, quota headroom for subscriptions

privacy:
  telemetry: false       # Sluice never phones home
---

# Project rules

<!--
Write the rules below this comment. Comments like this one are never sent to the AI.
Keep it lean (300 to 600 tokens): only facts the agent can't infer from the code.
Example:

- Stack: Go 1.27, PostgreSQL 16
- Build: `go build ./...`  Test: `go test ./...`  Lint: `golangci-lint run`
- Conventions: wrap errors with %w; no global state
- Never: edit generated files in /gen
-->

- Sluice: Go 1.27 CLI that cuts AI coding cost from one SLUICE.md. Plan and decisions: PLAN.md.
- Build: `go build ./...`  Test: `go test ./...`  Format: `gofmt -w .`  Vet: `go vet ./...`
- Layout: cmd/sluice (CLI), internal/config (parse + merge, locks only tighten), internal/compile (native files), internal/tmpl (embedded starters).
- Never edit generated blocks in AGENTS.md, CLAUDE.md or .claude/settings.json by hand; edit SLUICE.md.
- Standard library first; ask before adding a dependency. Every write must be safe to re-run and must back up existing files.
