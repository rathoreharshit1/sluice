package audit

import (
	"sort"
	"strings"
)

// Price is USD per million tokens.
type Price struct {
	Input        float64 `yaml:"input"`
	Output       float64 `yaml:"output"`
	CacheWrite5m float64 `yaml:"cache_write_5m"`
	CacheWrite1h float64 `yaml:"cache_write_1h"`
	CacheRead    float64 `yaml:"cache_read"`
}

// PricesAsOf labels the bundled table; prices change, so reports show this date.
const PricesAsOf = "2026-11"

// builtinPrices are Anthropic first-party list prices. Keys match by prefix, longest first,
// so "claude-opus-5-5[1m]" or a dated suffix still resolves.
var builtinPrices = map[string]Price{
	"claude-fable-5-2":  {8, 40, 10, 16, 0.20},
	"claude-mythos-5-2": {8, 40, 10, 16, 0.20},
	"claude-fable-5-1":  {10, 50, 12.5, 20, 0.25},
	"claude-mythos-5-1": {10, 50, 12.5, 20, 0.25},
	"claude-fable-5":    {10, 50, 12.5, 20, 1.00},
	"claude-opus-5-5":   {4, 20, 5, 8, 0.20},
	"claude-opus-5":     {5, 25, 6.25, 10, 0.50},
	"claude-opus-4-8":   {5, 25, 6.25, 10, 0.50},
	"claude-opus-4-7":   {5, 25, 6.25, 10, 0.50},
	"claude-opus-4-6":   {5, 25, 6.25, 10, 0.50},
	"claude-sonnet-5-5": {2, 10, 2.5, 4, 0.10},
	"claude-sonnet-5":   {2, 10, 2.5, 4, 0.20},
	"claude-sonnet-4-6": {3, 15, 3.75, 6, 0.30},
	"claude-haiku-5-5":  {0.10, 0.50, 0.125, 0.20, 0.01},
	"claude-haiku-4-5":  {1, 5, 1.25, 2, 0.10},
}

// PriceTable resolves a model name to a price; user overrides win over the bundled table.
type PriceTable struct {
	byPrefix map[string]Price
	prefixes []string
}

// NewPriceTable merges overrides (from SLUICE.md `prices:`) over the bundled prices.
func NewPriceTable(overrides map[string]Price) PriceTable {
	merged := map[string]Price{}
	for model, price := range builtinPrices {
		merged[model] = price
	}
	for model, price := range overrides {
		merged[strings.ToLower(model)] = price
	}
	prefixes := make([]string, 0, len(merged))
	for model := range merged {
		prefixes = append(prefixes, model)
	}
	sort.Slice(prefixes, func(i, j int) bool { return len(prefixes[i]) > len(prefixes[j]) })
	return PriceTable{byPrefix: merged, prefixes: prefixes}
}

// Lookup returns the price for a model and whether one is known.
func (table PriceTable) Lookup(model string) (Price, bool) {
	model = strings.ToLower(model)
	for _, prefix := range table.prefixes {
		if strings.HasPrefix(model, prefix) {
			return table.byPrefix[prefix], true
		}
	}
	return Price{}, false
}

// Cost returns the USD cost of one usage record, and false when the model has no price.
func (table PriceTable) Cost(usage Usage) (float64, bool) {
	price, ok := table.Lookup(usage.Model)
	if !ok {
		return 0, false
	}
	cost := (float64(usage.Input)*price.Input +
		float64(usage.Output)*price.Output +
		float64(usage.CacheWrite5m)*price.CacheWrite5m +
		float64(usage.CacheWrite1h)*price.CacheWrite1h +
		float64(usage.CacheRead)*price.CacheRead) / 1e6
	if usage.Fast {
		cost *= 2 // fast mode is billed at 2x on the models that offer it
	}
	return cost, true
}
