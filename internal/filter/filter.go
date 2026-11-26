// Package filter shrinks noisy command output before an AI agent reads it, without losing
// anything that matters. It is deliberately conservative:
//
//   - small outputs, diffs and file views pass through untouched;
//   - error, failure, warning, stack-trace, file:line and summary lines are never removed;
//   - a verifier checks that every such line survived, and returns the raw text if not;
//   - if the saving is small, the raw text is returned.
package filter

import (
	"fmt"
	"regexp"
	"strings"
)

// Options tune the filter. Zero values use the defaults.
type Options struct {
	MinLines  int // outputs shorter than this (and MinBytes) are never filtered
	MinBytes  int
	MaxLines  int // after collapsing, longer outputs keep head, tail and critical lines
	HeadLines int
	TailLines int
}

func (options Options) withDefaults() Options {
	if options.MinLines == 0 {
		options.MinLines = 60
	}
	if options.MinBytes == 0 {
		options.MinBytes = 6000
	}
	if options.MaxLines == 0 {
		options.MaxLines = 150
	}
	if options.HeadLines == 0 {
		options.HeadLines = 40
	}
	if options.TailLines == 0 {
		options.TailLines = 60
	}
	return options
}

// Result is the filtered text and what happened.
type Result struct {
	Text      string
	Changed   bool
	LinesIn   int
	LinesOut  int
	Reason    string // why the text was left alone, when Changed is false
	Truncated bool   // middle lines were dropped (not just collapsed)
}

var (
	ansiPattern      = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(\x07|\x1b\\\\)")
	digitsPattern    = regexp.MustCompile(`0x[0-9a-fA-F]+|[0-9a-fA-F]{7,}|\d+`)
	noisePattern     = regexp.MustCompile(`^\s*=== (RUN|PAUSE|CONT|NAME)\s`)
	passPattern      = regexp.MustCompile(`^\s*(--- PASS: |PASS: |✓|✔|√)|\sPASSED(\s|$)`)
	diffPattern      = regexp.MustCompile(`(?m)^(diff --git |@@ -\d+(,\d+)? \+\d+(,\d+)? @@)`)
	viewCommand      = regexp.MustCompile(`^\s*(cat|type|head|tail|sed|awk|less|more|bat|jq|yq|nl|xxd|od|Get-Content|gc|git\s+(diff|show|blame|cat-file)|diff|cmp)\b`)
	criticalPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(error|errors|err|fail|fails|failed|failure|failures|failing|fatal|panic|panicked|exception|traceback|assert|assertion|expected|actual|warning|warnings|warn|denied|refused|cannot|can't|unable|undefined|segmentation|timeout|timed out|abort|aborted|killed|deprecated|conflict|rejected|invalid|missing|not found|no such)\b`),
		regexp.MustCompile(`^\s*(FAIL|not ok|E\s|F\s|×|✗|✘|!)`),
		regexp.MustCompile(`^\s+at\s+\S`),                  // JS/Java/C# stack frames
		regexp.MustCompile(`File ".*", line \d+`),          // Python tracebacks
		regexp.MustCompile(`\S+\.[A-Za-z0-9]+:\d+(:\d+)?`), // file:line(:col)
		regexp.MustCompile(`(?i)\b\d+\s+(passed|failed|skipped|errors?|warnings?|tests?|suites?|xfailed|xpassed)\b`),
		regexp.MustCompile(`(?i)^\s*(tests?|test suites|ran \d+|ok\s+\S+|summary|total|exit (code|status))\b`),
	}
)

// IsCritical reports whether a line must survive filtering.
func IsCritical(line string) bool {
	for _, pattern := range criticalPatterns {
		if pattern.MatchString(line) {
			return true
		}
	}
	return false
}

// Apply filters the output of command.
func Apply(command, text string, options Options) Result {
	options = options.withDefaults()
	rawLines := strings.Split(text, "\n")
	result := Result{Text: text, LinesIn: len(rawLines), LinesOut: len(rawLines)}

	switch {
	case len(rawLines) < options.MinLines && len(text) < options.MinBytes:
		result.Reason = "small"
		return result
	case viewCommand.MatchString(command):
		result.Reason = "file or diff view"
		return result
	case diffPattern.MatchString(text):
		result.Reason = "diff"
		return result
	}

	lines := normalize(rawLines)
	lines = dropNoise(lines)
	lines = collapsePasses(lines)
	lines = collapseDuplicates(lines)
	lines = collapseSimilar(lines)
	truncated := false
	if len(lines) > options.MaxLines {
		lines = keepEnds(lines, options)
		truncated = true
	}

	out := strings.Join(lines, "\n")
	if !verify(rawLines, out) {
		result.Reason = "verifier: an important line would be lost"
		return result
	}
	if float64(len(out)) > 0.8*float64(len(text)) {
		result.Reason = "saving too small"
		return result
	}
	return Result{Text: out, Changed: true, LinesIn: len(rawLines), LinesOut: len(lines), Truncated: truncated}
}

// normalize strips ANSI codes and keeps only the final state of carriage-return progress lines.
// A trailing \r (CRLF) is preserved so line endings are not silently changed.
func normalize(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = ansiPattern.ReplaceAllString(line, "")
		ending := ""
		if strings.HasSuffix(line, "\r") {
			ending, line = "\r", strings.TrimSuffix(line, "\r")
		}
		if index := strings.LastIndex(line, "\r"); index >= 0 {
			line = line[index+1:]
		}
		out = append(out, line+ending)
	}
	return out
}

func dropNoise(lines []string) []string {
	out := lines[:0:0]
	blank := false
	for _, line := range lines {
		if noisePattern.MatchString(line) {
			continue
		}
		isBlank := strings.TrimSpace(line) == ""
		if isBlank && blank {
			continue
		}
		blank = isBlank
		out = append(out, line)
	}
	return out
}

// collapsePasses replaces runs of 3+ passing-test lines with a count.
func collapsePasses(lines []string) []string {
	var out []string
	for index := 0; index < len(lines); {
		end := index
		for end < len(lines) && passPattern.MatchString(lines[end]) && !IsCritical(lines[end]) {
			end++
		}
		if end-index >= 3 {
			out = append(out, fmt.Sprintf("[sluice: %d passing test lines collapsed]", end-index))
			index = end
			continue
		}
		if end == index {
			end = index + 1
		}
		out = append(out, lines[index:end]...)
		index = end
	}
	return out
}

// collapseDuplicates folds consecutive identical lines into one with a count.
func collapseDuplicates(lines []string) []string {
	var out []string
	for index := 0; index < len(lines); {
		end := index + 1
		for end < len(lines) && lines[end] == lines[index] {
			end++
		}
		if count := end - index; count > 1 && strings.TrimSpace(lines[index]) != "" {
			out = append(out, fmt.Sprintf("%s [x%d]", strings.TrimRight(lines[index], "\r"), count))
		} else {
			out = append(out, lines[index:end]...)
		}
		index = end
	}
	return out
}

// collapseSimilar shortens runs of 5+ lines that differ only in numbers or hashes
// (download progress, timestamps, ids). Critical lines are never folded.
func collapseSimilar(lines []string) []string {
	shape := func(line string) string { return digitsPattern.ReplaceAllString(line, "#") }
	var out []string
	for index := 0; index < len(lines); {
		if IsCritical(lines[index]) || strings.TrimSpace(lines[index]) == "" {
			out = append(out, lines[index])
			index++
			continue
		}
		key := shape(lines[index])
		end := index + 1
		for end < len(lines) && !IsCritical(lines[end]) && shape(lines[end]) == key {
			end++
		}
		if count := end - index; count >= 5 {
			out = append(out, lines[index], lines[index+1],
				fmt.Sprintf("[sluice: %d similar lines omitted]", count-3), lines[end-1])
		} else {
			out = append(out, lines[index:end]...)
		}
		index = end
	}
	return out
}

// keepEnds keeps the head, the tail, and every critical line in between with 2 lines of context.
func keepEnds(lines []string, options Options) []string {
	keep := make([]bool, len(lines))
	for index := range lines {
		if index < options.HeadLines || index >= len(lines)-options.TailLines {
			keep[index] = true
		}
		if IsCritical(lines[index]) {
			for offset := -2; offset <= 2; offset++ {
				if near := index + offset; near >= 0 && near < len(lines) {
					keep[near] = true
				}
			}
		}
	}
	var out []string
	omitted := 0
	for index, line := range lines {
		if keep[index] {
			if omitted > 0 {
				out = append(out, fmt.Sprintf("[sluice: %d lines omitted]", omitted))
				omitted = 0
			}
			out = append(out, line)
		} else {
			omitted++
		}
	}
	if omitted > 0 {
		out = append(out, fmt.Sprintf("[sluice: %d lines omitted]", omitted))
	}
	return out
}

// verify checks that every critical line of the raw output still appears in the result.
func verify(rawLines []string, out string) bool {
	for _, line := range normalize(rawLines) {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || !IsCritical(line) {
			continue
		}
		if !strings.Contains(out, line) {
			return false
		}
	}
	return true
}
