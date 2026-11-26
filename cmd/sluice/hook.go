package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sluice/internal/config"
	"sluice/internal/filter"
)

// recallTTL is how long full outputs stay retrievable.
const recallTTL = 24 * time.Hour

type postToolUseInput struct {
	Cwd          string         `json:"cwd"`
	ToolName     string         `json:"tool_name"`
	ToolInput    map[string]any `json:"tool_input"`
	ToolResponse map[string]any `json:"tool_response"`
}

// cmdHook runs agent hooks. It must never break the agent: any problem means "no change".
func cmdHook(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: sluice hook post-tool-use")
	}
	switch args[0] {
	case "post-tool-use":
		if err := postToolUse(in, out); err != nil {
			fmt.Fprintln(os.Stderr, "sluice hook:", err) // shown in debug logs only; exit 0
		}
		return nil
	default:
		return fmt.Errorf("unknown hook %q", args[0])
	}
}

// postToolUse shrinks successful Bash output. Failing commands never reach this hook in
// Claude Code (PostToolUseFailure cannot rewrite output), so errors always arrive raw.
func postToolUse(in io.Reader, out io.Writer) error {
	if os.Getenv("SLUICE_BYPASS") == "1" {
		return nil
	}
	var input postToolUseInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.ToolName != "Bash" || input.ToolResponse == nil {
		return nil
	}
	command, _ := input.ToolInput["command"].(string)
	stdout, ok := input.ToolResponse["stdout"].(string)
	if !ok || strings.Contains(command, "sluice recall") || strings.Contains(command, "SLUICE_BYPASS=1") {
		return nil
	}
	if interrupted, _ := input.ToolResponse["interrupted"].(bool); interrupted {
		return nil
	}
	if isImage, _ := input.ToolResponse["isImage"].(bool); isImage {
		return nil
	}

	cfg, _, err := config.Load(FindProject(input.Cwd))
	if err != nil {
		return err
	}
	if !cfg.Filter {
		return nil
	}

	result := filter.Apply(command, stdout, filter.Options{})
	if !result.Changed {
		return nil
	}
	id, err := saveRecall(stdout)
	if err != nil {
		return err // without a recall copy, do not filter
	}
	project := FindProject(input.Cwd)
	if project == "" {
		project = input.Cwd
	}
	recordFilter(project, len(stdout), len(result.Text), result.LinesIn, result.LinesOut)

	response := map[string]any{}
	for key, value := range input.ToolResponse {
		response[key] = value
	}
	response["stdout"] = result.Text + fmt.Sprintf("\n[sluice: output shortened from %d to %d lines; errors, warnings and summaries kept. Full output: run `sluice recall %s`]",
		result.LinesIn, result.LinesOut, id)
	return json.NewEncoder(out).Encode(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":     "PostToolUse",
			"updatedToolOutput": response,
		},
	})
}

func recallDir() (string, error) {
	globalDir, err := config.GlobalDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(globalDir, "recall"), nil
}

// saveRecall stores the full output (readable only by this user) and prunes expired copies.
func saveRecall(text string) (string, error) {
	dir, err := recallDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(text))
	id := hex.EncodeToString(sum[:])[:10]
	if err := os.WriteFile(filepath.Join(dir, id+".txt"), []byte(text), 0o600); err != nil {
		return "", err
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > recallTTL {
				_ = os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
	return id, nil
}

// recordFilter appends counts (never content) to a local ledger, for measuring savings.
func recordFilter(project string, bytesIn, bytesOut, linesIn, linesOut int) {
	globalDir, err := config.GlobalDir()
	if err != nil {
		return
	}
	file, err := os.OpenFile(filepath.Join(globalDir, "filter-ledger.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_ = json.NewEncoder(file).Encode(map[string]any{
		"time": time.Now().UTC().Format(time.RFC3339), "project": project, "bytes_in": bytesIn, "bytes_out": bytesOut,
		"lines_in": linesIn, "lines_out": linesOut,
	})
}

func cmdRecall(args []string, out io.Writer) error {
	if len(args) != 1 || strings.ContainsAny(args[0], `/\.`) {
		return errors.New("usage: sluice recall <id>")
	}
	dir, err := recallDir()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, args[0]+".txt"))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no saved output %q (copies are kept for %s)", args[0], recallTTL)
	}
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}
