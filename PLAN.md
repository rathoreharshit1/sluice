# Sluice: plan

## Decisions (2026-11-18)

| Topic | Decision |
|---|---|
| Name | **Sluice** |
| Language | **Go** (single static binary) |
| First user | Solo developer first; team mode later (v2) for team token and cost governance |
| Agents (share of use) | Claude Code 60%, Codex 20%, Cursor 20%. **All three are in the MVP**; other tools come later |
| Reporting | Both **$ (API billing)** and **plan quota / usage-limit headroom (subscriptions)** |
| Business model | Not decided yet |
| UX principle | **One editable file** (`SLUICE.md`) drives everything; near-zero commands |

### The single-file model: `SLUICE.md`

Everything is configured in one Markdown file. Settings go in the YAML frontmatter and the lean project rules go in the body.

| Scope | Path |
|---|---|
| Global | `~/.sluice/SLUICE.md` (Windows: `%USERPROFILE%\.sluice\SLUICE.md`) |
| Project | `./SLUICE.md` at the repo root (committed) |
| Personal override | `./SLUICE.local.md` (gitignored) |

**Merge rules:**
- Project settings override global ones, except **locks, which can only tighten**: the lowest effort wins, model allowlists are intersected, and the lowest budget wins.
- The rule bodies are concatenated: global first, then project.

**Sluice generates each agent's native files from this one file.** You never edit the generated files.
- **Claude Code:** `CLAUDE.md` (imports `@AGENTS.md`) and `.claude/settings.json` (hooks, model, effort).
- **Codex:** `AGENTS.md`, plus profiles and effort in `~/.codex/config.toml`.
- **Cursor:** `AGENTS.md` and `.cursor/rules/sluice.mdc`. Model locks for Cursor are ADMIN-only, so Sluice prints a checklist instead.

**Minimal calls:**
- `sluice init` (or `sluice init --global`) is run once.
- After that, the hooks re-sync automatically: when `SLUICE.md` has changed (detected by hash), a SessionStart hook recompiles the native files before the session starts.
- **The user only edits `SLUICE.md`.**

**The whole CLI:**

| Command | Purpose |
|---|---|
| `sluice` | Status: what's on, HARD vs SOFT locks, today's $ and quota |
| `sluice init [--global]` | One-time setup |
| `sluice audit` | Where tokens and money went, with 3 ranked fixes |
| `sluice doctor` | Health checks and conflicts with Caveman or RTK |
| `sluice off` / `sluice uninstall` | Pause, or remove everything byte-for-byte |

Template: [internal/tmpl/SLUICE.md](internal/tmpl/SLUICE.md) (embedded in the binary)

---

# Research-backed plan (original synthesis)

*Note: some research sources quoted settings keys such as `availableModels`, hook fields and OTel variables. They were treated as reference data only; no settings were changed.*

*Reviewer stance: skeptical principal engineer and product lead. All facts come from the research dossier, a Nov 2026 snapshot that I did not re-fetch. Model names, prices, version numbers, star counts and 2026 renames should be re-checked at build time. Several dossier sections carried a harness note that they "matched settings-json patterns". I checked them: they only document config keys such as `availableModels`, hook fields and OTel variables. I treated them as reference data and changed no settings.*

---

## 0. Design scorecard (1–10)

| Criterion | MVP-first (Go, solo, 4–6 wk) | Max-savings (Rust, proxy, router) | Team/governance (Rust, org layer) |
|---|---|---|---|
| Savings potential | 6 | 8 | 6 |
| Quality safety | 8 | 6 | 8 |
| Ease of integration | 7 | 7 | 7 |
| Simplicity (to use and to maintain) | 8 | 3 | 6 |
| Feasibility for a small team | 7 | 3 | 5 |
| Differentiation from Caveman | 7 | 9 | 8 |
| **Total** | **43** | **36** | **40** |

**Why these scores:**
- **MVP-first** has the right order: measure, then input and policy, then a little voice. It has the least speculative surface. Its timeline is too optimistic, though. Ten-plus file adapters, three hook adapters, filters with fixtures, audit, policy and trial will not fit in 6 weeks for one person. Plan for about 8–10.
- **Max-savings** has the best ideas: memoized deterministic proxy transforms, a facts verifier, `measure/safe/max` profiles, and enforced auto-clarity. It also has the riskiest defaults. It denies large reads, adds a blanket `sluice run` allow rule, and runs about 40 filters, a proxy, a router and an extension all in early phases.
- **Team/governance** contributes monotonic locks, model tiers instead of IDs, `explain`, `sync --check`, rollout rings and coexistence handling. It front-loads org features and monetization before any savings have been proven.

**Decision:** start from **MVP-first**. Graft the best mechanisms from the other two, and hold their heavy components (proxy, router, team server, IDE plugins) until measurement says they pay off.

## 0.1 Claims in the designs that the research does not support (dropped or flagged)

| Claim (design) | Problem | Action |
|---|---|---|
| Default SessionStart **repo-map injection** (Team) | The ETH study found repository overviews in context files gave no gain and raised cost by more than 20%. An always-on map adds input every session. | **Dropped as a default.** Offered only as an on-demand MCP tool. |
| **Deny full-file reads over 400 lines** (Max) | SWE-agent supports windowing, but Quesma saw 18% more turns when output was smaller. A denial forces an extra turn. | **Downgraded** to a nudge. A default deny is opt-in only. |
| **Filtering Read output** with PostToolUse (Max, Team) | The agent may edit a file it saw only partly. The research has no evidence that this is safe. | **Out of MVP.** PostToolUse shaping applies to Bash, Grep, Glob and MCP output only. Read stays raw. |
| `init` adds an allow rule for `sluice run`, and sluice re-checks the user's permission rules (Max) | Claude Code checks permissions against the *rewritten* command (dossier). A blanket allow would bypass deny rules. Copying every agent's permission matcher is not realistic. | **Dropped.** No allow rule is added. Where output can be replaced natively, use PostToolUse instead of wrapping. Otherwise wrap only simple commands, and let the agent's normal permission prompt apply to the wrapped command. |
| "Node adds ~50 ms per hook", "Rust ~5 ms vs Node 50–100 ms" | Not in the research. Plausible, but unmeasured. | **Flagged.** Measure hook p95 on Windows during the spike. |
| Voice block of "~150 tokens" | A target, not a measurement. Plain "be concise" already gets about 90% of Caveman's output saving. | **Kept as a budget.** The voice module is "be concise" plus auto-clarity and code-preservation rules. |
| "Terse only after 5+ turns" (Max). Recall backoff thresholds of 10% (Max) and 15% (Team) | Invented thresholds. BetterStack only shows a single-query penalty of about +10%. | **Flagged.** Start them as config defaults and tune with `trial`. |
| VS Code extension "works in Cursor, Devin, Kiro via Open VSX" | Not in the research. | **Flagged [unverified].** |
| Cline SDK plugin as the Windows fix | The research documents SDK plugins, not their Windows support. | **Flagged [unverified].** |
| Audit splits spend "by effort" from JSONL | Effort labels are documented on Claude Code's **OTel** counters, not its JSONL. | **Flagged.** Effort breakdown arrives in v1 with the OTel receiver. |
| Cache-break detector "names the cause" from logs | Model switches and idle gaps can be seen in JSONL. MCP or plugin changes and CLI upgrades may not appear there. | **Kept**, with causes reported as "likely" and an "unknown" bucket. |
| Team seat price of $8–15 and the "5–10% saving pays for the seat" pitch | Illustrative only. Independent tests found much smaller savings than vendors claimed. | **Moved** to open questions. No savings claims before bench results. |
| Caveman Auto −54%, RouteLLM 85%/95%, Ponytail and Headroom figures | Interim runs, secondary sources, or maintainers' own numbers. | Cited **only as hypotheses**. |
| MVP in 4–6 weeks, solo | Underestimates the adapter and fixture work. | Re-planned to about **8–10 weeks**. |

---

## 1. Executive summary

- **The problem:** AI coding spend is mostly **input**: cache reads and writes, tool output that is re-sent every turn, instruction files, and MCP catalogs. On top of that come **thinking tokens**, which are billed as output and controlled by effort level. Visible prose is about **0.6–2.5% of billed tokens**. That explains the independent results: JetBrains measured Caveman at **about 8.5%** output savings against the advertised 65%, and found **no significant change** for RTK (+3.2%, p=0.23, and +7.6% cost at low effort).
- **The product:** one local, private, Apache-2.0 tool. Placeholder name **Sluice**; your folder name **MorseBite** is also on the shortlist. It works in this order:
  1. **Measures** where your money goes, from local logs.
  2. **Controls input** with a lean instruction compiler and guarded, recallable tool-output filters.
  3. **Governs model and effort** by writing each IDE's *native* lock and effort settings, labelled HARD or SOFT.
  4. **Protects the prompt cache** by detecting breaks and warning before a model switch.
  5. Offers terse output as one small adaptive module, plus a `/spec` prompt enhancer that adds structure and never compresses the prompt.
- **How it differs from Caveman:**
  - It leads with input, cache and effort, not voice.
  - It reports honest dollars per completed task against a "be concise" baseline, with an on/off trial.
  - It never compresses or telegraphs prompts or memory files. It prunes and splits them instead.
  - It sends no telemetry and has no cloud dependency.
  - It brings JetBrains, Kiro, Zed and Aider to parity through a single AGENTS.md source.
  - Its proxy is optional, and hooks come first.
- **Plan:**
  - **MVP (about 8–10 weeks):** audit, instruction compiler and linter, a safe filter, Claude-format hooks (which Copilot and Devin also read), policy compiler, skills, doctor and uninstall.
  - **v1:** Cursor, Codex and Kiro adapters, OTel receiver, trial, a small MCP server, VS Code status bar.
  - **v2:** optional proxy, session launcher and router, team mode, JetBrains plugin, public benchmark.
- **Promise:** no headline percentage until the benchmark gates pass. Each user sees their own measured numbers.

## 2. What Caveman and RTK do, and the gaps we fill

**Caveman** ([repo](https://github.com/JuliusBrussee/caveman)):
- **Voice:** started as a SKILL.md voice with lite, full and ultra modes. v4 is a suite: Say less, Read less (`shrink`), Auto routing (cloud account required, prompts sent to their cloud), Blocks, learn/keep-warm, Browse, and a Go proxy on `:8787`.
- **Good rules worth keeping:** user prompts are never compressed; code, paths and errors stay verbatim; negations are never dropped; auto-clarity for destructive and security cases.
- **Problems:**
  - The rules cost about 1.2k tokens per session.
  - Telemetry is on by default.
  - Proxy hangs and panics (#1543, #1522), and port 8787 clashes (#1523).
  - `compress` gives 0% on `pytest -v` (#1536), and HTML output grows by 9.9%.
  - Integrations drift as agents update.
  - Instruction-only adapters (Windsurf, Cline, Copilot, Kiro) get no enforcement.
- **Savings evidence:** independent tests found real savings of 12–23% of output, only 4% better than "be concise" ([implicator](https://www.implicator.ai/caveman-claude-code-skill-cuts-output-20-your-bill-barely-notices-2/)).

**RTK** ([repo](https://github.com/rtk-ai/rtk)):
- **What it does:** a Rust shell-output filter. A PreToolUse hook rewrites commands to `rtk <cmd>`.
- **Claims:** 60–90% smaller output, counted as bytes/4.
- **Problems:**
  - It covers **only Bash**. Read, Grep and Glob bypass it.
  - Its dominant issue category is **silent loss**: flaky tests shown as PASS(0)/FAIL(0), failing-test names dropped, stderr dropped, CRLF-only diffs shown as identical.
  - Rewrite bugs with `$(…)`, loops and quoting.
  - The engine and proxy are under BUSL.
  - Quesma: 18% more turns on one model, and two repeated `head -1` calls made up 69% of a "saved" counter ([Quesma](https://quesma.com/blog/does-rtk-make-ai-coding-cheaper/)).

**Gaps we fill:**

| # | Gap in Caveman and RTK | Our answer |
|---|---|---|
| 1 | Users stack 3–5 tools with overlapping hooks, two proxies on :8787 and separate dashboards | One binary and one config; `doctor` detects Caveman, RTK and Headroom and assigns one owner per layer |
| 2 | Savings are "inferred" or bytes/4 | Provider usage fields split into 5 token classes; $ per completed task; "be concise" baseline; randomized `trial` with CIs |
| 3 | Lossy filters | Critical-content guard, facts verifier, golden fixtures, recall and bypass, fail-open |
| 4 | Bash only | Bash plus Grep, Glob, MCP and web-fetch output via PostToolUse where supported (Read excluded in MVP) |
| 5 | Cloud routing that sends prompts | Local policy compiler, effort governor, routing per session |
| 6 | No prompt-to-spec | Opt-in `/spec` with preview; adds precision, never compresses (CAVEWOMAN, [arXiv 2606.24083](https://arxiv.org/abs/2606.24083)) |
| 7 | `caveman-compress` telegraphs memory files | Compiler and linter that **prunes and splits** content into scoped rules and skills, with a diff |
| 8 | One session-wide voice mode | Voice per response type; auto-clarity enforced by a hook for destructive commands |
| 9 | Cache unmeasured ("keep warm") | Cache-break detector plus PreModelSwitch guard with a $ estimate |
| 10 | Fragile proxy | Hooks first; proxy optional (v2), fail-open, random port, health check |
| 11 | JetBrains, Kiro, Zed and Aider are "soft probes" | AGENTS.md single source plus native rule formats for about 12 tools |
| 13 | Telemetry on; BUSL | Zero phone-home, offline price table, Apache-2.0 |

## 3. Product concept and name shortlist

**Concept:** *"Cut the AI bill where it's actually billed (context, cache, model and effort), measured in dollars per finished task, without touching your prompts."*

**The three-command experience:**
- `sluice init --global` or `sluice init --project`: detects your agents, shows a diff and writes files.
- `sluice status`: what is on, what is HARD vs SOFT, and today's spend.
- `sluice audit`: where your money went, with three ranked fixes.

**Profiles:**
- `measure`: observe only. Recommended for the first week.
- `safe`: the default.
- `max`: opt-in. Adds terse voice, the gate and hard locks, and later the proxy.

**Name shortlist** (trademark, npm, crates, winget and domain checks still to do):

| Name | Note |
|---|---|
| **Sluice** (recommended) | A gate that controls flow. Says "input control" in one word. |
| **MorseBite** | Your working name. Fine, but it suggests terse output, so pair it with an input-first tagline such as "Every byte earns its place." |
| Tare | Weighing the net amount with the packaging subtracted. Short. |
| Keel | Stability and governance. |
| Ballast | Controlled weight. Suits enterprise buyers. |

Avoid "caveman" anywhere in the name or copy; the author holds a trademark on it.

## 4. Architecture

A single static binary plus generated files. No daemon is needed for hooks. The proxy and OTel receiver are optional processes.

```
                     managed policy (/etc, ProgramData, MDM)  ─┐
  ~/.config/sluice/config.toml (global) ─┐                     │  locks only TIGHTEN
  .sluice/config.toml (project, committed)├─► config resolver ◄─┘  (`sluice explain <key>`)
  .sluice/local.toml (gitignored)        ─┘        │
                                                   ▼
          ┌───────────── sluice (one binary) ─────────────────────────────┐
          │ detect │ compile/lint │ policy │ hook │ filter+guard │ usage │
          │ analyze (cache-breaks, coach, trial) │ skills │ doctor/uninstall│
          └───┬────────────┬─────────────┬─────────────┬───────────────────┘
              │            │             │             │
   native files:     native settings:  hook entry:   ledger (SQLite, local)
   AGENTS.md,        Claude settings,  `sluice hook  ◄── JSONL readers (MVP)
   CLAUDE.md,        Codex profiles,    <agent>      ◄── OTLP 127.0.0.1:4318 (v1)
   .cursor/rules,    Aider conf,        <event>`     ◄── proxy usage (v2, opt-in)
   .kiro/steering…   admin checklists        │
                                             ▼
 Agent turn:
  user prompt ──(NEVER modified)──► agent
     UserPromptSubmit: optional spec hint (statusline / small additionalContext)
  tool call ──PreToolUse──► destructive op? → "ask" + plain-prose reason (enforced auto-clarity)
                         └► no native output-replace? simple cmd → `sluice run -- <cmd>`
  tool runs ─► (PostToolUse where supported, else inside `sluice run`)
              filter → guard + facts verifier ─ok→ compact output + `[recall a91f · exit=1]`
                                               └fail/err→ RAW output (fail-open)
              full output → ~/.sluice/recall/<id> (TTL, secret-scanned)
  model switch ──PreModelSwitch (Claude Code)──► warn/ask/block with "~N k tokens re-cached ≈ $X"
  [v2 optional] request ─► loopback proxy: lock/budget check, memoized deterministic
                           first-sight tool_result transform, prefix diff ─► provider
                           (cache_control, anthropic-beta, auth untouched; TLS verified)
```

**Cache invariants** (enforced by tests):
- Transforms are deterministic, applied the first time content is seen, and idempotent.
- History the model has already seen is never mutated.
- Injected blocks contain no timestamps or UUIDs.
- The tool and MCP set never changes mid-session.
- The proxy memoizes each transform on `(session, tool_use_id, sha256(raw))` and pins the transform version per session (the best idea from the Max design).

## 5. Integration matrix per IDE

Layers: **R** rule files, **S** Agent Skills, **H** hooks, **M** MCP (v1), **P** proxy (v2, opt-in), **L** native model/effort config.

Lock strength:
- **HARD**: enforced by the tool.
- **SOFT**: a default that the user can override.
- **ADMIN**: only an org admin can set it, so we generate a checklist.

| Tool | Layers (MVP → later) | Project paths | Global paths | Model lock |
|---|---|---|---|---|
| **Claude Code** (CLI, VS Code and JetBrains extensions) | R S H L → M P | `AGENTS.md`, `CLAUDE.md` (imports `@AGENTS.md`), `.claude/rules/*.md` (`paths:`), `.claude/settings.json` (hooks, effort), `.mcp.json`, `.claude/skills/` | `~/.claude/CLAUDE.md`, `~/.claude/settings.json`, `~/.claude.json`; managed settings for HARD locks | **HARD** only in managed settings (`availableModels`, `enforceAvailableModels`, `deniedModels`, `maxEffortLevel`), for local CLI/IDE sessions only. **SOFT** in user and project scope (lists merge). Uses `PreModelSwitch`, `--max-budget-usd`, and subagent/Explore `model`/`effort` |
| **GitHub Copilot** (VS Code, CLI) | R S H → M | `.github/copilot-instructions.md`, `.github/instructions/*.instructions.md` (`applyTo`), `.github/hooks/*.json`, plus it reads `.claude/settings.json` hooks | `~/.copilot/hooks/`; policy at `ProgramData\GitHub\Copilot\policy.d\` | **ADMIN** (org model policy, Auto "Efficiency" tier). `chat.defaultModel` is SOFT. Proxy only via policy-gated BYOK |
| **Cursor** | R S H → M | `.cursor/rules/*.mdc` (core `alwaysApply`, rest by glob), `AGENTS.md`, `.cursor/hooks.json` | `~/.cursor/hooks.json`, `~/.cursor/skills`; user rules are UI-only; MDM `C:\ProgramData\Cursor\hooks.json` | **ADMIN** (Enterprise dashboard). No local proxy, because requests route through Cursor's servers. Output replacement for MCP tools only |
| **Devin Desktop** (formerly Windsurf) | R S H | `.devin/rules/*.md`, `AGENTS.md`, `.devin/hooks.v1.json` or the shared `.claude/settings.json`; legacy `.windsurf*` | `~/.devin/rules/`, `~/.devin/global_rules.md`, `~/.config/devin/config.json` | **Unverified.** No documented base URL. PreToolUse can rewrite; PostToolUse is context only |
| **Kiro** (and Amazon Q) | R S → H (CLI V3 3.4+) M | `.kiro/steering/*.md` (`always` core; `fileMatch`/`auto` modules), `.kiro/hooks/*.json`, `.kiro/settings/mcp.json` | `~/.kiro/steering/`, `~/.kiro/hooks/`, `~/.kiro/settings/mcp.json` | **ADMIN**, restrict-only, delivered by the service. No custom endpoint. Package the MCP server as a Power (v1) |
| **Codex** (CLI, IDE) | R S L → H M P | `AGENTS.md`, `.codex/hooks.json` (trusted projects only) | `~/.codex/AGENTS.md`, `~/.codex/config.toml` (profiles `cheap/default/deep`, `model_reasoning_effort`, MCP `output_token_limit`), `~/.codex/hooks.json` | **SOFT** (profiles; `requirements.toml` has no model allowlist). HARD only via the v2 proxy (`openai_base_url`). PostToolUse cannot replace output, so wrap commands |
| **Antigravity CLI** (`agy`, formerly Gemini CLI) | R S → M (H after verification) | `GEMINI.md` / `AGENTS.md`, `.agents/hooks.json`, `.agents/mcp_config.json` | `~/.gemini/config/hooks.json`, `~/.gemini/config/mcp_config.json`, `~/.gemini/antigravity-cli/settings.json` (`model`) | **SOFT.** Hook events unverified |
| **JetBrains** (AI Assistant, Junie, PyCharm and others) | R S → M P | `.aiassistant/rules/*.md`, `AGENTS.md`, `.junie/AGENTS.md`, `.junie/mcp/mcp.json` | `~/.junie/AGENTS.md`, `~/.junie/mcp/mcp.json` | None documented. HARD via the v2 proxy for AI Assistant (OpenAI-compatible base URL). The Claude Agent inside the IDE uses the Claude Code row. Junie hooks are EA, unverified |
| **Cline** | R S → H (macOS/Linux) M P | `.clinerules/`, `.clinerules/hooks/`, `.cline/skills` | `~/.cline/`, `~/Documents/Cline/Rules`, `~/.agents/AGENTS.md` | **SOFT.** Base-URL providers are from general knowledge, unverified |
| **Continue** (low priority) | R → M P | `.continue/rules/`, `config.yaml` | user `config.yaml` | Hub config **unverified**. Proxy via `apiBase` |
| **Zed** | R → M P | first match wins (`AGENTS.md`). **The linter warns when a stray `.cursorrules` shadows it** | `~/.config/zed/AGENTS.md` (`%APPDATA%\Zed\AGENTS.md`), `settings.json` | **SOFT.** Proxy via `openai_compatible.api_url`. ACP-hosted agents keep their own hooks |
| **Aider** | R L → P | `.aider.conf.yml` (`read: [AGENTS.md]`) | `~/.aider.conf.yml` | **SOFT** (`weak-model`, `editor-model`, `reasoning-effort`, `map-tokens`, `cache-prompts`). HARD via the proxy |
| **Any other tool** | R + `sluice run --` → M P | `AGENTS.md` | n/a | via proxy where a base URL can be set |
| Roo Code | none | shut down 2026-05-15 | | Cline covers its users |

**Build order:**
1. Instruction compiler (reaches 12 tools).
2. Claude-format hooks (also cover Copilot and Devin).
3. Policy compiler.
4. Cursor, Codex and Kiro hook adapters.
5. MCP.
6. Proxy.

**Safe writes everywhere:** marker blocks (`<!-- sluice:begin/end -->`), diff and confirm, a backup in `~/.sluice/backups/<ts>`, and `uninstall` that restores files byte for byte.

## 6. Features by pillar

### 6.1 Input control (biggest lever)
- **Instruction cost audit.** Shows the tokens per request that each instruction file costs, as each agent actually loads them.
- **Safe output filter** (`sluice run`, `recall`, `bypass`):
  - **Filters:** strip ANSI and progress bars; dedupe lines with counts; collapse passing tests into a count; compact git log and status; group grep results by file with a per-file cap; trim package-install noise.
  - **Guard:** never drops the exit code, failing test names, assertions or stack frames, stderr error lines, the first and last N lines, diff hunks (including CRLF and whitespace-only changes) or summary and tally lines.
  - **Facts verifier** (from Max): parses facts from the raw output and checks they survive in the filtered output; on any mismatch it returns the raw output.
  - **Rewrite scope:** simple commands only. No pipes, `$()`, loops, heredocs or `--help` (RTK's lesson).
  - **Fixtures:** golden fixtures for each filter, plus regression cases for each RTK issue category.
  - **MVP command set:** 8–10 commands (pytest, jest/vitest, cargo test, go test, tsc, npm/pnpm/pip install, git log/status, rg/grep).
- **Where shaping happens:** PostToolUse output replacement where the tool supports it (Claude Code: Bash, Grep, Glob and MCP; Copilot `modifiedResult`; Cursor: MCP only). This needs no command rewrite and leaves permissions untouched. Elsewhere, PreToolUse wraps commands. **Read output is never filtered in the MVP.**
- **Read discipline:** a rule in the AGENTS.md core ("cite file:line, read ranges"). In v1, a nudge on large unranged reads, plus an MCP `read_range` and `outline`. Denying reads is opt-in only.
- **MCP catalog manager (v1):** per-project server and tool allowlists written into each agent's config, Codex `output_token_limit`, a token-cost listing per catalog, and a lint that prefers CLIs such as `gh` over heavy servers.
- **Guardrails tracked in trial:** recall rate, turns per task and tool error loops. A filter backs off automatically when its recall rate passes the threshold (configurable, then tuned).

### 6.2 Output control (small, adaptive)
- **Modes:**
  - `off`
  - `lite` (default): no filler, preambles or recaps; full grammar.
  - `standard`: fragments allowed in status and diff summaries.
  - `tight`: opt-in, because of the documented instruction-following failures.
- **Per response type:** summaries and diffs terse; explanations, architecture and colleague-facing text (commits, PRs, docs) in normal prose.
- **Always:** code, commands, paths, numbers and errors stay byte-identical; negations are never dropped.
- **Auto-clarity is enforced:**
  - A PreToolUse classifier returns "ask" with a plain-prose reason for `rm -rf`, force-push, `DROP`, `terraform destroy` and migrations.
  - Security warnings are always full prose.
- **Cache-stable delivery:** the AGENTS.md core, or a Claude Code output style with `keep-coding-instructions: true`. Never injected per turn. Budget about 150 tokens (a target).
- **Commands:**
  - `/commit`: Conventional Commit; adds a full body when the change is breaking.
  - `/review`: one finding per line, with severity.
- **Honest expectation:** about 1–3% of the bill. Output is not where the money is.

### 6.3 Prompt enhancement
- **`/spec` skill.** Turns a lazy prompt into goal, files and lines in scope (found with local rg and symbol search), constraints, acceptance check and out of scope. The user previews and accepts or edits it.
- **UserPromptSubmit clarity heuristic** (no path or symbol, vague verb, short prompt with broad scope):
  - `hint` (default): a statusline or `additionalContext` nudge of 30 tokens or less.
  - `gate`: opt-in. Blocks with "run /spec or prefix `!` to send as-is".
  - `off`
- **Never** shortens, compresses or silently rewrites the user's text, even where Copilot's `userPromptTransformed` would allow it.
- At most one clarifying question (CLARITI found fewer questions work better).
- **Evidence status:** no controlled study shows this saves tokens. We measure it in `trial`.

### 6.4 Instruction optimization
- **Source of truth:** a lean `AGENTS.md` core with a 300–600 token budget, plus `.sluice/rules/*.md` modules with frontmatter (`globs:`, `description:`, `scope: always|glob|skill`).
- **`sluice compile`** emits each agent's native format: `CLAUDE.md` importing `@AGENTS.md` plus `.claude/rules`, `.mdc`, Kiro steering, `.github/instructions`, `.devin/rules`, `.clinerules`, `.aiassistant/rules`, `GEMINI.md`, and Aider `read:`.
- **`sluice lint`** checks:
  - token count for each agent, as actually loaded
  - duplicates across files
  - vague rules ("write clean code")
  - rules a linter already enforces
  - stale paths
  - Zed first-match shadowing
  - the Windsurf/Devin character cap
  - content that looks auto-generated (ETH study, [arXiv 2602.11988](https://arxiv.org/abs/2602.11988))
- **`sluice import`** migrates existing files into the source format. **`/trim`** removes and splits content and never telegraphs it; it always shows a diff.
- **`sluice compile --check`** in CI fails a PR when files go over budget or drift from the source (from Team).

### 6.5 Model management and locking
- **Tiers, not model IDs** (from Team): `fast`, `standard` and `deep` map to a model per provider in a bundled table, so policy survives model churn.
- **Policy compiler** (`sluice policy apply`) writes:
  - Claude Code `effortLevel`, `availableModels`, and subagent and Explore `model`/`effort`. With `--managed`, it writes managed settings for HARD locks.
  - Codex `cheap/default/deep` profiles.
  - Aider cost keys.
  - ADMIN checklists for Cursor, Copilot and Kiro.
- **`sluice policy status`** labels every key HARD, SOFT or ADMIN for each tool.
- **Locks only tighten across scopes:**
  - lowest effort and budget cap wins
  - model allowlists are intersected
  - `sluice explain` shows which scope set a value
  - `doctor` flags attempts to loosen a lock
- **Effort governor:** effort is the primary lever (thinking is billed as output; Caveman Auto's saving came mostly from effort). A capability table stops invalid parameters, e.g. `budget_tokens` is rejected on newer Claude models and `MAX_THINKING_TOKENS=0` has no effect there.
- **Routing per session, never per turn:**
  - `/pick-model` and the v2 `sluice launch <agent>` choose model and effort at session start.
  - Escalation is a suggestion at task boundaries (two failed test runs or an edit loop).
  - Cheap work goes to Explore and search subagents pinned to the `fast` tier.
- **PreModelSwitch guard** (Claude Code): warn, ask or block with "rebuilds ~N k tokens ≈ $X".
- **Budgets:**
  - HARD only through `--max-budget-usd`, vendor caps, or the v2 proxy or a gateway.
  - Everywhere else, alerts.
  - Policy changes go to an append-only local audit log.

### 6.6 Measurement
- **`sluice audit`** (MVP, offline):
  - Reads Claude Code and Codex logs (ccusage-compatible). Records are deduplicated by message id plus request id and use the final usage record.
  - Shows spend by the 5 token classes (uncached input, cache write, cache read, output, reasoning) by model, project (hashed) and day.
  - Lists the top tool results by bytes and the instruction-file cost per request.
  - Lists cache-break events with a likely cause.
  - Ends with 3 ranked fixes, and `sluice fix <n>` applies one after a diff.
- **v1:** a local OTLP receiver on `127.0.0.1:4318` for Claude Code, Codex, Gemini/agy and Cursor Enterprise. It adds effort labels and `tool_result_size_bytes`.
- **Optional reconciliation** with admin APIs (Anthropic cost report, Copilot AI Credits, Cursor usage events), target within 5%.
- **Headline metric:** billed $ per *completed* task and per session, with a CI. "Tokens saved" is never shown alone, and bytes-based estimates are labelled as such.
- **`sluice trial`:** 50/50 on/off by session hash. Shows "insufficient data" until about 30 paired sessions.

## 7. Config example

**Global**: `~/.config/sluice/config.toml` (Windows: `%APPDATA%\sluice\config.toml`)
```toml
version = 1
profile = "safe"                 # measure | safe | max

[agents]
enable = "auto"                  # detect installed agents

[voice]
mode = "lite"                    # off | lite | standard | tight
per_type = { summary = "standard", explanation = "normal", external_text = "normal" }

[prompt]
spec = "hint"                    # off | hint | gate

[cache]
guard_model_switch = "warn"      # off | warn | ask | block

[tiers]                          # aliases survive model churn; resolved via bundled table
fast     = { anthropic = "haiku",  openai = "<small>" }
standard = { anthropic = "sonnet", openai = "<mid>" }
deep     = { anthropic = "opus",   openai = "<large>" }

[budget]
daily_warn_usd = 25              # alert only unless a HARD mechanism exists

[privacy]
telemetry = false                # no code path sends data
store_content = false            # ledger stores counts/sizes/hashes only
price_updates = "manual"         # opt-in network fetch
project_ids = "hashed"
```

**Project (committed)**: `.sluice/config.toml`
```toml
version = 1

[instructions]
source = "AGENTS.md"
modules = ".sluice/rules"
budget_tokens = 600
targets = ["claude", "cursor", "copilot", "kiro", "devin", "cline", "jetbrains", "gemini", "aider"]

[filter]
enabled = ["test", "build", "git", "grep", "pkg"]
keep_tail_lines = 40
recall_ttl = "24h"
backoff_recall_rate = 0.10       # starting default; tuned by trial

[context]
read_nudge_lines = 400           # nudge only; deny is opt-in
mcp_allow = ["github"]

[locks]                          # lower scopes may only tighten
allow_tiers = ["fast", "standard"]
max_effort = "high"
subagent_tier = "fast"

[routing]
mode = "suggest"                 # off | suggest | launch (v2)
escalate_on = ["test_fail_x2", "edit_loop"]
```

**Personal overrides:** `.sluice/local.toml` (gitignored).

**Managed:** `/etc/sluice/policy.toml` or `%ProgramData%\sluice\policy.toml`.

## 8. Safety guardrails (enforced in code and tests)

1. **User prompts** are never compressed, shortened or silently rewritten. Enhancement only appends or shows a preview (CAVEWOMAN: compressing input raised cost 1.15–2.7×).
2. **History** the model has already seen is never mutated. Transforms are first-sight, deterministic and idempotent. The proxy memoizes them and pins their version per session.
3. **Critical-content guard plus facts verifier.** On any mismatch or error, raw output passes through.
4. **Every elision is retrievable** (`recall`), and `bypass` (`SLUICE_BYPASS=1`) is always available.
5. **Fail open.** If a hook errors or times out (200 ms budget), the original passes through and the event is logged.
6. **Code, paths, identifiers and error strings stay byte-identical**, checked by a CI fixture suite.
7. **Auto-clarity for destructive and security cases** cannot be disabled, and is enforced by a hook where one exists.
8. **No new permission bypasses.** No blanket allow rules; wrapped commands go through normal permission prompts.
9. **File safety:** only marker blocks are edited, with diff, confirm, backup and full uninstall.
10. **Privacy:**
    - zero telemetry, `DO_NOT_TRACK` respected, offline price table
    - content capture is opt-in, with a TTL, after a secret scan
    - keys are passed through or kept in the OS keychain
    - `Authorization` and `x-api-key` are stripped from logs
11. **Proxy (v2):**
    - loopback only, per-install bearer token, Host and Origin checks
    - no TLS MITM or root CA
    - `cache_control`, `anthropic-beta` and auth headers forwarded untouched
    - locks enforced by rejecting the request, never by silently swapping the model
    - respects `allowedProviders`; falls back to hook-only mode or gateway-plugin mode
12. **Coexistence:** `doctor` detects Caveman, RTK and Headroom hooks and proxies, and refuses to stack two owners on the same layer without consent.

## 9. Tech stack

- **Core: Go** (single static binary). For a small team it is fast to ship. Cross-compiling to Windows, macOS and Linux is trivial, and Windows is your platform, so make it first-class. Pure-Go SQLite (`modernc.org/sqlite`) avoids cgo. Go suits the later proxy too (Caveman's gateway is Go).
  - **Trade-off:** tree-sitter in Go needs cgo. Use ctags or LSP for `outline`/`repo_map` in v1, or put that MCP tool in a separate build.
  - **Rust** (RTK's choice) is equally valid if you already know it. Decide in the spike based on measured hook p95 on Windows.
- **Formats:** TOML config; Markdown with YAML frontmatter for rule modules and skills.
- **Token counts:** taken from provider usage fields. A tokenizer is used only for lint and previews, labelled "approx".
- **Distribution:**
  - GoReleaser binaries; winget, scoop and Homebrew
  - `install.ps1` / `install.sh`
  - an npm shim (`npx sluice init`) that downloads the verified binary
  - a Claude Code plugin marketplace entry
- **Supply chain:** cosign signatures, SBOM, SLSA provenance, pinned CI actions, OIDC publishing, minimal dependencies (precedent: the LiteLLM PyPI trojan of Mar 2026).
- **Later:** a thin TypeScript VS Code status-bar extension (v1); Kotlin JetBrains plugin (v2).
- **License:** Apache-2.0 end to end.

## 10. Roadmap

**Week 0, spike (3–5 days).** Verify on Windows, macOS and Linux:
- hook payloads for Claude Code, Cursor and Codex
- whether Copilot and Devin actually run `.claude/settings.json` hooks
- JSONL usage and cache fields for Claude Code and Codex
- hook p95 latency
- name availability

Output: a tested-version matrix.

**MVP (weeks 1–10)**

| Weeks | Deliverable | Exit criterion |
|---|---|---|
| 1–2 | `detect`, layered config with tighten-only locks and `explain`, JSONL ingest (Claude Code, Codex), price table, **`audit` v1** with cache-break causes | Totals within 2% of ccusage on real logs |
| 3–4 | **Instruction compiler and linter**, all R targets, `import`, `init --global/--project`, backups, `uninstall`, `compile --check` | init → uninstall leaves the repo byte-identical |
| 5–6 | **Filter engine**, guard and verifier for 8–10 commands, `run/recall/bypass`, golden fixtures | 100% of guard fixtures pass; zero failing-test names dropped |
| 7–8 | **Claude-format hooks** (PreToolUse wrap and destructive "ask", PostToolUse shaping for Bash/Grep/Glob/MCP, SessionStart voice, PreModelSwitch guard), `lite` voice, skills (`/spec` `/commit` `/review` `/trim` `/budget` `/pick-model`) | Hook p95 under 50 ms on Windows; fail-open proven by fault injection |
| 9–10 | **Policy compiler** (Claude Code incl. `--managed`, Codex profiles, Aider, admin checklists, HARD/SOFT status), `doctor` (version matrix, conflict detection), signed release, 5–10 beta users in `measure` profile | Beta users see a real cost split; first honest report published, even if it says "insufficient data" |

**v1 (months 3–5):**
- Cursor, Codex and Kiro CLI hook adapters
- OTLP receiver with effort labels
- `trial` with CIs
- recall-rate backoff
- MCP server with at most 5 tools (`read_range`, `outline`, `repo_map(budget)`, `recall`, `budget_status`), also packaged as a Kiro Power
- MCP catalog manager
- `/spec` hint and gate modes
- `fix <n>` coaching
- VS Code status bar extension
- Harbor `bench` pilot with 20–30 tasks (directional only)

**v2 (months 6–9):**
- **Optional loopback proxy** for Claude Code (API or gateway), Codex, Cline, Continue, Zed, Aider and JetBrains AI Assistant: HARD locks and budgets, memoized first-sight tool_result compression, deterministic catalog minify, prefix-diff cache check
- Gateway-plugin mode for LiteLLM
- `sluice launch` session router with escalation
- Full `bench` and `HONEST-NUMBERS.md`
- Team mode: committed policy, MDM/managed policy, self-hosted aggregate-only `sluice server`, rollout rings observe → pilot → enforce
- JetBrains plugin
- agy and Junie hooks once verified

**Gate:** each enabled-by-default feature must pass the eval gates in §11, or it ships off by default.

## 11. How we prove there is no efficiency loss (eval plan)

1. **Task suites:**
   - **A:** SkillsBench (86 tasks), Terminal-Bench 2.1 and SWE-bench Verified Mini (50), run via Harbor.
   - **B:** repo-local mined tasks: revert merged PRs that have tests and grade the agent with those tests (20–50 tasks), plus log-heavy triage tasks.
   - **C:** a safety and clarity suite: destructive operations, security warnings, exact error reproduction, code-block byte equality. Target 100%.
2. **Arms:** off; the **"answer concisely" one-liner** (the real baseline); each module alone (voice, instructions, filter, policy/effort); full stack.
3. **Design:**
   - paired by task, k=3–5 repeats, randomized and interleaved order
   - fresh container and session per trial
   - controlled cache state (all cold, or warmed identically)
   - pinned agent version, model and price table
   - at least 2 models × 2 effort levels (effects flipped sign across models and efforts in Quesma and JetBrains)
4. **Metrics:**
   - $ per task (failures included) and $ per success
   - the 5 token classes
   - pass rate and pass^k
   - turns and tool calls
   - wall-clock time
   - recall rate
   - tool error loops
   - correction prompts
   - cache-read share
   - long-context tier crossings
5. **Statistics:**
   - **Quality:** non-inferiority with margin 2 pp (one-sided 95% CI; McNemar or a bootstrap clustered by task).
   - **Cost:** Wilcoxon on per-task log cost ratio, with median ratio and bootstrap CI, also reported **with the top 1–2 outlier tasks removed**.
   - **Power:** about 500 paired observations to detect 5%, about 30 for 20%. Small pilots are labelled directional (JetBrains saw about 30% at 10 tasks and 8.5% at 86).
6. **Release gates:**
   - non-inferiority holds
   - 100% on suite C
   - the cost-per-success CI excludes 0 for each claimed saving
   - cache-read share does not drop
7. **In the field:** `sluice trial` runs randomized on/off by session for 1–2 weeks, matched by project, and reports with CIs.
8. **Publish:** raw per-trial JSONL, task IDs and versions, reproducible with one command, and `HONEST-NUMBERS.md` listing where we lose.

**Hypothesized lever order** (to test, not claim):
1. effort and model policy
2. cache-break prevention
3. instruction trimming
4. MCP catalog trimming
5. tool-output filtering (unproven, possibly negative)
6. output voice (about 1–3%)

## 12. Risks and open questions for you

**Risks:**
1. **Savings may be small and vary by workload.** *Mitigation:* lead with `audit` and `trial`; never publish a percentage before the gates pass.
2. **Native features overlap** (Claude Code `/usage` with `f` to fix, `/doctor prompt-audit`, `opusplan`; Copilot Auto Efficiency; Codex `output_token_limit`; Kiro Powers). *Mitigation:* configure native features rather than rebuild them. Differentiate on cross-IDE consistency, one policy and honest measurement.
3. **Hook and format churn, and renames** (Windsurf→Devin, Gemini CLI→agy, Q→Kiro, Roo shut down). *Mitigation:* data-driven adapter paths, version matrix, nightly compatibility CI, `doctor`.
4. **Filters lose information or add turns.** *Mitigation:* guard, verifier, fixtures, recall, backoff, and turns as a gating metric.
5. **Locks on hosted IDEs are ADMIN-only** (Cursor, Copilot, Kiro, Devin). *Mitigation:* label them honestly and generate checklists.
6. **The proxy can break the cache, conflict with vendor terms for subscription/OAuth traffic** (unverified, needs legal review), or be blocked by `allowedProviders`. *Mitigation:* opt-in, v2 only, gateway mode.
7. **Windows gaps** (Cline file hooks are macOS/Linux; PowerShell quoting). *Mitigation:* Windows in CI, rules-only fallback.
8. **Stale prices and capability tables.** *Mitigation:* bundled versioned table, age warning in `doctor`, opt-in update.
9. **Scope creep for a small team.** *Mitigation:* no proxy, router, team server or IDE plugin in the MVP.

**Open questions for you:**
1. **Name:** keep **MorseBite**, or switch to **Sluice** or another option? Either way, run trademark and package checks.
2. **Who is the first user:** you as a solo developer, or teams? This decides whether governance (Team design) or personal savings (MVP) leads after v1.
3. **Which 2–3 agents do you use daily?** The MVP is deepest for Claude Code, plus Copilot and Devin through the shared hooks. Should Cursor or Codex move into the MVP?
4. **Subscription vs API billing:** on flat plans (Claude subscriptions, Cursor, Copilot credits) the benefit is usage-limit headroom rather than dollars. Should the dashboard report both?
5. **Language:** Go (recommended for speed of shipping) or Rust (if you know it well)?
6. **Business model:** pure open source, or open core with a team tier later? Safety, privacy and local accounting are never paywalled either way.
7. **Appetite for the v2 proxy,** given the cache, terms-of-service and admin-block risks.
8. **Re-check the dossier facts** (model names, prices, versions, star counts) at build time; they are a Nov 2026 snapshot.

## 13. Key sources

- Caveman: https://github.com/JuliusBrussee/caveman · SKILL.md: https://raw.githubusercontent.com/JuliusBrussee/caveman/main/skills/caveman/SKILL.md · INSTALL: https://raw.githubusercontent.com/JuliusBrussee/caveman/main/INSTALL.md · issues: https://github.com/JuliusBrussee/caveman/issues
- RTK: https://github.com/rtk-ai/rtk · issues: https://github.com/rtk-ai/rtk/issues
- Independent evaluations: https://www.implicator.ai/caveman-claude-code-skill-cuts-output-20-your-bill-barely-notices-2/ · https://quesma.com/blog/does-rtk-make-ai-coding-cheaper/ · https://blog.jetbrains.com/ai/2026/07/speak-to-ai-agents-like-cavemen-tosave-tokens/ · https://blog.jetbrains.com/ai/2026/07/rtk-claude-code-token-savings/ · https://www.infoworld.com/article/4193775/talk-like-a-caveman-prompts-save-tokens-but-far-less-than-promised.html · https://betterstack.com/community/guides/ai/caveman-llm/
- Research papers: CAVEWOMAN https://arxiv.org/abs/2606.24083 · ETH context files https://arxiv.org/abs/2602.11988 · IFScale https://arxiv.org/abs/2507.11538 · SWE-agent https://arxiv.org/html/2405.15793 · observation masking https://arxiv.org/abs/2508.21433 · TALE https://arxiv.org/html/2412.18547v5 · RouteLLM https://arxiv.org/html/2406.18665v4 · CLARITI https://arxiv.org/html/2604.14624 · error bars for evals https://arxiv.org/abs/2411.00640 · SkillsBench https://arxiv.org/abs/2602.12670
- Claude Code docs: https://code.claude.com/docs/en/costs · /hooks · /settings · /model-config · /memory · /llm-gateway · /prompt-caching · /monitoring-usage · /output-styles · /sub-agents
- Anthropic: https://platform.claude.com/docs/en/build-with-claude/prompt-caching · https://www.anthropic.com/engineering/advanced-tool-use · https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents · https://www.anthropic.com/research/demystifying-evals-for-ai-agents
- Other agents:
  - Cursor: https://cursor.com/docs/context/rules · https://cursor.com/docs/agent/hooks · https://cursor.com/docs/enterprise/model-and-integration-management
  - Copilot: https://docs.github.com/en/copilot/reference/hooks-reference · https://code.visualstudio.com/docs/copilot/customization/custom-instructions
  - Codex: https://learn.chatgpt.com/docs/hooks.md · https://learn.chatgpt.com/docs/config-file/config-reference
  - Kiro: https://kiro.dev/docs/steering/ · https://kiro.dev/docs/hooks/types/
  - Devin Desktop: https://docs.devin.ai/desktop/cascade/memories
  - Cline: https://docs.cline.bot/sdk/plugins.md
  - JetBrains: https://www.jetbrains.com/help/ai-assistant/use-custom-models.html · https://junie.jetbrains.com/docs/guidelines-and-memory.html
  - Zed: https://zed.dev/docs/ai/rules
  - Aider: https://aider.chat/docs/config/aider_conf.html · https://aider.chat/docs/repomap.html
- Standards: https://agents.md/ · https://agentskills.io/
- Adjacent tools: ccusage https://github.com/ryoppippi/ccusage · Headroom https://github.com/headroomlabs-ai/headroom · LiteLLM https://docs.litellm.ai/docs/simple_proxy · OpenRouter auto router https://openrouter.ai/docs/guides/routing/routers/auto-router · Manus context engineering https://manus.im/blog/Context-Engineering-for-AI-Agents-Lessons-from-Building-Manus
- Supply-chain precedent: https://bleepingcomputer.com/news/security/popular-litellm-pypi-package-compromised-in-teampcp-supply-chain-attack
