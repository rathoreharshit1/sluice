---
# Sluice global settings: apply to every project on this computer.
# A project's ./SLUICE.md overrides these, except locks (model.allow, model.max_effort,
# budget.daily_warn_usd), which a project can only make stricter.

profile: safe            # measure (observe only) | safe (default) | max (aggressive, opt-in)
agents: [claude, codex, cursor]

model:
  default: standard      # fast | standard | deep  (tiers survive model renames)
  allow: [fast, standard, deep]   # LOCK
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
  rules_budget_tokens: 600
  code_map: true         # each project keeps .sluice/map.md (files, functions with line numbers, imports)
  code_map_tokens: 4000

rules:
  auto_update: suggest   # off | suggest (AI proposes a rule line) | edit (AI adds it to the project's SLUICE.md)

budget:
  daily_warn_usd: 25     # LOCK
  report: [usd, quota]   # $ for API billing, quota headroom for subscriptions

privacy:
  telemetry: false       # Sluice never phones home
---

# Personal rules

<!--
Rules for every project, below this comment. Comments are never sent to the AI.
Example:

- I work on Windows with PowerShell.
- Ask before adding a new dependency.
-->
