package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"sluice/internal/compile"
	"sluice/internal/config"
)

func cmdUninstall(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	global := flags.Bool("global", false, "remove the user-level setup instead of this project's")
	purge := flags.Bool("purge", false, "also delete SLUICE.md (and SLUICE.local.md)")
	dryRun := flags.Bool("dry-run", false, "show what would change without writing")
	if err := flags.Parse(args); err != nil {
		return err
	}
	globalDir, err := config.GlobalDir()
	if err != nil {
		return err
	}

	var targets compile.Targets
	var scope string
	var sources []string
	if *global {
		targets = compile.GlobalTargets(filepath.Dir(globalDir))
		sources = []string{filepath.Join(globalDir, config.FileName)}
	} else {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		scope = FindProject(cwd)
		if scope == "" {
			scope = cwd
		}
		targets = compile.ProjectTargets(scope)
		sources = []string{filepath.Join(scope, config.FileName), filepath.Join(scope, config.LocalFileName)}
	}

	changes, notes, err := compile.PlanUninstall(targets, globalDir)
	if err != nil {
		return err
	}
	verb := map[bool]string{false: "restored", true: "would restore"}[*dryRun]
	removed := map[bool]string{false: "removed", true: "would remove"}[*dryRun]
	for _, change := range changes {
		if change.Delete {
			fmt.Fprintln(out, removed, change.Path)
		} else {
			fmt.Fprintln(out, verb, change.Path)
		}
	}
	if *purge {
		for _, source := range sources {
			if _, err := os.Stat(source); err == nil {
				fmt.Fprintln(out, removed, source)
			}
		}
	}
	for _, note := range notes {
		fmt.Fprintln(out, "note:", note)
	}
	if *dryRun {
		return nil
	}

	if err := compile.Apply(changes, globalDir); err != nil {
		return err
	}
	if *purge {
		for _, source := range sources {
			if err := os.Remove(source); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	// Keep sync from re-adding what was just removed (a global hook may still run sync).
	if err := compile.SetDisabled(globalDir, scope, true); err != nil {
		return err
	}
	if len(changes) == 0 {
		fmt.Fprintln(out, "Nothing to remove: Sluice is not set up here.")
	}
	fmt.Fprintf(out, "\nSluice is off for this %s. Backups of every changed file are in %s.\n",
		map[bool]string{false: "project", true: "computer"}[*global], filepath.Join(globalDir, "backups"))
	if !*purge {
		fmt.Fprintln(out, "Your SLUICE.md was kept; `sluice init` turns Sluice back on.")
	}
	return nil
}
