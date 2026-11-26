package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sluice/internal/audit"
	"sluice/internal/config"
)

func cmdAudit(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("audit", flag.ContinueOnError)
	days := flags.Int("days", 30, "how many days back to read")
	projectOnly := flags.Bool("project", false, "only usage from the current project folder")
	asJSON := flags.Bool("json", false, "print the report as JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *days < 1 {
		return fmt.Errorf("--days must be at least 1")
	}

	report, err := buildReport(*days, *projectOnly)
	if err != nil {
		return err
	}
	if *asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	report.Render(out)
	return nil
}

// buildReport reads the Claude Code and Codex logs for the last days and prices them.
func buildReport(days int, projectOnly bool) (audit.Report, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return audit.Report{}, err
	}
	projectDir := FindProject(cwd)
	cfg, _, err := config.Load(projectDir)
	if err != nil {
		return audit.Report{}, err
	}

	now := time.Now()
	since := now.AddDate(0, 0, -days)
	data, err := audit.Collect(audit.DefaultOptions(since))
	if err != nil {
		return audit.Report{}, err
	}
	if projectOnly {
		root := projectDir
		if root == "" {
			root = cwd
		}
		filterProject(data, root)
	}
	return audit.Build(data, audit.NewPriceTable(toPrices(cfg.Prices)), since, now), nil
}

func toPrices(specs map[string]config.PriceSpec) map[string]audit.Price {
	prices := map[string]audit.Price{}
	for model, spec := range specs {
		prices[model] = audit.Price{Input: spec.Input, Output: spec.Output, CacheWrite5m: spec.CacheWrite5m,
			CacheWrite1h: spec.CacheWrite1h, CacheRead: spec.CacheRead}
	}
	return prices
}

// filterProject keeps usage whose working directory is inside root (case-insensitive,
// because Windows paths in logs vary in drive-letter case).
func filterProject(data *audit.Data, root string) {
	root = strings.ToLower(filepath.Clean(root))
	inside := func(dir string) bool {
		dir = strings.ToLower(filepath.Clean(dir))
		return dir == root || strings.HasPrefix(dir, root+string(filepath.Separator))
	}
	kept := data.Usages[:0]
	for _, usage := range data.Usages {
		if inside(usage.Project) {
			kept = append(kept, usage)
		}
	}
	data.Usages = kept
	data.Tools = nil // tool output is not attributed to a folder yet
	data.Quotas = nil
}
