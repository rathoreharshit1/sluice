package main

import (
	"testing"

	"sluice/internal/audit"
)

func TestModelShares(t *testing.T) {
	got := modelShares([]audit.Line{
		{Label: "claude-opus-5-5", USD: 98}, {Label: "claude-sonnet-5-5", USD: 1.5},
		{Label: "gpt-5.6", USD: 0.5}, {Label: "claude-haiku-5-5", USD: 0},
	})
	if got != "opus 98%, sonnet 2%" {
		t.Errorf("got %q", got)
	}
	if modelShares(nil) != "" {
		t.Error("empty input should give no shares")
	}
}
