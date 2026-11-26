package audit

import (
	"bytes"
	"encoding/json"
	"time"
)

// claudeLine holds only the fields the audit needs from a Claude Code transcript line.
type claudeLine struct {
	Type        string          `json:"type"`
	Timestamp   time.Time       `json:"timestamp"`
	SessionID   string          `json:"sessionId"`
	Cwd         string          `json:"cwd"`
	IsSidechain bool            `json:"isSidechain"`
	RequestID   string          `json:"requestId"`
	Effort      json.RawMessage `json:"effort"`
	Message     struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			InputTokens              int64 `json:"input_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			OutputTokensDetails      struct {
				ThinkingTokens int64 `json:"thinking_tokens"`
			} `json:"output_tokens_details"`
			CacheCreation struct {
				Ephemeral5m int64 `json:"ephemeral_5m_input_tokens"`
				Ephemeral1h int64 `json:"ephemeral_1h_input_tokens"`
			} `json:"cache_creation"`
			Speed string `json:"speed"`
		} `json:"usage"`
	} `json:"message"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

// claudeReader dedupes across files: one API response is logged once per content block,
// and the last record for a message carries the final usage.
type claudeReader struct {
	since    time.Time
	byKey    map[string]Usage
	order    []string
	toolName map[string]string
}

func newClaudeReader(since time.Time) *claudeReader {
	return &claudeReader{since: since, byKey: map[string]Usage{}, toolName: map[string]string{}}
}

var (
	markerUsage      = []byte(`"usage"`)
	markerToolResult = []byte(`"tool_result"`)
)

func (reader *claudeReader) readFile(path string, data *Data) error {
	return eachLine(path, func(line []byte) {
		hasUsage := bytes.Contains(line, markerUsage)
		hasToolResult := bytes.Contains(line, markerToolResult)
		if !hasUsage && !hasToolResult {
			return // cheap pre-filter: most lines are neither
		}
		var record claudeLine
		if err := json.Unmarshal(line, &record); err != nil {
			data.Skipped++
			return
		}
		switch record.Type {
		case "assistant":
			reader.assistant(record)
		case "user":
			if hasToolResult && !record.Timestamp.Before(reader.since) {
				reader.toolResults(record, data)
			}
		}
	})
}

func (reader *claudeReader) assistant(record claudeLine) {
	// Remember tool names so results (which only carry an id) can be attributed.
	var blocks []contentBlock
	if json.Unmarshal(record.Message.Content, &blocks) == nil {
		for _, block := range blocks {
			if block.Type == "tool_use" && block.ID != "" {
				reader.toolName[block.ID] = block.Name
			}
		}
	}
	usage := record.Message.Usage
	if usage == nil || record.Message.ID == "" || record.Timestamp.Before(reader.since) {
		return
	}
	if record.Message.Model == "<synthetic>" {
		return
	}
	write5m, write1h := usage.CacheCreation.Ephemeral5m, usage.CacheCreation.Ephemeral1h
	if write5m+write1h == 0 {
		write5m = usage.CacheCreationInputTokens
	}
	key := record.Message.ID + "|" + record.RequestID
	if _, seen := reader.byKey[key]; !seen {
		reader.order = append(reader.order, key)
	}
	reader.byKey[key] = Usage{
		Agent:        "claude",
		Session:      record.SessionID,
		Project:      record.Cwd,
		Model:        record.Message.Model,
		Effort:       effortString(record.Effort),
		Time:         record.Timestamp,
		Subagent:     record.IsSidechain,
		Fast:         usage.Speed == "fast",
		Input:        usage.InputTokens,
		CacheWrite5m: write5m,
		CacheWrite1h: write1h,
		CacheRead:    usage.CacheReadInputTokens,
		Output:       usage.OutputTokens,
		Thinking:     usage.OutputTokensDetails.ThinkingTokens,
	}
}

// effortString accepts the effort field as a plain string or an object with a level.
func effortString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var object struct {
		Level string `json:"level"`
	}
	if json.Unmarshal(raw, &object) == nil {
		return object.Level
	}
	return ""
}

func (reader *claudeReader) toolResults(record claudeLine, data *Data) {
	var blocks []contentBlock
	if json.Unmarshal(record.Message.Content, &blocks) != nil {
		return
	}
	for _, block := range blocks {
		if block.Type != "tool_result" {
			continue
		}
		name := reader.toolName[block.ToolUseID]
		if name == "" {
			name = "unknown"
		}
		data.Tools = append(data.Tools, ToolOutput{Agent: "claude", Tool: name, Time: record.Timestamp, Bytes: resultBytes(block.Content)})
	}
}

// resultBytes measures text in a tool result (a string or a list of text blocks).
func resultBytes(raw json.RawMessage) int64 {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return int64(len(text))
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var total int64
		for _, part := range parts {
			total += int64(len(part.Text))
		}
		return total
	}
	return int64(len(raw))
}

func (reader *claudeReader) finish(data *Data) {
	for _, key := range reader.order {
		data.Usages = append(data.Usages, reader.byKey[key])
	}
}
