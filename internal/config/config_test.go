package config

import (
	"path/filepath"
	"slices"
	"testing"

	"sluice/internal/tmpl"
)

func mustParse(t *testing.T, text, path string) *Raw {
	t.Helper()
	raw, err := Parse([]byte(text), path)
	if err != nil {
		t.Fatalf("Parse(%s): %v", path, err)
	}
	return raw
}

func TestParse_StarterTemplatesAreValidAndSendNoPlaceholders(t *testing.T) {
	for name, text := range map[string]string{"project": tmpl.Starter, "global": tmpl.GlobalStarter} {
		raw := mustParse(t, text, "/g/SLUICE.md")
		if _, err := Merge([]*Raw{raw}, "/g"); err != nil {
			t.Fatalf("%s starter does not merge: %v", name, err)
		}
		if raw.Body != "" {
			t.Fatalf("%s starter would send placeholder rules to the agent: %q", name, raw.Body)
		}
	}
}

func TestCleanBody_StripsCommentsKeepsRules(t *testing.T) {
	got := CleanBody("# Rules\n\n<!-- note\nmore -->\n\n\n\n- one\r\n- two <!-- inline -->\n")
	if got != "# Rules\n\n- one\n- two" {
		t.Fatalf("got %q", got)
	}
}

func TestParse_CRLFAndEmptyFrontmatter(t *testing.T) {
	raw := mustParse(t, "---\r\nprofile: max\r\n---\r\nrules\r\n", "a")
	if *raw.Profile != "max" || raw.Body != "rules" {
		t.Fatalf("got profile %q body %q", *raw.Profile, raw.Body)
	}
	raw = mustParse(t, "---\n---\nonly body", "b")
	if raw.Profile != nil || raw.Body != "only body" {
		t.Fatalf("empty frontmatter: %+v", raw)
	}
	raw = mustParse(t, "no frontmatter", "c")
	if raw.Body != "no frontmatter" {
		t.Fatalf("plain body: %q", raw.Body)
	}
}

func TestParse_UnknownKeyIsAnError(t *testing.T) {
	if _, err := Parse([]byte("---\nmodle:\n  default: fast\n---\n"), "x"); err == nil {
		t.Fatal("expected an error for the misspelled key")
	}
}

func TestParse_MissingClosingFenceIsAnError(t *testing.T) {
	if _, err := Parse([]byte("---\nprofile: safe\n"), "x"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestMerge_LocksOnlyTighten(t *testing.T) {
	global := mustParse(t, "---\nmodel:\n  allow: [fast, standard]\n  max_effort: medium\nbudget:\n  daily_warn_usd: 10\n---\nG", filepath.Join("/g", "SLUICE.md"))
	project := mustParse(t, "---\nmodel:\n  default: fast\n  allow: [fast, standard, deep]\n  max_effort: max\nbudget:\n  daily_warn_usd: 50\n---\nP", filepath.Join("/p", "SLUICE.md"))

	cfg, err := Merge([]*Raw{global, project}, "/g")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.AllowTiers, []string{"fast", "standard"}) {
		t.Errorf("allow loosened: %v", cfg.AllowTiers)
	}
	if cfg.MaxEffort != "medium" {
		t.Errorf("effort loosened: %s", cfg.MaxEffort)
	}
	if cfg.DailyWarnUSD != 10 {
		t.Errorf("budget loosened: %v", cfg.DailyWarnUSD)
	}
	if cfg.DefaultTier != "fast" {
		t.Errorf("non-lock setting not overridden: %s", cfg.DefaultTier)
	}
	if cfg.GlobalBody != "G" || cfg.ProjectBody != "P" {
		t.Errorf("bodies: %q %q", cfg.GlobalBody, cfg.ProjectBody)
	}
}

func TestMerge_EffortIsClampedToCap(t *testing.T) {
	raw := mustParse(t, "---\nmodel:\n  effort: xhigh\n  max_effort: medium\n---\n", "/p/SLUICE.md")
	cfg, err := Merge([]*Raw{raw}, "/g")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Effort != "medium" {
		t.Fatalf("effort %s was not clamped to cap %s", cfg.Effort, cfg.MaxEffort)
	}
	bad := mustParse(t, "---\nmodel:\n  effort: max\n---\n", "/p/SLUICE.md")
	if _, err := Merge([]*Raw{bad}, "/g"); err == nil {
		t.Fatal("effort: max must be rejected (Claude Code's effortLevel has no max)")
	}
}

func TestMerge_DefaultOutsideAllowIsAnError(t *testing.T) {
	raw := mustParse(t, "---\nmodel:\n  allow: [fast]\n---\n", "/p/SLUICE.md")
	if _, err := Merge([]*Raw{raw}, "/g"); err == nil {
		t.Fatal("expected an error: default tier 'standard' is not allowed")
	}
}

func TestMerge_InvalidValuesAreRejected(t *testing.T) {
	cases := []string{
		"---\noutput:\n  voice: grunt\n---\n",
		"---\nagents: [vim]\n---\n",
		"---\nprivacy:\n  telemetry: true\n---\n",
		"---\ntiers:\n  huge: {claude: opus}\n---\n",
	}
	for _, text := range cases {
		raw := mustParse(t, text, "/p/SLUICE.md")
		if _, err := Merge([]*Raw{raw}, "/g"); err == nil {
			t.Errorf("expected an error for %q", text)
		}
	}
}

func TestMerge_TierOverride(t *testing.T) {
	raw := mustParse(t, "---\ntiers:\n  deep: {claude: \"opus[1m]\", codex: big}\n---\n", "/p/SLUICE.md")
	cfg, err := Merge([]*Raw{raw}, "/g")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ModelFor("deep", "claude") != "opus[1m]" || cfg.ModelFor("deep", "codex") != "big" || cfg.ModelFor("fast", "claude") != "haiku" {
		t.Fatalf("tiers = %v", cfg.Tiers)
	}
}
