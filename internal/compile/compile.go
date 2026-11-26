// Package compile turns the resolved SLUICE.md configuration into each agent's native files.
//
// Compilation is pure: Plan computes the desired file contents from the config and the
// current files on disk, and Apply writes only the files that differ (with backups).
// That makes `sluice sync` safe to run at every session start.
package compile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"sluice/internal/codemap"
	"sluice/internal/config"
)

const (
	blockBegin = "<!-- sluice:begin (generated from SLUICE.md; edit that file, not this block) -->"
	blockEnd   = "<!-- sluice:end -->"
	// HookCommand is what the Claude Code SessionStart hook runs. It must print nothing on
	// success, because SessionStart hook output is added to the model's context.
	HookCommand = "sluice sync --quiet"
	// FilterHookCommand shrinks successful Bash output (PostToolUse).
	FilterHookCommand = "sluice hook post-tool-use"
)

// Change is one file Sluice wants to write.
type Change struct {
	Path string
	Old  []byte // nil when the file does not exist
	New  []byte
	// Delete removes the file instead of writing New (used by uninstall).
	Delete bool
	// SettingsBefore holds managed settings keys as they were before Sluice changed them.
	SettingsBefore map[string]json.RawMessage
	// Forget drops Sluice's record of this file after applying (used by uninstall).
	Forget bool
}

// Changed reports whether applying this change would modify the file.
func (change Change) Changed() bool {
	if change.Delete {
		return change.Old != nil
	}
	return change.Old == nil || !bytes.Equal(change.Old, change.New)
}

// Targets are the native file locations for one scope.
type Targets struct {
	AgentsMD       string // read by Codex and Cursor (and imported by Claude Code)
	ClaudeMD       string
	ClaudeSettings string
	// InlineClaude writes the rules into CLAUDE.md directly instead of importing AGENTS.md.
	// Used for global files, where AGENTS.md lives in another tool's folder.
	InlineClaude bool
	// Root and CodeMap are set for projects only.
	Root    string
	CodeMap string
}

// ProjectTargets returns the native files inside a project.
func ProjectTargets(projectDir string) Targets {
	return Targets{
		AgentsMD:       filepath.Join(projectDir, "AGENTS.md"),
		ClaudeMD:       filepath.Join(projectDir, "CLAUDE.md"),
		ClaudeSettings: filepath.Join(projectDir, ".claude", "settings.json"),
		Root:           projectDir,
		CodeMap:        filepath.Join(projectDir, filepath.FromSlash(codemap.RelPath)),
	}
}

// ProjectTools renders project-only rules: the code map pointer and rules upkeep.
func ProjectTools(cfg config.Config) string {
	var lines []string
	if cfg.CodeMap {
		lines = append(lines, "- Code map: `"+codemap.RelPath+"` lists every source file with its functions/classes (`name:line`) and internal imports. Check it first to find code, then read only the lines you need.")
	}
	fact := "a lasting project fact (build/test command, convention, pitfall) that these rules lack"
	switch cfg.RulesAutoUpdate {
	case "suggest":
		lines = append(lines, "- Rules upkeep: when you learn "+fact+", end your reply with one suggested line (15 words max) for the \"Project rules\" section of `SLUICE.md`.")
	case "edit":
		lines = append(lines, fmt.Sprintf("- Rules upkeep: when you learn %s, add one line (15 words max) to the \"Project rules\" section of `SLUICE.md`. Never duplicate or delete lines, keep that section under %d tokens, and tell the user what you added.", fact, cfg.RulesBudgetTokens))
	}
	if len(lines) == 0 {
		return ""
	}
	return "## Project tools (Sluice)\n\n" + strings.Join(lines, "\n")
}

// GlobalTargets returns the user-level native files.
func GlobalTargets(homeDir string) Targets {
	return Targets{
		AgentsMD:       filepath.Join(homeDir, ".codex", "AGENTS.md"),
		ClaudeMD:       filepath.Join(homeDir, ".claude", "CLAUDE.md"),
		ClaudeSettings: filepath.Join(homeDir, ".claude", "settings.json"),
		InlineClaude:   true,
	}
}

// Behavior renders the small, cache-stable rules derived from settings (voice, read discipline).
func Behavior(cfg config.Config) string {
	var lines []string
	switch cfg.Voice {
	case "lite":
		lines = append(lines, "- Answer directly: no preamble, filler or recap. Use full sentences.")
	case "standard":
		lines = append(lines, "- Be terse. Fragments are fine for status updates and diff summaries; use full sentences for explanations.")
	case "tight":
		lines = append(lines, "- Be maximally terse: short fragments, no filler. Use full sentences only for explanations and text written for other people.")
	}
	if cfg.Voice != "off" {
		lines = append(lines,
			"- Keep code, commands, paths, numbers and error messages exactly as they are. Never drop a negation.",
			"- For destructive operations and security warnings, explain fully in plain prose.")
	}
	if cfg.ReadNudgeLines > 0 {
		lines = append(lines, fmt.Sprintf("- Read files by line range and cite `file:line`; avoid reading whole files over %d lines.", cfg.ReadNudgeLines))
	}
	if len(lines) == 0 {
		return ""
	}
	return "## Working style (Sluice)\n\n" + strings.Join(lines, "\n")
}

// Plan computes the changes for one scope.
//
// body is the rules text for this scope. includeBehavior controls whether the derived
// working-style rules go into this scope (they go in the global files when those exist,
// so a project does not pay for them twice).
func Plan(cfg config.Config, targets Targets, body string, includeBehavior bool) ([]Change, error) {
	var sections []string
	if body != "" {
		sections = append(sections, body)
	}
	if includeBehavior {
		if behavior := Behavior(cfg); behavior != "" {
			sections = append(sections, behavior)
		}
	}
	if targets.Root != "" {
		if tools := ProjectTools(cfg); tools != "" {
			sections = append(sections, tools)
		}
	}
	rules := strings.Join(sections, "\n\n")

	var changes []Change
	if targets.CodeMap != "" {
		mapChange, err := planCodeMap(cfg, targets)
		if err != nil {
			return nil, err
		}
		changes = append(changes, mapChange)
	}
	agentsChange, err := planBlock(targets.AgentsMD, rules)
	if err != nil {
		return nil, err
	}
	changes = append(changes, agentsChange)

	if slices.Contains(cfg.Agents, "claude") {
		claudeContent := rules
		if !targets.InlineClaude && rules != "" {
			claudeContent = "@" + relativeImport(targets.ClaudeMD, targets.AgentsMD)
		}
		claudeChange, err := planBlock(targets.ClaudeMD, claudeContent)
		if err != nil {
			return nil, err
		}
		changes = append(changes, claudeChange)

		settingsChange, err := planClaudeSettings(cfg, targets.ClaudeSettings)
		if err != nil {
			return nil, err
		}
		changes = append(changes, settingsChange)
	}

	var pending []Change
	for _, change := range changes {
		if change.Changed() && !(change.Old == nil && len(change.New) == 0) {
			pending = append(pending, change)
		}
	}
	return pending, nil
}

// planCodeMap regenerates the code map, or removes it when the setting is off.
// Sluice owns the whole file, and only touches it when it carries the generated header.
func planCodeMap(cfg config.Config, targets Targets) (Change, error) {
	old, err := readOptional(targets.CodeMap)
	if err != nil {
		return Change{}, err
	}
	ours := old == nil || bytes.HasPrefix(old, []byte(codemap.Header))
	if !ours {
		return Change{Path: targets.CodeMap, Old: old, New: old}, nil // someone else's file
	}
	if !cfg.CodeMap {
		return Change{Path: targets.CodeMap, Old: old, Delete: true}, nil
	}
	text, err := codemap.Build(targets.Root, cfg.CodeMapTokens)
	if err != nil {
		return Change{}, err
	}
	return Change{Path: targets.CodeMap, Old: old, New: []byte(text)}, nil
}

// relativeImport returns the path Claude Code should import, relative to CLAUDE.md.
func relativeImport(claudeMD, agentsMD string) string {
	rel, err := filepath.Rel(filepath.Dir(claudeMD), agentsMD)
	if err != nil {
		return agentsMD
	}
	return filepath.ToSlash(rel)
}

func readOptional(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// planBlock inserts, replaces or removes the Sluice marker block, leaving user text untouched.
func planBlock(path, content string) (Change, error) {
	old, err := readOptional(path)
	if err != nil {
		return Change{}, err
	}
	return Change{Path: path, Old: old, New: []byte(UpsertBlock(string(old), content))}, nil
}

// UpsertBlock returns text with the Sluice block set to content (removed when content is empty).
func UpsertBlock(text, content string) string {
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	block := ""
	if content != "" {
		block = blockBegin + "\n" + content + "\n" + blockEnd
		block = strings.ReplaceAll(block, "\n", newline)
	}

	start := strings.Index(text, "<!-- sluice:begin")
	if start >= 0 {
		endRel := strings.Index(text[start:], blockEnd)
		if endRel >= 0 {
			end := start + endRel + len(blockEnd)
			before, after := text[:start], text[end:]
			if block == "" {
				return strings.TrimLeft(strings.TrimRight(before, "\r\n")+newline+strings.TrimLeft(after, "\r\n"), "\r\n")
			}
			return before + block + after
		}
	}
	if block == "" {
		return text
	}
	if strings.TrimSpace(text) == "" {
		return block + newline
	}
	return strings.TrimRight(text, "\r\n") + newline + newline + block + newline
}

// planClaudeSettings merges Sluice's keys into .claude/settings.json, keeping every other key.
func planClaudeSettings(cfg config.Config, path string) (Change, error) {
	old, err := readOptional(path)
	if err != nil {
		return Change{}, err
	}
	settings := map[string]any{}
	if len(bytes.TrimSpace(old)) > 0 {
		if err := json.Unmarshal(old, &settings); err != nil {
			return Change{}, fmt.Errorf("%s is not valid JSON, so Sluice left it alone: %w", path, err)
		}
	}
	before := SnapshotManaged(settings)

	if model := cfg.ModelFor(cfg.DefaultTier, "claude"); model != "" {
		settings["model"] = model
	}
	var allowed []any
	for _, tier := range cfg.AllowTiers {
		if model := cfg.ModelFor(tier, "claude"); model != "" {
			allowed = append(allowed, model)
		}
	}
	if len(allowed) > 0 {
		settings["availableModels"] = allowed
	}
	settings["effortLevel"] = cfg.Effort
	if cfg.MaxEffort == "max" {
		delete(settings, "maxEffortLevel") // "max" means no cap
	} else {
		settings["maxEffortLevel"] = cfg.MaxEffort // lowest cap across scopes wins in Claude Code too
	}

	env, _ := settings["env"].(map[string]any)
	if env == nil {
		env = map[string]any{}
	}
	if model := cfg.ModelFor(cfg.SubagentTier, "claude"); model != "" {
		env["CLAUDE_CODE_SUBAGENT_MODEL"] = model
	}
	if len(env) > 0 {
		settings["env"] = env
	}

	ensureHook(settings, "SessionStart", "", HookCommand, true)
	ensureHook(settings, "PostToolUse", "Bash", FilterHookCommand, cfg.Filter)

	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return Change{}, err
	}
	data = append(data, '\n')
	if old != nil && bytes.Equal(normalizeJSON(old), normalizeJSON(data)) {
		data = old // semantically identical: do not rewrite the user's formatting
	}
	return Change{Path: path, Old: old, New: data, SettingsBefore: before}, nil
}

func normalizeJSON(data []byte) []byte {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return data
	}
	out, _ := json.Marshal(value)
	return out
}

// ensureHook adds (want=true) or removes (want=false) one Sluice hook, touching nothing else.
func ensureHook(settings map[string]any, event, matcher, command string, want bool) {
	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		if !want {
			return
		}
		hooks = map[string]any{}
	}
	entries, _ := hooks[event].([]any)
	found := false
	var kept []any
	for _, entry := range entries {
		entryMap, _ := entry.(map[string]any)
		inner, _ := entryMap["hooks"].([]any)
		var innerKept []any
		for _, hook := range inner {
			hookMap, _ := hook.(map[string]any)
			if hookMap["command"] == command {
				found = true
				if !want {
					continue
				}
			}
			innerKept = append(innerKept, hook)
		}
		if len(innerKept) == 0 && len(inner) > 0 {
			continue // the entry held only our hook
		}
		if entryMap != nil && len(inner) > 0 {
			entryMap["hooks"] = innerKept
		}
		kept = append(kept, entry)
	}
	if want && !found {
		entry := map[string]any{
			"hooks": []any{map[string]any{"type": "command", "command": command, "timeout": 10}},
		}
		if matcher != "" {
			entry["matcher"] = matcher
		}
		kept = append(kept, entry)
	}
	if len(kept) == 0 {
		delete(hooks, event)
	} else {
		hooks[event] = kept
	}
	if len(hooks) == 0 {
		delete(settings, "hooks")
	} else {
		settings["hooks"] = hooks
	}
}

// RemoveSluiceSettings strips every Sluice hook from settings and restores managed keys to
// the values recorded before Sluice first changed the file (before is nil when unknown;
// then managed keys are left as they are).
func RemoveSluiceSettings(settings map[string]any, before map[string]json.RawMessage) {
	ensureHook(settings, "SessionStart", "", HookCommand, false)
	ensureHook(settings, "PostToolUse", "Bash", FilterHookCommand, false)
	if before == nil {
		return
	}
	for _, key := range ManagedKeys {
		original, existed := before[key]
		if key == envSubagentKey {
			env, _ := settings["env"].(map[string]any)
			if env == nil {
				env = map[string]any{}
			}
			if existed {
				var value any
				_ = json.Unmarshal(original, &value)
				env["CLAUDE_CODE_SUBAGENT_MODEL"] = value
			} else {
				delete(env, "CLAUDE_CODE_SUBAGENT_MODEL")
			}
			if len(env) == 0 {
				delete(settings, "env")
			} else {
				settings["env"] = env
			}
			continue
		}
		if existed {
			var value any
			_ = json.Unmarshal(original, &value)
			settings[key] = value
		} else {
			delete(settings, key)
		}
	}
}

// ManagedKeys are the settings keys Sluice writes; envSubagentKey stands for env.CLAUDE_CODE_SUBAGENT_MODEL.
var ManagedKeys = []string{"model", "availableModels", "effortLevel", "maxEffortLevel", envSubagentKey}

const envSubagentKey = "env.CLAUDE_CODE_SUBAGENT_MODEL"

// SnapshotManaged records the current values of the managed keys (absent keys are omitted).
func SnapshotManaged(settings map[string]any) map[string]json.RawMessage {
	snapshot := map[string]json.RawMessage{}
	for _, key := range ManagedKeys {
		var value any
		var ok bool
		if key == envSubagentKey {
			env, _ := settings["env"].(map[string]any)
			value, ok = env["CLAUDE_CODE_SUBAGENT_MODEL"]
		} else {
			value, ok = settings[key]
		}
		if ok {
			data, _ := json.Marshal(value)
			snapshot[key] = data
		}
	}
	return snapshot
}

// Apply writes the changes. Each existing file is backed up under sluiceDir/backups first,
// and the first time Sluice touches a file it records what it needs to undo the change.
func Apply(changes []Change, sluiceDir string) error {
	stamp := time.Now().Format("20060102-150405")
	for _, change := range changes {
		if !change.Changed() {
			continue
		}
		if change.Old != nil {
			backupPath := filepath.Join(sluiceDir, "backups", stamp, sanitize(change.Path))
			if err := os.MkdirAll(filepath.Dir(backupPath), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(backupPath, change.Old, 0o644); err != nil {
				return err
			}
		}
		if !change.Forget {
			if err := rememberFile(sluiceDir, change); err != nil {
				return err
			}
		}
		if change.Delete {
			if err := os.Remove(change.Path); err != nil && !os.IsNotExist(err) {
				return err
			}
			if parent := filepath.Dir(change.Path); filepath.Base(parent) == ".claude" || filepath.Base(parent) == ".sluice" {
				_ = os.Remove(parent) // only succeeds when the folder is now empty
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(change.Path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(change.Path, change.New, 0o644); err != nil {
				return err
			}
		}
		if change.Forget {
			forgetFile(sluiceDir, change.Path)
		}
	}
	return nil
}

// sanitize maps an absolute path to a relative backup path (C:\a\b -> C/a/b).
func sanitize(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	abs = strings.ReplaceAll(abs, ":", "")
	return strings.TrimLeft(abs, `\/`)
}
