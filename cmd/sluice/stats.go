package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"

	"sluice/internal/audit"
	"sluice/internal/config"
)

// cmdStats prints an anonymous, copy-and-paste summary. It never contains paths, project
// names or prompts, and nothing is sent anywhere: the user decides whether to share it.
func cmdStats(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("stats", flag.ContinueOnError)
	days := flags.Int("days", 30, "how many days back to summarize")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *days < 1 || *days > 365 {
		return fmt.Errorf("--days must be between 1 and 365")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, _, err := config.Load(FindProject(cwd))
	if err != nil {
		return err
	}
	report, err := buildReport(*days, false)
	if err != nil {
		return err
	}
	_, saved, _ := filterSavings("", cfg)

	fmt.Fprintln(out, "Copy the text between the lines if you want to share it. It has no paths, project names or prompts.")
	fmt.Fprintln(out, "Nothing is sent anywhere by Sluice.")
	fmt.Fprintln(out, strings.Repeat("-", 60))
	fmt.Fprintf(out, "Sluice stats (anonymous, last %d days) - %s, %s/%s\n", *days, version, runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(out, "- Requests: %d, estimated spend: $%.2f\n", report.Requests, report.TotalUSD)
	if shares := modelShares(report.ByModel); shares != "" {
		fmt.Fprintf(out, "- Spend by model: %s\n", shares)
	}
	if report.TotalUSD > 0 {
		fmt.Fprintf(out, "- Helper agents: %.0f%% of spend\n", 100*report.SubagentUSD/report.TotalUSD)
	}
	fmt.Fprintf(out, "- Output filter: %d outputs shortened, ~%s tokens kept out (at least $%.2f)\n",
		saved.Outputs, compactNumber(saved.TokensSaved), saved.USD)
	fmt.Fprintf(out, "- Settings: default %s, effort %s, filter %s\n", cfg.DefaultTier, cfg.Effort, onOff(cfg.Filter))
	fmt.Fprintln(out, strings.Repeat("-", 60))
	return nil
}

// modelShares turns per-model spend into family percentages, such as "opus 98%, sonnet 2%".
func modelShares(lines []audit.Line) string {
	var total float64
	families := map[string]float64{}
	for _, line := range lines {
		total += line.USD
		name := strings.ToLower(line.Label)
		family := "other"
		for _, known := range []string{"opus", "sonnet", "haiku", "fable"} {
			if strings.Contains(name, known) {
				family = known
				break
			}
		}
		families[family] += line.USD
	}
	if total <= 0 {
		return ""
	}
	names := make([]string, 0, len(families))
	for family := range families {
		names = append(names, family)
	}
	sort.Slice(names, func(i, j int) bool { return families[names[i]] > families[names[j]] })
	parts := make([]string, 0, len(names))
	for _, family := range names {
		if percent := 100 * families[family] / total; percent >= 1 {
			parts = append(parts, fmt.Sprintf("%s %.0f%%", family, percent))
		}
	}
	return strings.Join(parts, ", ")
}
