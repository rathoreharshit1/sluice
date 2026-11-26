package compile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sluice/internal/config"
)

func TestUpsertBlock_AppendReplaceRemove(t *testing.T) {
	user := "# My notes\n\nKeep this.\n"
	added := UpsertBlock(user, "rule one")
	if !strings.HasPrefix(added, user[:len(user)-1]) || !strings.Contains(added, "rule one") {
		t.Fatalf("append: %q", added)
	}
	replaced := UpsertBlock(added, "rule two")
	if strings.Contains(replaced, "rule one") || strings.Count(replaced, blockEnd) != 1 {
		t.Fatalf("replace: %q", replaced)
	}
	if UpsertBlock(replaced, "rule two") != replaced {
		t.Fatal("not idempotent")
	}
	removed := UpsertBlock(replaced, "")
	if removed != user {
		t.Fatalf("remove did not restore user text:\n%q\n%q", removed, user)
	}
}

func TestUpsertBlock_KeepsCRLF(t *testing.T) {
	out := UpsertBlock("a\r\nb\r\n", "x\ny")
	if strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Fatalf("mixed line endings: %q", out)
	}
}

func TestPlan_ProjectFilesAndIdempotence(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := `{"permissions": {"allow": ["Bash(go test:*)"]}, "env": {"FOO": "1"}}`
	if err := os.WriteFile(settingsPath, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Defaults()
	targets := ProjectTargets(dir)
	changes, err := Plan(cfg, targets, "- Use Go 1.27", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 4 {
		t.Fatalf("want 4 changes (code map, AGENTS.md, CLAUDE.md, settings.json), got %d", len(changes))
	}
	if err := Apply(changes, dir); err != nil {
		t.Fatal(err)
	}

	agents, _ := os.ReadFile(targets.AgentsMD)
	if !strings.Contains(string(agents), "- Use Go 1.27") || !strings.Contains(string(agents), "Working style") {
		t.Errorf("AGENTS.md = %s", agents)
	}
	claude, _ := os.ReadFile(targets.ClaudeMD)
	if !strings.Contains(string(claude), "@AGENTS.md") {
		t.Errorf("CLAUDE.md = %s", claude)
	}

	var settings map[string]any
	data, _ := os.ReadFile(settingsPath)
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	if settings["model"] != "sonnet" || settings["effortLevel"] != "high" || settings["permissions"] == nil {
		t.Errorf("settings = %v", settings)
	}
	env := settings["env"].(map[string]any)
	if env["FOO"] != "1" || env["CLAUDE_CODE_SUBAGENT_MODEL"] != "haiku" {
		t.Errorf("env = %v", env)
	}

	again, err := Plan(cfg, targets, "- Use Go 1.27", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("second plan should be empty, got %d changes: %s", len(again), again[0].Path)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "backups", "*"))
	if len(backups) != 1 {
		t.Errorf("expected one backup run, got %v", backups)
	}
}

func TestPlan_InvalidSettingsJSONIsNotTouched(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, ".claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(settingsPath), 0o755)
	_ = os.WriteFile(settingsPath, []byte("{broken"), 0o644)
	if _, err := Plan(config.Defaults(), ProjectTargets(dir), "x", true); err == nil {
		t.Fatal("expected an error for invalid JSON")
	}
}

func TestPlan_HookAddedOnce(t *testing.T) {
	settings := map[string]any{}
	ensureHook(settings, "SessionStart", "", HookCommand, true)
	ensureHook(settings, "SessionStart", "", HookCommand, true)
	entries := settings["hooks"].(map[string]any)["SessionStart"].([]any)
	if len(entries) != 1 {
		t.Fatalf("hook added %d times", len(entries))
	}
}

func TestBehavior_OffIsEmptyWithoutNudge(t *testing.T) {
	cfg := config.Defaults()
	cfg.Voice, cfg.ReadNudgeLines = "off", 0
	if Behavior(cfg) != "" {
		t.Fatal("expected no behavior rules")
	}
}

func TestUninstall_RestoresUserFilesAndRemovesCreatedOnes(t *testing.T) {
	project := t.TempDir()
	sluiceDir := t.TempDir()
	targets := ProjectTargets(project)
	settingsPath := targets.ClaudeSettings
	_ = os.MkdirAll(filepath.Dir(settingsPath), 0o755)
	userSettings := `{"model": "opus", "hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "my-guard"}]}]}}`
	_ = os.WriteFile(settingsPath, []byte(userSettings), 0o644)
	userClaude := "# Mine\n\nKeep this.\n"
	_ = os.WriteFile(targets.ClaudeMD, []byte(userClaude), 0o644)

	cfg := config.Defaults()
	changes, err := Plan(cfg, targets, "- rule", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(changes, sluiceDir); err != nil {
		t.Fatal(err)
	}
	// A later edit and sync must not overwrite the recorded originals.
	cfg.DefaultTier = "deep"
	again, _ := Plan(cfg, targets, "- rule two", true)
	if err := Apply(again, sluiceDir); err != nil {
		t.Fatal(err)
	}

	removal, notes, err := PlanUninstall(targets, sluiceDir)
	if err != nil || len(notes) != 0 {
		t.Fatalf("err %v notes %v", err, notes)
	}
	if err := Apply(removal, sluiceDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(targets.AgentsMD); !os.IsNotExist(err) {
		t.Error("AGENTS.md was created by Sluice and should be removed")
	}
	claude, _ := os.ReadFile(targets.ClaudeMD)
	if string(claude) != userClaude {
		t.Errorf("CLAUDE.md not restored: %q", claude)
	}
	restored, _ := os.ReadFile(settingsPath)
	if string(normalizeJSON(restored)) != string(normalizeJSON([]byte(userSettings))) {
		t.Errorf("settings not restored:\n%s", restored)
	}
	if again, _, _ := PlanUninstall(targets, sluiceDir); len(again) != 0 {
		t.Errorf("second uninstall should be a no-op, got %d changes", len(again))
	}
}

func TestEnsureHook_RemovesOnlySluiceHooks(t *testing.T) {
	settings := map[string]any{"hooks": map[string]any{"PostToolUse": []any{
		map[string]any{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command", "command": "theirs"}}},
	}}}
	ensureHook(settings, "PostToolUse", "Bash", FilterHookCommand, true)
	ensureHook(settings, "PostToolUse", "Bash", FilterHookCommand, false)
	entries := settings["hooks"].(map[string]any)["PostToolUse"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"] != "theirs" {
		t.Fatalf("entries = %v", entries)
	}
}
