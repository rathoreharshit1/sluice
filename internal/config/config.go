// Package config parses SLUICE.md files and merges global, project and local scopes.
//
// A SLUICE.md file is YAML frontmatter (settings) followed by a Markdown body (rules).
// Later scopes override earlier ones, except locks, which can only tighten:
// model.allow is intersected, model.max_effort and budget.daily_warn_usd take the minimum.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// FileName is the name of the single file users edit.
const FileName = "SLUICE.md"

// LocalFileName is the gitignored personal override in a project.
const LocalFileName = "SLUICE.local.md"

var (
	tiers   = []string{"fast", "standard", "deep"}
	efforts = []string{"low", "medium", "high", "xhigh", "max"} // max = no cap
	// defaultEfforts are the levels an agent can start at (Claude Code's effortLevel has no "max").
	defaultEfforts = []string{"low", "medium", "high", "xhigh"}
	profiles       = []string{"measure", "safe", "max"}
	voices         = []string{"off", "lite", "standard", "tight"}
	specModes      = []string{"off", "hint", "gate"}
	switchGuards   = []string{"off", "warn", "ask", "block"}
	ruleUpdates    = []string{"off", "suggest", "edit"}
	agentNames     = []string{"claude", "codex", "cursor"}
	reportKinds    = []string{"usd", "quota"}
)

// Raw is one parsed SLUICE.md. Pointer and nil-slice fields mean "not set in this scope".
type Raw struct {
	Profile *string    `yaml:"profile"`
	Agents  []string   `yaml:"agents"`
	Model   rawModel   `yaml:"model"`
	Output  rawOutput  `yaml:"output"`
	Prompt  rawPrompt  `yaml:"prompt"`
	Input   rawInput   `yaml:"input"`
	Budget  rawBudget  `yaml:"budget"`
	Privacy rawPrivacy `yaml:"privacy"`
	Rules   rawRules   `yaml:"rules"`
	// Tiers optionally overrides the tier -> model mapping per agent, e.g. {fast: {claude: haiku}}.
	Tiers map[string]map[string]string `yaml:"tiers"`
	// Prices adds or overrides USD-per-million-token prices for `sluice audit`, by model prefix.
	Prices map[string]PriceSpec `yaml:"prices"`

	Body string `yaml:"-"`
	Path string `yaml:"-"`
}

// PriceSpec is a model price in USD per million tokens.
type PriceSpec struct {
	Input        float64 `yaml:"input"`
	Output       float64 `yaml:"output"`
	CacheWrite5m float64 `yaml:"cache_write_5m"`
	CacheWrite1h float64 `yaml:"cache_write_1h"`
	CacheRead    float64 `yaml:"cache_read"`
}

type rawModel struct {
	Default     *string  `yaml:"default"`
	Allow       []string `yaml:"allow"`
	Effort      *string  `yaml:"effort"`
	MaxEffort   *string  `yaml:"max_effort"`
	Subagents   *string  `yaml:"subagents"`
	SwitchGuard *string  `yaml:"switch_guard"`
}

type rawOutput struct {
	Voice *string `yaml:"voice"`
}

type rawPrompt struct {
	Spec *string `yaml:"spec"`
}

type rawInput struct {
	Filter            *bool `yaml:"filter"`
	ReadNudgeLines    *int  `yaml:"read_nudge_lines"`
	RulesBudgetTokens *int  `yaml:"rules_budget_tokens"`
	CodeMap           *bool `yaml:"code_map"`
	CodeMapTokens     *int  `yaml:"code_map_tokens"`
}

type rawRules struct {
	AutoUpdate *string `yaml:"auto_update"`
}

type rawBudget struct {
	DailyWarnUSD *float64 `yaml:"daily_warn_usd"`
	Report       []string `yaml:"report"`
}

type rawPrivacy struct {
	Telemetry *bool `yaml:"telemetry"`
}

// Config is the effective, fully resolved configuration.
type Config struct {
	Profile           string
	Agents            []string
	DefaultTier       string
	AllowTiers        []string
	Effort            string // starting effort, already clamped to MaxEffort
	MaxEffort         string
	SubagentTier      string
	SwitchGuard       string
	Voice             string
	Spec              string
	Filter            bool
	ReadNudgeLines    int
	RulesBudgetTokens int
	CodeMap           bool
	CodeMapTokens     int
	RulesAutoUpdate   string
	DailyWarnUSD      float64
	Report            []string
	Tiers             map[string]map[string]string
	Prices            map[string]PriceSpec

	GlobalBody  string
	ProjectBody string // project + local bodies
	Sources     []string
}

// Defaults returns the built-in configuration used when no file sets a value.
func Defaults() Config {
	return Config{
		Profile:           "safe",
		Agents:            slices.Clone(agentNames),
		DefaultTier:       "standard",
		AllowTiers:        slices.Clone(tiers),
		Effort:            "high",
		MaxEffort:         "max",
		SubagentTier:      "fast",
		SwitchGuard:       "warn",
		Voice:             "lite",
		Spec:              "hint",
		Filter:            true,
		ReadNudgeLines:    400,
		RulesBudgetTokens: 600,
		CodeMap:           true,
		CodeMapTokens:     4000,
		RulesAutoUpdate:   "suggest",
		DailyWarnUSD:      25,
		Report:            slices.Clone(reportKinds),
		Tiers: map[string]map[string]string{
			"fast":     {"claude": "haiku"},
			"standard": {"claude": "sonnet"},
			"deep":     {"claude": "opus"},
		},
	}
}

// Parse splits a SLUICE.md into frontmatter and body and decodes the frontmatter strictly,
// so a typo in a key is reported instead of silently ignored.
func Parse(data []byte, path string) (*Raw, error) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM (Windows editors)
	raw := &Raw{Path: path}

	if !bytes.HasPrefix(data, []byte("---\n")) {
		raw.Body = strings.TrimSpace(string(data))
		return raw, nil
	}
	// Keep the newline before the closing fence so an empty frontmatter ("---\n---") also matches.
	rest := data[len("---"):]
	end := bytes.Index(rest, []byte("\n---"))
	if end < 0 {
		return nil, fmt.Errorf("%s: frontmatter starts with --- but has no closing ---", path)
	}
	front := rest[:end+1]
	after := rest[end+len("\n---"):]
	if i := bytes.IndexByte(after, '\n'); i >= 0 {
		after = after[i+1:]
	} else {
		after = nil
	}

	dec := yaml.NewDecoder(bytes.NewReader(front))
	dec.KnownFields(true)
	if err := dec.Decode(raw); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	raw.Body = CleanBody(string(after))
	return raw, nil
}

var htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
var blankRuns = regexp.MustCompile(`\n{3,}`)

// CleanBody removes HTML comments (guidance for humans, never sent to the agent) and
// collapses blank lines, so only real rules cost tokens.
func CleanBody(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = htmlComment.ReplaceAllString(text, "")
	text = blankRuns.ReplaceAllString(text, "\n\n")
	text = strings.TrimSpace(text)
	// A heading with nothing under it is just noise.
	if !strings.Contains(text, "\n") && strings.HasPrefix(text, "#") {
		return ""
	}
	return text
}

// LoadFile reads and parses a SLUICE.md. A missing file returns (nil, nil).
func LoadFile(path string) (*Raw, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(data, path)
}

// GlobalDir is ~/.sluice (overridable with SLUICE_HOME for tests and portable installs).
func GlobalDir() (string, error) {
	if dir := os.Getenv("SLUICE_HOME"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".sluice"), nil
}

// Load resolves global, project and local files for projectDir (empty = global only).
func Load(projectDir string) (Config, []*Raw, error) {
	globalDir, err := GlobalDir()
	if err != nil {
		return Config{}, nil, err
	}
	paths := []string{filepath.Join(globalDir, FileName)}
	if projectDir != "" {
		paths = append(paths, filepath.Join(projectDir, FileName), filepath.Join(projectDir, LocalFileName))
	}
	var raws []*Raw
	for _, path := range paths {
		raw, err := LoadFile(path)
		if err != nil {
			return Config{}, nil, err
		}
		if raw != nil {
			raws = append(raws, raw)
		}
	}
	cfg, err := Merge(raws, globalDir)
	return cfg, raws, err
}

// Merge applies scopes in order (global, project, local) on top of Defaults and validates.
func Merge(raws []*Raw, globalDir string) (Config, error) {
	cfg := Defaults()
	var projectBodies []string
	for _, raw := range raws {
		if err := validate(raw); err != nil {
			return Config{}, err
		}
		cfg.Sources = append(cfg.Sources, raw.Path)
		if filepath.Clean(filepath.Dir(raw.Path)) == filepath.Clean(globalDir) {
			cfg.GlobalBody = raw.Body
		} else if raw.Body != "" {
			projectBodies = append(projectBodies, raw.Body)
		}

		setString(&cfg.Profile, raw.Profile)
		if raw.Agents != nil {
			cfg.Agents = slices.Clone(raw.Agents)
		}
		setString(&cfg.DefaultTier, raw.Model.Default)
		setString(&cfg.Effort, raw.Model.Effort)
		setString(&cfg.SubagentTier, raw.Model.Subagents)
		setString(&cfg.SwitchGuard, raw.Model.SwitchGuard)
		setString(&cfg.Voice, raw.Output.Voice)
		setString(&cfg.Spec, raw.Prompt.Spec)
		if raw.Input.Filter != nil {
			cfg.Filter = *raw.Input.Filter
		}
		if raw.Input.ReadNudgeLines != nil {
			cfg.ReadNudgeLines = *raw.Input.ReadNudgeLines
		}
		if raw.Input.RulesBudgetTokens != nil {
			cfg.RulesBudgetTokens = *raw.Input.RulesBudgetTokens
		}
		if raw.Input.CodeMap != nil {
			cfg.CodeMap = *raw.Input.CodeMap
		}
		if raw.Input.CodeMapTokens != nil {
			cfg.CodeMapTokens = *raw.Input.CodeMapTokens
		}
		setString(&cfg.RulesAutoUpdate, raw.Rules.AutoUpdate)
		if raw.Budget.Report != nil {
			cfg.Report = slices.Clone(raw.Budget.Report)
		}
		for model, price := range raw.Prices {
			if cfg.Prices == nil {
				cfg.Prices = map[string]PriceSpec{}
			}
			cfg.Prices[model] = price
		}
		for tier, byAgent := range raw.Tiers {
			for agent, model := range byAgent {
				if cfg.Tiers[tier] == nil {
					cfg.Tiers[tier] = map[string]string{}
				}
				cfg.Tiers[tier][agent] = model
			}
		}

		// Locks: tighten only.
		if raw.Model.Allow != nil {
			cfg.AllowTiers = intersect(cfg.AllowTiers, raw.Model.Allow)
		}
		if raw.Model.MaxEffort != nil && rank(efforts, *raw.Model.MaxEffort) < rank(efforts, cfg.MaxEffort) {
			cfg.MaxEffort = *raw.Model.MaxEffort
		}
		if raw.Budget.DailyWarnUSD != nil && *raw.Budget.DailyWarnUSD < cfg.DailyWarnUSD {
			cfg.DailyWarnUSD = *raw.Budget.DailyWarnUSD
		}
	}
	cfg.ProjectBody = strings.Join(projectBodies, "\n\n")
	if rank(efforts, cfg.Effort) > rank(efforts, cfg.MaxEffort) {
		cfg.Effort = cfg.MaxEffort // the cap wins over the starting level
	}

	if len(cfg.AllowTiers) == 0 {
		return Config{}, errors.New("model.allow: no tier is allowed after merging scopes (locks only tighten)")
	}
	if !slices.Contains(cfg.AllowTiers, cfg.DefaultTier) {
		return Config{}, fmt.Errorf("model.default %q is not in the allowed tiers %v", cfg.DefaultTier, cfg.AllowTiers)
	}
	if !slices.Contains(cfg.AllowTiers, cfg.SubagentTier) {
		return Config{}, fmt.Errorf("model.subagents %q is not in the allowed tiers %v", cfg.SubagentTier, cfg.AllowTiers)
	}
	return cfg, nil
}

func validate(raw *Raw) error {
	checks := []struct {
		key   string
		value *string
		valid []string
	}{
		{"profile", raw.Profile, profiles},
		{"model.default", raw.Model.Default, tiers},
		{"model.effort", raw.Model.Effort, defaultEfforts},
		{"model.max_effort", raw.Model.MaxEffort, efforts},
		{"model.subagents", raw.Model.Subagents, tiers},
		{"model.switch_guard", raw.Model.SwitchGuard, switchGuards},
		{"output.voice", raw.Output.Voice, voices},
		{"prompt.spec", raw.Prompt.Spec, specModes},
		{"rules.auto_update", raw.Rules.AutoUpdate, ruleUpdates},
	}
	for _, check := range checks {
		if check.value != nil && !slices.Contains(check.valid, *check.value) {
			return fmt.Errorf("%s: %s must be one of %v, got %q", raw.Path, check.key, check.valid, *check.value)
		}
	}
	lists := []struct {
		key    string
		values []string
		valid  []string
	}{
		{"agents", raw.Agents, agentNames},
		{"model.allow", raw.Model.Allow, tiers},
		{"budget.report", raw.Budget.Report, reportKinds},
	}
	for _, list := range lists {
		for _, value := range list.values {
			if !slices.Contains(list.valid, value) {
				return fmt.Errorf("%s: %s contains %q; valid values are %v", raw.Path, list.key, value, list.valid)
			}
		}
	}
	for tier := range raw.Tiers {
		if !slices.Contains(tiers, tier) {
			return fmt.Errorf("%s: tiers.%s is not a tier; valid tiers are %v", raw.Path, tier, tiers)
		}
	}
	if raw.Privacy.Telemetry != nil && *raw.Privacy.Telemetry {
		return fmt.Errorf("%s: privacy.telemetry cannot be true; Sluice has no telemetry", raw.Path)
	}
	if raw.Input.CodeMapTokens != nil && (*raw.Input.CodeMapTokens < 500 || *raw.Input.CodeMapTokens > 50000) {
		return fmt.Errorf("%s: input.code_map_tokens must be between 500 and 50000", raw.Path)
	}
	if raw.Budget.DailyWarnUSD != nil && *raw.Budget.DailyWarnUSD < 0 {
		return fmt.Errorf("%s: budget.daily_warn_usd cannot be negative", raw.Path)
	}
	return nil
}

func setString(dst *string, src *string) {
	if src != nil {
		*dst = *src
	}
}

func intersect(current, next []string) []string {
	var out []string
	for _, value := range current {
		if slices.Contains(next, value) {
			out = append(out, value)
		}
	}
	return out
}

func rank(order []string, value string) int {
	return slices.Index(order, value)
}

// ModelFor returns the agent-specific model name for a tier, or "" if none is mapped.
func (cfg Config) ModelFor(tier, agent string) string {
	return cfg.Tiers[tier][agent]
}

// ApproxTokens estimates tokens for lint and previews only (about 4 characters per token).
func ApproxTokens(text string) int {
	return (len(text) + 3) / 4
}
