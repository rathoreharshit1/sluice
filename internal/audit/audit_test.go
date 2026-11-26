package audit

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestCollect_ClaudeDedupesAndAttributesTools(t *testing.T) {
	dir := t.TempDir()
	writeLines(t, filepath.Join(dir, "claude", "projects", "p", "s.jsonl"),
		// The same response logged twice (one line per content block); the last one wins.
		`{"type":"assistant","timestamp":"2026-11-10T10:00:00Z","sessionId":"s1","cwd":"C:\\work\\app","requestId":"r1","effort":"high","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"t1","name":"Bash"}],"usage":{"input_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":5}}}`,
		`{"type":"assistant","timestamp":"2026-11-10T10:00:00Z","sessionId":"s1","cwd":"C:\\work\\app","requestId":"r1","effort":"high","message":{"id":"m1","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":2,"cache_creation_input_tokens":1000,"cache_read_input_tokens":0,"output_tokens":100,"output_tokens_details":{"thinking_tokens":40},"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":1000}}}}`,
		`{"type":"user","timestamp":"2026-11-10T10:00:01Z","sessionId":"s1","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"12345678"}]}}`,
		`not json at all "usage"`,
		`{"type":"assistant","timestamp":"2020-01-01T00:00:00Z","sessionId":"old","requestId":"r0","message":{"id":"m0","model":"claude-opus-5-5","usage":{"input_tokens":999,"output_tokens":999}}}`,
	)
	data, err := Collect(Options{ClaudeDir: filepath.Join(dir, "claude"), CodexDir: filepath.Join(dir, "none"), Since: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Usages) != 1 {
		t.Fatalf("want 1 deduped usage in the period, got %d", len(data.Usages))
	}
	usage := data.Usages[0]
	if usage.Input != 2 || usage.CacheWrite1h != 1000 || usage.Output != 100 || usage.Thinking != 40 || usage.Effort != "high" {
		t.Errorf("usage = %+v", usage)
	}
	if len(data.Tools) != 1 || data.Tools[0].Tool != "Bash" || data.Tools[0].Bytes != 8 {
		t.Errorf("tools = %+v", data.Tools)
	}
	if data.Skipped != 1 {
		t.Errorf("skipped = %d", data.Skipped)
	}

	cost, ok := NewPriceTable(nil).Cost(usage)
	want := (2*4 + 100*20 + 1000*8) / 1e6
	if !ok || !near(cost, want) {
		t.Errorf("cost = %v, want %v", cost, want)
	}
}

func TestCollect_CodexUsesDeltasAndQuota(t *testing.T) {
	dir := t.TempDir()
	token := func(input, cached, output int) string {
		return `{"timestamp":"2026-11-10T10:00:00Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":` +
			itoa(input) + `,"cached_input_tokens":` + itoa(cached) + `,"output_tokens":` + itoa(output) +
			`,"reasoning_output_tokens":0}},"rate_limits":{"plan_type":"plus","primary":{"used_percent":12.5,"window_minutes":300,"resets_at":4102444800}}}}`
	}
	writeLines(t, filepath.Join(dir, "codex", "sessions", "2026", "11", "10", "rollout-x.jsonl"),
		`{"timestamp":"2026-11-10T09:59:00Z","type":"session_meta","payload":{"session_id":"c1","cwd":"C:\\work\\app"}}`,
		`{"timestamp":"2026-11-10T09:59:00Z","type":"turn_context","payload":{"model":"gpt-x","effort":"medium"}}`,
		token(1000, 600, 50),
		token(1000, 600, 50), // repeated total: adds nothing
		token(2500, 1800, 80),
	)
	data, err := Collect(Options{ClaudeDir: filepath.Join(dir, "none"), CodexDir: filepath.Join(dir, "codex"), Since: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Usages) != 2 {
		t.Fatalf("want 2 requests, got %d", len(data.Usages))
	}
	second := data.Usages[1]
	if second.Input != 300 || second.CacheRead != 1200 || second.Output != 30 || second.Model != "gpt-x" {
		t.Errorf("second = %+v", second)
	}
	report := Build(data, NewPriceTable(nil), time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC))
	if len(report.UnpricedModels) != 1 || len(report.Quotas) != 1 || report.Quotas[0].UsedPercent != 12.5 {
		t.Errorf("unpriced %v quotas %+v", report.UnpricedModels, report.Quotas)
	}
}

func itoa(value int) string { return strconv.Itoa(value) }

func TestFindCacheBreaks_Causes(t *testing.T) {
	base := time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC)
	session := func(minutes int, model string, read, write int64) Usage {
		return Usage{Agent: "claude", Session: "s", Model: model, Time: base.Add(time.Duration(minutes) * time.Minute), CacheRead: read, CacheWrite5m: write}
	}
	usages := []Usage{
		session(0, "claude-opus-5-5", 0, 50_000),        // first request: not a break
		session(1, "claude-opus-5-5", 50_000, 1_000),    // normal hit
		session(2, "claude-sonnet-5-5", 0, 51_000),      // model switch
		session(30, "claude-sonnet-5-5", 0, 52_000),     // idle beyond 5m
		session(31, "claude-sonnet-5-5", 1_000, 53_000), // something else changed
	}
	breaks := FindCacheBreaks(usages, NewPriceTable(nil))
	var causes []string
	for _, cacheBreak := range breaks {
		causes = append(causes, cacheBreak.Cause)
	}
	want := []string{CauseModelSwitch, CauseIdle, CauseOther}
	if strings.Join(causes, "|") != strings.Join(want, "|") {
		t.Fatalf("causes = %v, want %v", causes, want)
	}
	if !near(breaks[0].Waste, 51_000*(2.5-0.10)/1e6) {
		t.Errorf("waste = %v", breaks[0].Waste)
	}
}

func TestPriceTable_PrefixAndOverride(t *testing.T) {
	table := NewPriceTable(map[string]Price{"gpt-x": {Input: 1, Output: 2}})
	if price, ok := table.Lookup("claude-opus-5-5[1m]"); !ok || price.Input != 4 {
		t.Errorf("opus lookup = %+v %v", price, ok)
	}
	if price, ok := table.Lookup("claude-opus-5"); !ok || price.Input != 5 {
		t.Errorf("opus 5 must not match opus 5.5: %+v", price)
	}
	if _, ok := table.Lookup("GPT-X-mini"); !ok {
		t.Error("override not applied")
	}
	if _, ok := table.Lookup("unknown-model"); ok {
		t.Error("unknown model priced")
	}
}
