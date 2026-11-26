package audit

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Line is one labelled row of a breakdown.
type Line struct {
	Label    string  `json:"label"`
	Requests int     `json:"requests,omitempty"`
	Tokens   int64   `json:"tokens"`
	USD      float64 `json:"usd"`
}

// Fix is a ranked recommendation. AtStake is the spend the fix acts on (an upper bound).
type Fix struct {
	Title   string  `json:"title"`
	Detail  string  `json:"detail"`
	AtStake float64 `json:"at_stake_usd"`
}

// Report is the audit result, ready to render as text or JSON.
type Report struct {
	Since          time.Time `json:"since"`
	Files          int       `json:"files"`
	Requests       int       `json:"requests"`
	TotalUSD       float64   `json:"total_usd"`
	ByAgent        []Line    `json:"by_agent"`
	ByClass        []Line    `json:"by_token_class"`
	ByModel        []Line    `json:"by_model"`
	ByProject      []Line    `json:"by_project"`
	ByDay          []Line    `json:"by_day"`
	Tools          []Line    `json:"tool_output"` // Tokens = approx tokens (bytes/4)
	CacheBreaks    []Line    `json:"cache_breaks"`
	CacheBreakUSD  float64   `json:"cache_break_usd"`
	ThinkingUSD    float64   `json:"thinking_usd"`
	SubagentUSD    float64   `json:"subagent_usd"`
	Quotas         []Quota   `json:"quotas"`
	UnpricedModels []string  `json:"unpriced_models"`
	Fixes          []Fix     `json:"fixes"`
}

// Build aggregates collected data into a report.
func Build(data *Data, prices PriceTable, since, now time.Time) Report {
	report := Report{Since: since, Files: data.Files, Requests: len(data.Usages)}
	byAgent, byModel, byProject, byDay := map[string]*Line{}, map[string]*Line{}, map[string]*Line{}, map[string]*Line{}
	classes := []*Line{{Label: "cache read"}, {Label: "cache write"}, {Label: "output (incl. thinking)"}, {Label: "uncached input"}}
	unpriced := map[string]bool{}
	var expensiveMainUSD, expensiveSubagentUSD float64

	add := func(table map[string]*Line, key string, tokens int64, usd float64) {
		line := table[key]
		if line == nil {
			line = &Line{Label: key}
			table[key] = line
		}
		line.Requests++
		line.Tokens += tokens
		line.USD += usd
	}

	for _, usage := range data.Usages {
		cost, ok := prices.Cost(usage)
		if !ok {
			unpriced[usage.Model] = true
		}
		tokens := usage.Context() + usage.Output
		report.TotalUSD += cost
		add(byAgent, agentName(usage.Agent), tokens, cost)
		add(byModel, usage.Model, tokens, cost)
		add(byProject, projectName(usage.Project), tokens, cost)
		if !usage.Time.Before(now.AddDate(0, 0, -7)) {
			add(byDay, usage.Time.Local().Format("2006-01-02 Mon"), tokens, cost)
		}

		if price, ok := prices.Lookup(usage.Model); ok {
			multiplier := 1.0
			if usage.Fast {
				multiplier = 2
			}
			parts := []float64{
				float64(usage.CacheRead) * price.CacheRead,
				float64(usage.CacheWrite5m)*price.CacheWrite5m + float64(usage.CacheWrite1h)*price.CacheWrite1h,
				float64(usage.Output) * price.Output,
				float64(usage.Input) * price.Input,
			}
			counts := []int64{usage.CacheRead, usage.CacheWrite(), usage.Output, usage.Input}
			for index, part := range parts {
				classes[index].Tokens += counts[index]
				classes[index].USD += part * multiplier / 1e6
			}
			report.ThinkingUSD += float64(usage.Thinking) * price.Output * multiplier / 1e6
			if isExpensive(usage.Model) {
				if usage.Subagent {
					expensiveSubagentUSD += cost
				} else {
					expensiveMainUSD += cost
				}
			}
			if usage.Subagent {
				report.SubagentUSD += cost
			}
		}
	}

	for _, class := range classes {
		report.ByClass = append(report.ByClass, *class)
	}
	report.ByAgent = sortedLines(byAgent, 0)
	report.ByModel = sortedLines(byModel, 0)
	report.ByProject = sortedLines(byProject, 6)
	report.ByDay = sortedByLabel(byDay)
	for model := range unpriced {
		report.UnpricedModels = append(report.UnpricedModels, model)
	}
	sort.Strings(report.UnpricedModels)

	// Tool output that entered the context window.
	tools := map[string]*Line{}
	for _, tool := range data.Tools {
		if tool.Time.Before(since) {
			continue
		}
		add(tools, tool.Tool, tool.Bytes/4, 0)
	}
	report.Tools = sortedByTokens(tools, 6)

	// Cache rebuilds.
	breaks := FindCacheBreaks(data.Usages, prices)
	causes := map[string]*Line{}
	for _, cacheBreak := range breaks {
		add(causes, cacheBreak.Cause, cacheBreak.Usage.CacheWrite(), cacheBreak.Waste)
		report.CacheBreakUSD += cacheBreak.Waste
	}
	report.CacheBreaks = sortedLines(causes, 0)

	// Only quota snapshots from this period whose window hasn't reset yet are still true.
	var current []Quota
	for _, quota := range latestQuotas(data.Quotas) {
		if !quota.Time.Before(since) && quota.ResetsAt.After(now) {
			current = append(current, quota)
		}
	}
	report.Quotas = current
	report.Fixes = rankFixes(report, causes, expensiveMainUSD, expensiveSubagentUSD)
	return report
}

func isExpensive(model string) bool {
	model = strings.ToLower(model)
	return strings.Contains(model, "opus") || strings.Contains(model, "fable") || strings.Contains(model, "mythos")
}

func rankFixes(report Report, causes map[string]*Line, expensiveMain, expensiveSubagent float64) []Fix {
	var fixes []Fix
	if line := causes[CauseModelSwitch]; line != nil && line.USD > 0 {
		fixes = append(fixes, Fix{
			Title:   "Stop switching models mid-session",
			Detail:  fmt.Sprintf("%d switches rebuilt the prompt cache. Pick the model at session start (`model.default` in SLUICE.md); keep `model.switch_guard: warn` or set it to `ask`.", line.Requests),
			AtStake: line.USD,
		})
	}
	if line := causes[CauseIdle]; line != nil && line.USD > 0 {
		fixes = append(fixes, Fix{
			Title:   "Long pauses expired the cache",
			Detail:  fmt.Sprintf("%d resumes after the cache lifetime re-sent the whole conversation. After a long break, start a fresh session with a short summary instead of resuming a huge one.", line.Requests),
			AtStake: line.USD,
		})
	}
	if expensiveSubagent > 0 {
		fixes = append(fixes, Fix{
			Title:   "Run subagents on the fast tier",
			Detail:  "Subagents (search, exploration) ran on Opus/Fable. Set `model.subagents: fast` (Haiku costs a small fraction of Opus) unless a subagent needs deep reasoning.",
			AtStake: expensiveSubagent,
		})
	}
	if expensiveMain > 0 {
		fixes = append(fixes, Fix{
			Title:   "Default to the standard tier for routine work",
			Detail:  "Most spend is on Opus/Fable. Use `model.default: standard` (Sonnet: half of Opus list price) and switch to `deep` at the start of hard sessions. Measure with `sluice audit` after a week.",
			AtStake: expensiveMain * 0.5,
		})
	}
	if report.ThinkingUSD > 0 {
		fixes = append(fixes, Fix{
			Title:   "Lower the default effort",
			Detail:  "Thinking tokens are billed as output. Set `model.effort: medium` for routine work and raise it per task with /effort.",
			AtStake: report.ThinkingUSD * 0.5,
		})
	}
	if len(report.Tools) > 0 && report.Tools[0].Tokens > 200_000 {
		top := report.Tools[0]
		fixes = append(fixes, Fix{
			Title:   fmt.Sprintf("Trim %s output", top.Label),
			Detail:  fmt.Sprintf("%s results added ~%s tokens to context over %d calls. Ask for line ranges, `head`/`tail`, or filtered output; Sluice's output filter will do this automatically.", top.Label, humanTokens(top.Tokens), top.Requests),
			AtStake: 0,
		})
	}
	sort.SliceStable(fixes, func(i, j int) bool { return fixes[i].AtStake > fixes[j].AtStake })
	if len(fixes) > 3 {
		fixes = fixes[:3]
	}
	return fixes
}

func latestQuotas(quotas []Quota) []Quota {
	latest := map[string]Quota{}
	for _, quota := range quotas {
		if current, ok := latest[quota.Agent]; !ok || quota.Time.After(current.Time) {
			latest[quota.Agent] = quota
		}
	}
	var out []Quota
	for _, quota := range latest {
		out = append(out, quota)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Agent < out[j].Agent })
	return out
}

func agentName(agent string) string {
	if agent == "claude" {
		return "Claude Code"
	}
	return "Codex"
}

func projectName(cwd string) string {
	if cwd == "" {
		return "(unknown)"
	}
	return filepath.Base(filepath.Clean(cwd))
}

func sortedLines(table map[string]*Line, limit int) []Line {
	var lines []Line
	for _, line := range table {
		lines = append(lines, *line)
	}
	sort.Slice(lines, func(i, j int) bool {
		if lines[i].USD != lines[j].USD {
			return lines[i].USD > lines[j].USD
		}
		return lines[i].Tokens > lines[j].Tokens
	})
	if limit > 0 && len(lines) > limit {
		lines = lines[:limit]
	}
	return lines
}

func sortedByTokens(table map[string]*Line, limit int) []Line {
	var lines []Line
	for _, line := range table {
		lines = append(lines, *line)
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].Tokens > lines[j].Tokens })
	if limit > 0 && len(lines) > limit {
		lines = lines[:limit]
	}
	return lines
}

func sortedByLabel(table map[string]*Line) []Line {
	var lines []Line
	for _, line := range table {
		lines = append(lines, *line)
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].Label < lines[j].Label })
	return lines
}

func shorten(label string, width int) string {
	runes := []rune(label)
	if len(runes) <= width {
		return label
	}
	return string(runes[:width-3]) + "..."
}

func humanTokens(tokens int64) string {
	switch {
	case tokens >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(tokens)/1e9)
	case tokens >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(tokens)/1e6)
	case tokens >= 1_000:
		return fmt.Sprintf("%.1fk", float64(tokens)/1e3)
	}
	return fmt.Sprintf("%d", tokens)
}

func percent(part, whole float64) string {
	if whole <= 0 {
		return "  -"
	}
	return fmt.Sprintf("%3.0f%%", 100*part/whole)
}

// Render writes the report as plain text.
func (report Report) Render(out io.Writer) {
	fmt.Fprintf(out, "Sluice audit · since %s · %d log files · %d requests\n\n",
		report.Since.Local().Format("2006-01-02"), report.Files, report.Requests)
	if report.Requests == 0 {
		fmt.Fprintln(out, "No Claude Code or Codex usage found in this period.")
		return
	}

	fmt.Fprintf(out, "Spend at API list prices: $%.2f", report.TotalUSD)
	var parts []string
	for _, agent := range report.ByAgent {
		parts = append(parts, fmt.Sprintf("%s $%.2f", agent.Label, agent.USD))
	}
	fmt.Fprintf(out, "  (%s)\n", strings.Join(parts, " · "))
	fmt.Fprintln(out, "On a subscription this is the API-equivalent value of what you used, not your bill.")
	if len(report.UnpricedModels) > 0 {
		fmt.Fprintf(out, "Not priced (tokens only): %s. Add them under `prices:` in SLUICE.md.\n", strings.Join(report.UnpricedModels, ", "))
	}

	fmt.Fprintln(out, "\nWhere it goes")
	for _, class := range report.ByClass {
		fmt.Fprintf(out, "  %-24s %9s tok  $%9.2f  %s\n", class.Label, humanTokens(class.Tokens), class.USD, percent(class.USD, report.TotalUSD))
	}
	if report.ThinkingUSD > 0 {
		fmt.Fprintf(out, "  thinking (part of output): $%.2f  %s\n", report.ThinkingUSD, percent(report.ThinkingUSD, report.TotalUSD))
	}
	if report.SubagentUSD > 0 {
		fmt.Fprintf(out, "  subagents:                 $%.2f  %s\n", report.SubagentUSD, percent(report.SubagentUSD, report.TotalUSD))
	}

	renderTable(out, "By model", report.ByModel, report.TotalUSD)
	renderTable(out, "By project", report.ByProject, report.TotalUSD)
	renderTable(out, "Last 7 days", report.ByDay, report.TotalUSD)

	if len(report.Tools) > 0 {
		fmt.Fprintln(out, "\nTool output added to context (Claude Code)")
		for _, tool := range report.Tools {
			fmt.Fprintf(out, "  %-32s %6d calls  ~%s tok\n", shorten(tool.Label, 32), tool.Requests, humanTokens(tool.Tokens))
		}
	}

	fmt.Fprintf(out, "\nCache rebuilds: $%.2f extra versus cache hits\n", report.CacheBreakUSD)
	if len(report.CacheBreaks) == 0 {
		fmt.Fprintln(out, "  none detected")
	}
	for _, cause := range report.CacheBreaks {
		fmt.Fprintf(out, "  %-58s %4d  $%.2f\n", cause.Label, cause.Requests, cause.USD)
	}

	fmt.Fprintln(out, "\nPlan quota")
	for _, quota := range report.Quotas {
		window := fmt.Sprintf("%d-day", quota.WindowMinutes/1440)
		if quota.WindowMinutes < 1440 {
			window = fmt.Sprintf("%d-hour", quota.WindowMinutes/60)
		}
		fmt.Fprintf(out, "  %s (%s plan): %.0f%% of the %s window used as of %s, resets %s\n", agentName(quota.Agent), quota.Plan,
			quota.UsedPercent, window, quota.Time.Local().Format("2006-01-02"), quota.ResetsAt.Local().Format("2006-01-02"))
	}
	if len(report.Quotas) == 0 {
		fmt.Fprintln(out, "  Codex: no current quota snapshot in this period.")
	}
	fmt.Fprintln(out, "  Claude Code: plan usage isn't in local logs; run /usage inside Claude Code.")

	if len(report.Fixes) > 0 {
		fmt.Fprintln(out, "\nTop fixes (ranked by the spend each one acts on; not a promised saving)")
		for index, fix := range report.Fixes {
			stake := ""
			if fix.AtStake > 0 {
				stake = fmt.Sprintf("  [up to $%.2f]", fix.AtStake)
			}
			fmt.Fprintf(out, "  %d. %s%s\n     %s\n", index+1, fix.Title, stake, fix.Detail)
		}
	}
	fmt.Fprintf(out, "\nPrices: Anthropic list prices as of %s, cache and fast mode included. Logs are read locally; nothing is sent anywhere.\n", PricesAsOf)
}

func renderTable(out io.Writer, title string, lines []Line, total float64) {
	if len(lines) == 0 {
		return
	}
	fmt.Fprintf(out, "\n%s\n", title)
	for _, line := range lines {
		fmt.Fprintf(out, "  %-32s %6d req  %9s tok  $%9.2f  %s\n", shorten(line.Label, 32), line.Requests, humanTokens(line.Tokens), line.USD, percent(line.USD, total))
	}
}
