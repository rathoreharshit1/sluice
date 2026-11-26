package config

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Edit sets one frontmatter key (for example "model.default"). Value is a string, bool, int or []string.
type Edit struct {
	Key   string
	Value any
}

// Choices lists the allowed values for each enumerated setting, keyed by its dotted name.
func Choices() map[string][]string {
	return map[string][]string{
		"profile":            profiles,
		"agents":             agentNames,
		"model.default":      tiers,
		"model.allow":        tiers,
		"model.effort":       defaultEfforts,
		"model.max_effort":   efforts,
		"model.subagents":    tiers,
		"model.switch_guard": switchGuards,
		"output.voice":       voices,
		"prompt.spec":        specModes,
		"rules.auto_update":  ruleUpdates,
		"budget.report":      reportKinds,
	}
}

// SplitFile separates a SLUICE.md into its frontmatter (without the --- fences) and raw body.
// Line endings are normalized to \n.
func SplitFile(data []byte) (front, body string) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimPrefix(text, byteOrderMark)
	if !strings.HasPrefix(text, "---\n") {
		return "", text
	}
	rest := text[len("---"):]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", text
	}
	front = strings.TrimPrefix(rest[:end+1], "\n")
	after := rest[end+len("\n---"):]
	if i := strings.IndexByte(after, '\n'); i >= 0 {
		after = after[i+1:]
	} else {
		after = ""
	}
	return front, after
}

// byteOrderMark is the UTF-8 BOM that some Windows editors prepend.
const byteOrderMark = "ï»¿"

var simpleValue = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// ApplyEdits rewrites frontmatter keys in place, keeping comments and untouched lines, and
// optionally replaces the whole body. The result is not validated; callers should Parse it.
func ApplyEdits(data []byte, edits []Edit, body *string) ([]byte, error) {
	crlf := strings.Contains(string(data), "\r\n")
	bom := strings.HasPrefix(string(data), byteOrderMark)
	front, oldBody := SplitFile(data)
	if body == nil {
		body = &oldBody
	}

	var lines []string
	if strings.TrimSpace(front) != "" {
		lines = strings.Split(strings.TrimSuffix(front, "\n"), "\n")
	}
	for _, edit := range edits {
		value, err := formatValue(edit.Value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", edit.Key, err)
		}
		lines, err = setKey(lines, edit.Key, value)
		if err != nil {
			return nil, err
		}
	}

	var out strings.Builder
	out.WriteString("---\n")
	for _, line := range lines {
		out.WriteString(line + "\n")
	}
	out.WriteString("---\n")
	out.WriteString(*body)
	if *body != "" && !strings.HasSuffix(*body, "\n") {
		out.WriteString("\n")
	}
	text := out.String()
	if crlf {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	if bom {
		text = byteOrderMark + text
	}
	return []byte(text), nil
}

func formatValue(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		if !simpleValue.MatchString(typed) {
			return "", fmt.Errorf("invalid value %q", typed)
		}
		return typed, nil
	case bool:
		return strconv.FormatBool(typed), nil
	case int:
		return strconv.Itoa(typed), nil
	case []string:
		for _, item := range typed {
			if !simpleValue.MatchString(item) {
				return "", fmt.Errorf("invalid value %q", item)
			}
		}
		return "[" + strings.Join(typed, ", ") + "]", nil
	}
	return "", fmt.Errorf("unsupported value type %T", value)
}

func setKey(lines []string, key, value string) ([]string, error) {
	parts := strings.Split(key, ".")
	if len(parts) < 1 || len(parts) > 2 || slices.Contains(parts, "") {
		return nil, fmt.Errorf("invalid key %q", key)
	}
	leaf := parts[len(parts)-1]
	leafLine := regexp.MustCompile(`^(\s*)` + regexp.QuoteMeta(leaf) + `:\s*(.*?)(\s+#.*)?$`)

	start, end := 0, len(lines) // search range for the leaf line
	if len(parts) == 2 {
		section := regexp.MustCompile(`^` + regexp.QuoteMeta(parts[0]) + `:\s*(#.*)?$`)
		sectionAt := -1
		for index, line := range lines {
			if section.MatchString(line) {
				sectionAt = index
				break
			}
		}
		if sectionAt < 0 {
			return append(lines, parts[0]+":", "  "+leaf+": "+value), nil
		}
		start, end = sectionAt+1, sectionAt+1
		for end < len(lines) && (lines[end] == "" || lines[end][0] == ' ' || lines[end][0] == '\t' || lines[end][0] == '#') {
			end++
		}
	}

	last := start - 1 // last non-blank line inside the section, for inserting a new key
	for index := start; index < end; index++ {
		line := lines[index]
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			last = index
		}
		if len(parts) == 1 && (line == "" || line[0] == ' ' || line[0] == '\t') {
			continue
		}
		match := leafLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		replacement := match[1] + leaf + ": " + value + match[3]
		next := index + 1
		if strings.TrimSpace(match[2]) == "" { // block list: drop its "- item" lines
			for next < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[next]), "- ") {
				next++
			}
		}
		result := slices.Clone(lines[:index])
		result = append(result, replacement)
		return append(result, lines[next:]...), nil
	}

	indent := ""
	if len(parts) == 2 {
		indent = "  "
	}
	insertAt := last + 1
	if len(parts) == 1 {
		insertAt = len(lines)
	}
	result := slices.Clone(lines[:insertAt])
	result = append(result, indent+leaf+": "+value)
	return append(result, lines[insertAt:]...), nil
}
