---
# Sluice: one file controls AI cost for Claude Code, Codex and Cursor.
# Edit only this file. Sluice regenerates AGENTS.md, CLAUDE.md, .claude/settings.json and
# .sluice/map.md at the next Claude Code session (or when you run `sluice sync`).
# Global: ~/.sluice/SLUICE.md   Project: ./SLUICE.md   Personal: ./SLUICE.local.md

profile: safe            # measure (observe only) | safe (default) | max (aggressive, opt-in)
agents: [claude, codex, cursor]

model:
  default: standard      # model each session starts on: fast (Haiku) | standard (Sonnet) | deep (Opus)
  allow: [fast, standard, deep]   # LOCK: models you may switch to; a project can only remove tiers
  effort: high           # starting thinking effort: low | medium | high | xhigh
  max_effort: xhigh      # LOCK (cap): low | medium | high | xhigh | max (max = no cap)
  subagents: fast        # model for helper agents (search, exploration)
  switch_guard: warn     # off | warn | ask | block  (switching models mid-session rebuilds the cache)

output:
  voice: lite            # off | lite | standard | tight  (code and errors are never altered)

prompt:
  spec: hint             # off | hint | gate  (your prompt is never rewritten)

input:
  filter: true           # shorten noisy command output; errors kept; full copy via `sluice recall`
  read_nudge_lines: 400  # ask agents to read line ranges instead of whole files above this size
  rules_budget_tokens: 600   # `sluice` warns when the rules below grow past this
  code_map: true         # keep .sluice/map.md: every file's functions/classes with line numbers + imports
  code_map_tokens: 4000  # size limit for the code map

rules:
  auto_update: suggest   # off | suggest (AI proposes a new rule line) | edit (AI adds it to this file)

budget:
  daily_warn_usd: 25     # LOCK: alert level (HARD caps only where the agent supports them)
  report: [usd, quota]   # $ for API billing, quota headroom for subscriptions

# prices:                # optional: $ per million tokens for models Sluice doesn't know (e.g. Codex)
#   gpt-5.6-luna: {input: 1.25, output: 10, cache_read: 0.125}

privacy:
  telemetry: false       # Sluice never phones home
---

# Project rules

<!--
Write your rules below this comment, one short line each. Comments are never sent to the AI.
Only facts the AI can't work out from the code. Keep it under ~600 tokens.
With rules.auto_update, the AI proposes (or adds) new lines here as it learns the project.

Example (copy, uncomment by moving it below this comment, and edit):

- Stack: Python 3.12, FastAPI, PostgreSQL 16
- Run: `uvicorn app.main:app --reload`  Test: `pytest -q`  Lint: `ruff check .`
- Layout: app/api (routes), app/services (logic), app/models (DB); see .sluice/map.md
- Conventions: type hints everywhere; services never import from api
- Never: commit .env or keys; edit files in migrations/ by hand
-->
