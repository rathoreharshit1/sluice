package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"sluice/internal/audit"
	"sluice/internal/codemap"
	"sluice/internal/compile"
	"sluice/internal/config"
)

type healthCheck struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
	Fix  string `json:"fix"`
}

// healthChecks answers "is Sluice actually working in this project?" with one entry per check.
func healthChecks(projectDir string, cfg config.Config) []healthCheck {
	globalDir, _ := config.GlobalDir()
	type check = healthCheck
	var checks []check

	scope := projectDir
	label := "project " + filepath.Base(projectDir)
	if projectDir == "" {
		label = "global settings only (no project SLUICE.md above this folder)"
	}
	checks = append(checks, check{!compile.IsDisabled(globalDir, scope), "Sluice is on for " + label, "run `sluice init`"})

	_, pathErr := exec.LookPath("sluice")
	checks = append(checks, check{pathErr == nil, "`sluice` is on PATH (agent hooks can run it)", "add %USERPROFILE%\\go\\bin to PATH and restart VS Code fully"})

	if changes, err := planScopes(projectDir, true); err != nil {
		checks = append(checks, check{false, "generated files: " + err.Error(), "fix SLUICE.md"})
	} else {
		pending := 0
		for _, change := range changes {
			// The code map changes whenever code changes; it refreshes each session, so it doesn't count.
			if filepath.Base(change.Path) != filepath.Base(codemap.RelPath) {
				pending++
			}
		}
		checks = append(checks, check{pending == 0, "rules and settings files match SLUICE.md", "run `sluice sync`"})
	}

	if projectDir != "" && slices.Contains(cfg.Agents, "claude") {
		settings, _ := os.ReadFile(filepath.Join(projectDir, ".claude", "settings.json"))
		checks = append(checks, check{strings.Contains(string(settings), compile.HookCommand),
			"Claude Code auto-sync hook installed", "run `sluice sync`"})
		if cfg.Filter {
			checks = append(checks, check{strings.Contains(string(settings), compile.FilterHookCommand),
				"Claude Code output filter hook installed", "run `sluice sync`"})
		}
	}
	if projectDir != "" && cfg.CodeMap {
		_, err := os.Stat(filepath.Join(projectDir, filepath.FromSlash(codemap.RelPath)))
		checks = append(checks, check{err == nil, "code map " + codemap.RelPath + " exists", "run `sluice sync`"})
	}

	return checks
}

// reportHealth prints one line per health check.
func reportHealth(out io.Writer, projectDir string, cfg config.Config) {
	fmt.Fprintln(out, "\nActive here?")
	for _, item := range healthChecks(projectDir, cfg) {
		mark := "OK  "
		suffix := ""
		if !item.OK {
			mark, suffix = "FIX ", " -> "+item.Fix
		}
		fmt.Fprintf(out, "  %s %s%s\n", mark, item.Text, suffix)
	}
}

// filterSavings summarizes the last 30 days of output-filter savings for a project and for all projects.
func filterSavings(projectDir string, cfg config.Config) (here, all audit.Savings, err error) {
	globalDir, err := config.GlobalDir()
	if err != nil {
		return here, all, err
	}
	ledger := filepath.Join(globalDir, "filter-ledger.jsonl")
	since := time.Now().AddDate(0, 0, -30)
	prices := audit.NewPriceTable(toPrices(cfg.Prices))
	model := cfg.ModelFor(cfg.DefaultTier, "claude")
	if projectDir != "" {
		here = audit.SummarizeSavings(audit.ReadFilterLedger(ledger, since, projectDir), prices, model)
	}
	all = audit.SummarizeSavings(audit.ReadFilterLedger(ledger, since, ""), prices, model)
	return here, all, nil
}

// reportSavings shows what the output filter kept out of the AI's context.
func reportSavings(out io.Writer, projectDir string, cfg config.Config) {
	here, all, err := filterSavings(projectDir, cfg)
	if err != nil {
		return
	}
	fmt.Fprintln(out, "\nSaved by Sluice (last 30 days)")
	if projectDir != "" {
		fmt.Fprintf(out, "  this project:  %d outputs shortened, ~%s tokens kept out of context, at least $%.2f\n",
			here.Outputs, compactNumber(here.TokensSaved), here.USD)
	}
	fmt.Fprintf(out, "  all projects:  %d outputs shortened, ~%s tokens kept out of context, at least $%.2f\n",
		all.Outputs, compactNumber(all.TokensSaved), all.USD)
	fmt.Fprintln(out, "  (Counted once per output; each saved token would also have been re-read on later turns.)")
	fmt.Fprintln(out, "  Model and effort savings: compare `sluice audit --project` week by week.")
}

func compactNumber(value int64) string {
	switch {
	case value >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(value)/1e6)
	case value >= 1_000:
		return fmt.Sprintf("%.1fk", float64(value)/1e3)
	}
	return fmt.Sprintf("%d", value)
}
