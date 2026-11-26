package audit

import (
	"encoding/json"
	"time"
)

type codexLine struct {
	Timestamp time.Time       `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexTokens struct {
	InputTokens           int64 `json:"input_tokens"`
	CachedInputTokens     int64 `json:"cached_input_tokens"`
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
}

type codexPayload struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	ID        string `json:"id"`
	Cwd       string `json:"cwd"`
	Model     string `json:"model"`
	Effort    string `json:"effort"`
	Info      *struct {
		Total codexTokens `json:"total_token_usage"`
	} `json:"info"`
	RateLimits *struct {
		PlanType string `json:"plan_type"`
		Primary  *struct {
			UsedPercent   float64 `json:"used_percent"`
			WindowMinutes int     `json:"window_minutes"`
			ResetsAt      int64   `json:"resets_at"`
		} `json:"primary"`
	} `json:"rate_limits"`
}

// readCodexFile turns one Codex rollout into usage records. Codex logs running totals, so
// each request is the difference from the previous total (repeated totals add nothing).
// OpenAI semantics: cached input is part of input_tokens; reasoning is part of output.
func readCodexFile(path string, since time.Time, data *Data) error {
	var session, cwd, model, effort string
	var previous codexTokens
	return eachLine(path, func(line []byte) {
		var record codexLine
		if err := json.Unmarshal(line, &record); err != nil {
			data.Skipped++
			return
		}
		var payload codexPayload
		if json.Unmarshal(record.Payload, &payload) != nil {
			return
		}
		switch {
		case record.Type == "session_meta":
			session = payload.SessionID
			if session == "" {
				session = payload.ID
			}
			cwd = payload.Cwd
		case record.Type == "turn_context":
			if payload.Model != "" {
				model = payload.Model
			}
			effort = payload.Effort
			if payload.Cwd != "" {
				cwd = payload.Cwd
			}
		case payload.Type == "token_count":
			if payload.RateLimits != nil && payload.RateLimits.Primary != nil {
				primary := payload.RateLimits.Primary
				data.Quotas = append(data.Quotas, Quota{
					Agent: "codex", Time: record.Timestamp, UsedPercent: primary.UsedPercent,
					WindowMinutes: primary.WindowMinutes, ResetsAt: time.Unix(primary.ResetsAt, 0),
					Plan: payload.RateLimits.PlanType,
				})
			}
			if payload.Info == nil {
				return
			}
			total := payload.Info.Total
			delta := codexTokens{
				InputTokens:           total.InputTokens - previous.InputTokens,
				CachedInputTokens:     total.CachedInputTokens - previous.CachedInputTokens,
				CacheWriteInputTokens: total.CacheWriteInputTokens - previous.CacheWriteInputTokens,
				OutputTokens:          total.OutputTokens - previous.OutputTokens,
				ReasoningOutputTokens: total.ReasoningOutputTokens - previous.ReasoningOutputTokens,
			}
			previous = total
			if delta.InputTokens <= 0 && delta.OutputTokens <= 0 {
				return
			}
			if record.Timestamp.Before(since) {
				return
			}
			uncached := delta.InputTokens - delta.CachedInputTokens - delta.CacheWriteInputTokens
			if uncached < 0 {
				uncached = 0
			}
			data.Usages = append(data.Usages, Usage{
				Agent: "codex", Session: session, Project: cwd, Model: model, Effort: effort,
				Time: record.Timestamp, Input: uncached, CacheWrite5m: delta.CacheWriteInputTokens,
				CacheRead: delta.CachedInputTokens, Output: delta.OutputTokens, Thinking: delta.ReasoningOutputTokens,
			})
		}
	})
}
