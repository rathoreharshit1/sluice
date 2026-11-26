package config

import (
	"slices"
	"strings"
	"testing"
)

const editSample = `---
# keep this comment
profile: safe            # how aggressive
agents: [claude, codex, cursor]

model:
  default: standard      # starting model
  allow: [fast, standard, deep]
  effort: high

input:
  filter: true
---

# Project rules
- old rule
`

func TestApplyEditsKeepsCommentsAndParses(t *testing.T) {
	rules := "# Project rules\n- new rule\n"
	out, err := ApplyEdits([]byte(editSample), []Edit{
		{"profile", "max"},
		{"model.default", "fast"},
		{"model.allow", []string{"fast", "standard"}},
		{"input.filter", false},
		{"output.voice", "tight"},
		{"input.code_map", false},
	}, &rules)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{"# keep this comment", "profile: max            # how aggressive", "default: fast      # starting model",
		"allow: [fast, standard]", "output:\n  voice: tight", "  code_map: false", "- new rule"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "old rule") {
		t.Errorf("old body kept:\n%s", text)
	}
	raw, err := Parse(out, "x")
	if err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, text)
	}
	if *raw.Profile != "max" || *raw.Model.Default != "fast" || *raw.Input.Filter || *raw.Input.CodeMap || *raw.Output.Voice != "tight" {
		t.Errorf("wrong parsed values: %+v", raw)
	}
	if !slices.Equal(raw.Model.Allow, []string{"fast", "standard"}) {
		t.Errorf("allow = %v", raw.Model.Allow)
	}
}

func TestApplyEditsBlockListAndCRLF(t *testing.T) {
	sample := "---\r\nagents:\r\n  - claude\r\n  - codex\r\nprofile: safe\r\n---\r\nbody\r\n"
	out, err := ApplyEdits([]byte(sample), []Edit{{"agents", []string{"claude"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "agents: [claude]\r\nprofile: safe\r\n") || !strings.HasSuffix(string(out), "body\r\n") {
		t.Errorf("unexpected output %q", out)
	}
	if _, err := Parse(out, "x"); err != nil {
		t.Fatal(err)
	}
}

func TestApplyEditsRejectsUnsafeValues(t *testing.T) {
	for _, bad := range []any{"a\nb: c", "x # y", []string{"ok", "bad value"}} {
		if _, err := ApplyEdits([]byte(editSample), []Edit{{"profile", bad}}, nil); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if _, err := ApplyEdits([]byte(editSample), []Edit{{"a.b.c", "x"}}, nil); err == nil {
		t.Error("accepted three-part key")
	}
}

func TestApplyEditsNoFrontmatter(t *testing.T) {
	out, err := ApplyEdits([]byte("just rules\n"), []Edit{{"profile", "safe"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Parse(out, "x")
	if err != nil || *raw.Profile != "safe" || raw.Body != "just rules" {
		t.Errorf("got %+v err %v from %q", raw, err, out)
	}
}
