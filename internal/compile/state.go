package compile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"sluice/internal/codemap"
)

// fileState is what Sluice must remember to undo its change to one file.
type fileState struct {
	Path    string `json:"path"`
	Created bool   `json:"created"` // Sluice created the file
	// SettingsBefore is nil when the original values are unknown (file managed before
	// Sluice kept records); uninstall then leaves the managed keys alone.
	SettingsBefore map[string]json.RawMessage `json:"settings_before,omitempty"`
	Known          bool                       `json:"known"`
}

func statePath(sluiceDir, path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	sum := sha256.Sum256([]byte(strings.ToLower(abs)))
	return filepath.Join(sluiceDir, "state", "files", hex.EncodeToString(sum[:8])+".json")
}

// rememberFile records a file's original state the first time Sluice changes it.
func rememberFile(sluiceDir string, change Change) error {
	path := statePath(sluiceDir, change.Path)
	if _, err := os.Stat(path); err == nil {
		return nil // first record wins: it holds the true original
	}
	state := fileState{Path: change.Path, Created: change.Old == nil, Known: true}
	alreadyManaged := change.Old != nil &&
		(bytes.Contains(change.Old, []byte(HookCommand)) || bytes.Contains(change.Old, []byte("<!-- sluice:begin")))
	if alreadyManaged {
		state.Known = false // changed by an earlier Sluice version: originals unknown
	} else if change.SettingsBefore != nil {
		state.SettingsBefore = change.SettingsBefore
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func loadFileState(sluiceDir, path string) (fileState, bool) {
	data, err := os.ReadFile(statePath(sluiceDir, path))
	if err != nil {
		return fileState{}, false
	}
	var state fileState
	if json.Unmarshal(data, &state) != nil {
		return fileState{}, false
	}
	return state, true
}

func forgetFile(sluiceDir, path string) {
	_ = os.Remove(statePath(sluiceDir, path))
}

// PlanUninstall computes the changes that remove Sluice from one scope's native files.
// Notes explain anything Sluice could not fully restore.
func PlanUninstall(targets Targets, sluiceDir string) ([]Change, []string, error) {
	var changes []Change
	var notes []string
	for _, path := range []string{targets.AgentsMD, targets.ClaudeMD} {
		old, err := readOptional(path)
		if err != nil {
			return nil, nil, err
		}
		if old == nil || !bytes.Contains(old, []byte("<!-- sluice:begin")) {
			continue
		}
		state, _ := loadFileState(sluiceDir, path)
		updated := UpsertBlock(string(old), "")
		change := Change{Path: path, Old: old, New: []byte(updated), Forget: true}
		if state.Created && strings.TrimSpace(updated) == "" {
			change.Delete = true
		}
		changes = append(changes, change)
	}

	if targets.CodeMap != "" {
		old, err := readOptional(targets.CodeMap)
		if err != nil {
			return nil, nil, err
		}
		if old != nil && bytes.HasPrefix(old, []byte(codemap.Header)) {
			changes = append(changes, Change{Path: targets.CodeMap, Old: old, Delete: true, Forget: true})
		}
	}

	old, err := readOptional(targets.ClaudeSettings)
	if err != nil {
		return nil, nil, err
	}
	if old != nil && (bytes.Contains(old, []byte(HookCommand)) || bytes.Contains(old, []byte(FilterHookCommand))) {
		settings := map[string]any{}
		if err := json.Unmarshal(old, &settings); err != nil {
			return nil, nil, errors.New(targets.ClaudeSettings + " is not valid JSON; fix it and run uninstall again")
		}
		state, ok := loadFileState(sluiceDir, targets.ClaudeSettings)
		var before map[string]json.RawMessage
		if ok && state.Known {
			before = state.SettingsBefore
			if before == nil {
				before = map[string]json.RawMessage{}
			}
		} else {
			notes = append(notes, targets.ClaudeSettings+": original model/effort values are unknown (set up by an earlier Sluice version), so those keys were left; Sluice hooks were removed")
		}
		RemoveSluiceSettings(settings, before)
		change := Change{Path: targets.ClaudeSettings, Old: old, Forget: true}
		if ok && state.Created && len(settings) == 0 {
			change.Delete = true
		} else {
			data, err := json.MarshalIndent(settings, "", "  ")
			if err != nil {
				return nil, nil, err
			}
			change.New = append(data, '\n')
		}
		changes = append(changes, change)
	}
	return changes, notes, nil
}

// Disabled scopes are skipped by sync, so an uninstalled project stays uninstalled even
// though its SLUICE.md (and a global auto-sync hook) may remain.
func disabledPath(sluiceDir, scope string) string {
	key := "global"
	if scope != "" {
		abs, err := filepath.Abs(scope)
		if err != nil {
			abs = scope
		}
		sum := sha256.Sum256([]byte(strings.ToLower(abs)))
		key = hex.EncodeToString(sum[:8])
	}
	return filepath.Join(sluiceDir, "state", "disabled", key)
}

// IsDisabled reports whether a scope ("" = global, else a project folder) was uninstalled.
func IsDisabled(sluiceDir, scope string) bool {
	_, err := os.Stat(disabledPath(sluiceDir, scope))
	return err == nil
}

// SetDisabled marks or unmarks a scope as uninstalled.
func SetDisabled(sluiceDir, scope string, disabled bool) error {
	path := disabledPath(sluiceDir, scope)
	if !disabled {
		err := os.Remove(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(scope+"\n"), 0o600)
}
