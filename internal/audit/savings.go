package audit

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
)

// FilterSaving is one command output that Sluice shortened (counts only, never content).
type FilterSaving struct {
	Time     time.Time `json:"time"`
	Project  string    `json:"project"`
	BytesIn  int64     `json:"bytes_in"`
	BytesOut int64     `json:"bytes_out"`
	LinesIn  int64     `json:"lines_in"`
	LinesOut int64     `json:"lines_out"`
}

// Savings summarizes filter savings.
type Savings struct {
	Outputs     int     `json:"outputs_shortened"`
	TokensSaved int64   `json:"tokens_kept_out"` // approx: bytes / 4
	USD         float64 `json:"usd_at_least"`
}

// ReadFilterLedger loads ledger entries since a time; project ("" = all) filters by folder.
func ReadFilterLedger(path string, since time.Time, project string) []FilterSaving {
	var entries []FilterSaving
	_ = eachLine(path, func(line []byte) {
		var entry FilterSaving
		if json.Unmarshal(line, &entry) != nil || entry.Time.Before(since) {
			return
		}
		if project != "" && !samePath(entry.Project, project) {
			return
		}
		entries = append(entries, entry)
	})
	return entries
}

func samePath(a, b string) bool {
	return a != "" && strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// SummarizeSavings converts ledger entries into tokens and a conservative dollar figure:
// each kept-out token is priced once at the model's cache-write rate, although in a real
// session it would also have been re-read (cache read) on every later turn.
func SummarizeSavings(entries []FilterSaving, prices PriceTable, model string) Savings {
	var savings Savings
	for _, entry := range entries {
		if saved := entry.BytesIn - entry.BytesOut; saved > 0 {
			savings.Outputs++
			savings.TokensSaved += saved / 4
		}
	}
	if price, ok := prices.Lookup(ModelID(model)); ok {
		savings.USD = float64(savings.TokensSaved) * price.CacheWrite1h / 1e6
	}
	return savings
}

// ModelID maps Claude Code aliases (haiku, sonnet, opus, fable) to current model ids.
func ModelID(model string) string {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "haiku":
		return "claude-haiku-5-5"
	case "sonnet":
		return "claude-sonnet-5-5"
	case "opus":
		return "claude-opus-5-5"
	case "fable":
		return "claude-fable-5-2"
	}
	return model
}
