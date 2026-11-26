// Command sluice cuts AI coding cost for Claude Code, Codex and Cursor from one SLUICE.md file.
//
// Developed by Harshit Singh Rathore (https://github.com/rathoreharshit1).
// Copyright (c) 2026 Harshit Singh Rathore. Released under the MIT License (see LICENSE).
//
// Usage:
//
//	sluice                 status (default)
//	sluice init [--global] [--dry-run]
//	sluice sync [--quiet] [--dry-run]
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"sluice/internal/about"
	"sluice/internal/compile"
	"sluice/internal/config"
	"sluice/internal/tmpl"
)

const version = "0.1.0-dev"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "sluice:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	command := "status"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	switch command {
	case "init":
		return cmdInit(args, out)
	case "sync":
		return cmdSync(args, out)
	case "status":
		return cmdStatus(out)
	case "audit":
		return cmdAudit(args, out)
	case "hook":
		return cmdHook(args, os.Stdin, out)
	case "recall":
		return cmdRecall(args, out)
	case "uninstall":
		return cmdUninstall(args, out)
	case "ui":
		return cmdUI(args, out)
	case "stats":
		return cmdStats(args, out)
	case "version", "--version":
		fmt.Fprintln(out, "sluice", version)
		fmt.Fprint(out, about.Credits)
		return nil
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", command, usage)
	}
}

const usage = `sluice: cut AI coding cost from one SLUICE.md file.

  sluice                     show what is on and where settings come from
  sluice init                create ./SLUICE.md and generate agent files for this project
  sluice init --global       create ~/.sluice/SLUICE.md and generate user-level agent files
  sluice sync                regenerate agent files after editing SLUICE.md (runs automatically
                             at each Claude Code session start)
  sluice audit               where your tokens and money went (Claude Code + Codex logs),
                             with the top 3 fixes. --days N, --project, --json
  sluice stats               an anonymous summary you can copy and share (--days N); nothing is sent
  sluice recall <id>         print the full output of a command Sluice shortened
  sluice ui                  open a simple page in your browser to see status and change settings
                             (--no-open, --port N)
  sluice uninstall           remove Sluice from this project and restore your settings
  sluice uninstall --global  remove Sluice's user-level files and settings
                             (--purge also deletes SLUICE.md)

Flags: --dry-run shows what would change without writing. --quiet prints nothing on success.

Developed by ` + about.Developer + ` (` + about.GitHub + `)
` + about.Copyright + `. ` + about.License + `.
`

func cmdInit(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	global := flags.Bool("global", false, "set up for all projects")
	dryRun := flags.Bool("dry-run", false, "show changes without writing")
	if err := flags.Parse(args); err != nil {
		return err
	}

	globalDir, err := config.GlobalDir()
	if err != nil {
		return err
	}
	var source string
	if *global {
		source = filepath.Join(globalDir, config.FileName)
	} else {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		source = filepath.Join(cwd, config.FileName)
	}

	if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
		if *dryRun {
			fmt.Fprintln(out, "would create", source)
		} else {
			if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
				return err
			}
			starter := tmpl.Starter
			if *global {
				starter = tmpl.GlobalStarter
			}
			if err := os.WriteFile(source, []byte(starter), 0o644); err != nil {
				return err
			}
			fmt.Fprintln(out, "created", source)
		}
	} else {
		fmt.Fprintln(out, "using existing", source)
	}

	if !*global && !*dryRun {
		if err := ignoreLocalFile(filepath.Dir(source), out); err != nil {
			return err
		}
	}
	if *dryRun {
		if _, err := os.Stat(source); err != nil {
			fmt.Fprintln(out, "(generated files are planned from the starter template after it is created)")
			return nil
		}
	}

	projectDir := ""
	if !*global {
		projectDir = filepath.Dir(source)
	}
	if !*dryRun {
		// init re-enables a scope that was uninstalled earlier.
		if err := compile.SetDisabled(globalDir, projectDir, false); err != nil {
			return err
		}
	}
	if err := syncScopes(projectDir, *global, *dryRun, false, out); err != nil {
		return err
	}
	if !*dryRun {
		fmt.Fprintf(out, "\nDone. Edit %s; changes apply at the next Claude Code session (or run `sluice sync`).\n", source)
		if _, err := exec.LookPath("sluice"); err != nil {
			fmt.Fprintln(out, "\nWarning: `sluice` is not on this shell's PATH, so agent hooks can't run it yet.")
			fmt.Fprintln(out, "Add the folder that holds sluice to PATH, then restart your editor and terminals.")
		}
	}
	return nil
}

// ignoreLocalFile adds SLUICE.local.md to an existing .gitignore.
func ignoreLocalFile(projectDir string, out io.Writer) error {
	path := filepath.Join(projectDir, ".gitignore")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == config.LocalFileName {
			return nil
		}
	}
	text := strings.TrimRight(string(data), "\r\n") + "\n" + config.LocalFileName + "\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return err
	}
	fmt.Fprintln(out, "added", config.LocalFileName, "to .gitignore")
	return nil
}

func cmdSync(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("sync", flag.ContinueOnError)
	quiet := flags.Bool("quiet", false, "print nothing on success")
	dryRun := flags.Bool("dry-run", false, "show changes without writing")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	err = syncScopes(FindProject(cwd), true, *dryRun, *quiet, out)
	if err != nil && *quiet {
		// Fail open: a hook must never block the session. Report on stderr only.
		fmt.Fprintln(os.Stderr, "sluice sync:", err)
		return nil
	}
	return err
}

// syncScopes regenerates the global files (when a global SLUICE.md exists or includeGlobal is
// forced by init) and the project files (when projectDir is set).
// planScopes computes the pending changes for the global scope (when includeGlobal) and a project.
func planScopes(projectDir string, includeGlobal bool) ([]compile.Change, error) {
	globalDir, err := config.GlobalDir()
	if err != nil {
		return nil, err
	}
	home := filepath.Dir(globalDir)

	globalRaw, err := config.LoadFile(filepath.Join(globalDir, config.FileName))
	if err != nil {
		return nil, err
	}

	var changes []compile.Change
	var globalCfg config.Config
	if globalRaw != nil {
		globalCfg, err = config.Merge([]*config.Raw{globalRaw}, globalDir)
		if err != nil {
			return nil, err
		}
		if includeGlobal && !compile.IsDisabled(globalDir, "") {
			planned, err := compile.Plan(globalCfg, compile.GlobalTargets(home), globalCfg.GlobalBody, true)
			if err != nil {
				return nil, err
			}
			changes = append(changes, planned...)
		}
	}

	if projectDir != "" && !compile.IsDisabled(globalDir, projectDir) {
		cfg, _, err := config.Load(projectDir)
		if err != nil {
			return nil, err
		}
		// Working-style rules live in the global files when they exist and say the same thing.
		includeBehavior := globalRaw == nil || compile.Behavior(cfg) != compile.Behavior(globalCfg)
		planned, err := compile.Plan(cfg, compile.ProjectTargets(projectDir), cfg.ProjectBody, includeBehavior)
		if err != nil {
			return nil, err
		}
		changes = append(changes, planned...)
	}

	return changes, nil
}

func syncScopes(projectDir string, includeGlobal, dryRun, quiet bool, out io.Writer) error {
	globalDir, err := config.GlobalDir()
	if err != nil {
		return err
	}
	changes, err := planScopes(projectDir, includeGlobal)
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		if !quiet {
			fmt.Fprintln(out, "Everything is in sync.")
		}
		return nil
	}
	if !quiet {
		verb := "updated"
		if dryRun {
			verb = "would update"
		}
		for _, change := range changes {
			fmt.Fprintln(out, verb, change.Path)
		}
	}
	if dryRun {
		return nil
	}
	return compile.Apply(changes, globalDir)
}

// FindProject walks up from dir to the nearest folder containing SLUICE.md ("" if none).
func FindProject(dir string) string {
	globalDir, _ := config.GlobalDir()
	for {
		if dir != globalDir {
			if _, err := os.Stat(filepath.Join(dir, config.FileName)); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func cmdStatus(out io.Writer) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	projectDir := FindProject(cwd)
	cfg, raws, err := config.Load(projectDir)
	if err != nil {
		return err
	}

	fmt.Fprintln(out, "Sluice", version)
	if len(raws) == 0 {
		fmt.Fprintln(out, "\nNo SLUICE.md found. Run `sluice init` (this project) or `sluice init --global` (all projects).")
		return nil
	}
	reportHealth(out, projectDir, cfg)
	reportSavings(out, projectDir, cfg)
	fmt.Fprintln(out, "\nSettings from (later wins; locks only tighten):")
	for _, source := range cfg.Sources {
		fmt.Fprintln(out, "  ", source)
	}

	fmt.Fprintf(out, "\nProfile %s · voice %s · prompt spec %s · output filter %v\n",
		cfg.Profile, cfg.Voice, cfg.Spec, onOff(cfg.Filter))
	fmt.Fprintf(out, "Model: default %s (%s), allowed %v, subagents %s (%s), effort %s (cap %s)\n",
		cfg.DefaultTier, cfg.ModelFor(cfg.DefaultTier, "claude"), cfg.AllowTiers,
		cfg.SubagentTier, cfg.ModelFor(cfg.SubagentTier, "claude"), cfg.Effort, cfg.MaxEffort)
	fmt.Fprintf(out, "Budget: warn at $%.2f/day · report %s\n", cfg.DailyWarnUSD, strings.Join(cfg.Report, " + "))

	fmt.Fprintln(out, "\nLock strength by agent:")
	if slices.Contains(cfg.Agents, "claude") {
		fmt.Fprintln(out, "  Claude Code  SOFT  model, allowed models, effort and subagent model in .claude/settings.json (HARD needs managed settings)")
	}
	if slices.Contains(cfg.Agents, "codex") {
		fmt.Fprintln(out, "  Codex        RULES via AGENTS.md · model/effort profiles: not applied yet")
	}
	if slices.Contains(cfg.Agents, "cursor") {
		fmt.Fprintln(out, "  Cursor       RULES via AGENTS.md · model lock is ADMIN-only (Cursor dashboard)")
	}

	fmt.Fprintf(out, "\nRules size (approx tokens, budget %d each):\n", cfg.RulesBudgetTokens)
	if cfg.GlobalBody == "" && cfg.ProjectBody == "" {
		fmt.Fprintln(out, "  no rules written yet (edit the rules section of SLUICE.md)")
	}
	reportRules(out, "global ", cfg.GlobalBody, cfg.RulesBudgetTokens)
	reportRules(out, "project", cfg.ProjectBody, cfg.RulesBudgetTokens)
	return nil
}

func reportRules(out io.Writer, label, body string, budget int) {
	if body == "" {
		return
	}
	tokens := config.ApproxTokens(body)
	note := "ok"
	if tokens > budget {
		note = "OVER BUDGET: trim or split into rules the agent loads only when needed"
	}
	fmt.Fprintf(out, "  %s ~%d  %s\n", label, tokens, note)
}

func onOff(value bool) string {
	if value {
		return "on"
	}
	return "off"
}
