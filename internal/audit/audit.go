// Package audit reads local agent logs (Claude Code, Codex) and explains where tokens and
// money went. It is offline: nothing leaves the machine, and only counts are kept.
package audit

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Usage is one billed model request.
type Usage struct {
	Agent    string // "claude" or "codex"
	Session  string
	Project  string // working directory
	Model    string
	Effort   string
	Time     time.Time
	Subagent bool
	Fast     bool

	Input        int64 // uncached input
	CacheWrite5m int64
	CacheWrite1h int64
	CacheRead    int64
	Output       int64 // includes thinking/reasoning
	Thinking     int64 // subset of Output
}

// CacheWrite is all cache-write tokens.
func (usage Usage) CacheWrite() int64 { return usage.CacheWrite5m + usage.CacheWrite1h }

// Context is the prompt size the model saw on this request.
func (usage Usage) Context() int64 { return usage.Input + usage.CacheWrite() + usage.CacheRead }

// ToolOutput is the size of tool results added to an agent's context.
type ToolOutput struct {
	Agent string
	Tool  string
	Time  time.Time
	Bytes int64
}

// Quota is a plan-limit snapshot reported by the agent.
type Quota struct {
	Agent         string
	Time          time.Time
	UsedPercent   float64
	WindowMinutes int
	ResetsAt      time.Time
	Plan          string
}

// Data is everything collected from the logs.
type Data struct {
	Usages  []Usage
	Tools   []ToolOutput
	Quotas  []Quota
	Files   int
	Skipped int // unreadable lines
}

// Options selects which logs to read.
type Options struct {
	ClaudeDir string // default ~/.claude (or CLAUDE_CONFIG_DIR)
	CodexDir  string // default ~/.codex (or CODEX_HOME)
	Since     time.Time
}

// DefaultOptions resolves log locations from the environment.
func DefaultOptions(since time.Time) Options {
	home, _ := os.UserHomeDir()
	claudeDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if claudeDir == "" {
		claudeDir = filepath.Join(home, ".claude")
	}
	codexDir := os.Getenv("CODEX_HOME")
	if codexDir == "" {
		codexDir = filepath.Join(home, ".codex")
	}
	return Options{ClaudeDir: claudeDir, CodexDir: codexDir, Since: since}
}

// Collect reads all supported logs. Missing log folders are not an error.
func Collect(options Options) (*Data, error) {
	data := &Data{}
	claude := newClaudeReader(options.Since)
	if err := walkJSONL(filepath.Join(options.ClaudeDir, "projects"), nil, func(path string) error {
		data.Files++
		return claude.readFile(path, data)
	}); err != nil {
		return nil, err
	}
	claude.finish(data)

	codexRoots := []string{filepath.Join(options.CodexDir, "sessions"), filepath.Join(options.CodexDir, "archived_sessions")}
	for _, root := range codexRoots {
		isRollout := func(name string) bool { return strings.HasPrefix(name, "rollout-") }
		if err := walkJSONL(root, isRollout, func(path string) error {
			data.Files++
			return readCodexFile(path, options.Since, data)
		}); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func walkJSONL(root string, accept func(name string) bool, visit func(path string) error) error {
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return nil // unreadable folder: skip, never fail the whole audit
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			return nil
		}
		if accept != nil && !accept(entry.Name()) {
			return nil
		}
		return visit(path)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// eachLine calls fn for every line; lines can be several MB, so no fixed buffer limit.
func eachLine(path string, fn func(line []byte)) error {
	file, err := os.Open(path)
	if err != nil {
		return nil // file vanished or is locked: skip it
	}
	defer file.Close()
	reader := bufio.NewReaderSize(file, 1<<20)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			fn(line)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return nil
		}
	}
}

// CacheBreak is a request that rebuilt most of the prompt cache instead of reading it.
type CacheBreak struct {
	Usage Usage
	Cause string
	Waste float64 // extra USD versus a cache hit
}

// Cache-break causes.
const (
	CauseModelSwitch = "model switch"
	CauseIdle        = "idle past cache lifetime"
	CauseOther       = "other (instructions/tools changed, compaction or /clear)"
)

// FindCacheBreaks scans each main-agent session in time order for cache rebuilds.
func FindCacheBreaks(usages []Usage, prices PriceTable) []CacheBreak {
	sessions := map[string][]Usage{}
	for _, usage := range usages {
		if usage.Agent == "claude" && !usage.Subagent {
			sessions[usage.Session] = append(sessions[usage.Session], usage)
		}
	}
	var breaks []CacheBreak
	for _, list := range sessions {
		sort.Slice(list, func(i, j int) bool { return list[i].Time.Before(list[j].Time) })
		for index := 1; index < len(list); index++ {
			previous, current := list[index-1], list[index]
			if current.CacheWrite() < 4000 || float64(current.CacheRead) >= 0.5*float64(previous.Context()) {
				continue
			}
			cause := CauseOther
			ttl := 5 * time.Minute
			if previous.CacheWrite1h > previous.CacheWrite5m {
				ttl = time.Hour
			}
			switch {
			case current.Model != previous.Model:
				cause = CauseModelSwitch
			case current.Time.Sub(previous.Time) > ttl:
				cause = CauseIdle
			}
			waste := 0.0
			if price, ok := prices.Lookup(current.Model); ok {
				writePrice := price.CacheWrite5m
				if current.CacheWrite1h > current.CacheWrite5m {
					writePrice = price.CacheWrite1h
				}
				waste = float64(current.CacheWrite()) * (writePrice - price.CacheRead) / 1e6
			}
			breaks = append(breaks, CacheBreak{Usage: current, Cause: cause, Waste: waste})
		}
	}
	sort.Slice(breaks, func(i, j int) bool { return breaks[i].Usage.Time.Before(breaks[j].Usage.Time) })
	return breaks
}
