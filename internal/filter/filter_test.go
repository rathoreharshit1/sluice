package filter

import (
	"fmt"
	"strings"
	"testing"
)

func lines(parts ...string) string { return strings.Join(parts, "\n") }

func repeat(format string, count int) []string {
	out := make([]string, count)
	for index := range out {
		out[index] = fmt.Sprintf(format, index)
	}
	return out
}

func TestApply_SmallOutputUntouched(t *testing.T) {
	result := Apply("ls", "a\nb\nc", Options{})
	if result.Changed || result.Text != "a\nb\nc" {
		t.Fatalf("%+v", result)
	}
}

func TestApply_GoTestKeepsFailuresAndSummary(t *testing.T) {
	var parts []string
	for index := 0; index < 120; index++ {
		parts = append(parts, fmt.Sprintf("=== RUN   TestCase%d", index), fmt.Sprintf("--- PASS: TestCase%d (0.00s)", index))
	}
	parts = append(parts,
		"=== RUN   TestBroken",
		"    broken_test.go:42: expected 3, got 4",
		"--- FAIL: TestBroken (0.01s)",
		"FAIL",
		"FAIL\tgithub.com/acme/app\t0.512s",
	)
	result := Apply("go test -v ./...", lines(parts...), Options{})
	if !result.Changed {
		t.Fatalf("expected a change: %s", result.Reason)
	}
	for _, must := range []string{"broken_test.go:42: expected 3, got 4", "--- FAIL: TestBroken (0.01s)", "FAIL\tgithub.com/acme/app\t0.512s"} {
		if !strings.Contains(result.Text, must) {
			t.Errorf("lost %q", must)
		}
	}
	if strings.Contains(result.Text, "=== RUN") {
		t.Error("=== RUN noise kept")
	}
	if !strings.Contains(result.Text, "passing test lines collapsed") {
		t.Error("passes not collapsed")
	}
	if result.LinesOut > 20 {
		t.Errorf("still %d lines", result.LinesOut)
	}
}

func TestApply_ProgressBarsAndDuplicates(t *testing.T) {
	var parts []string
	for index := 0; index < 80; index++ {
		parts = append(parts, fmt.Sprintf("\x1b[32mDownloading %d%%\x1b[0m\rDownloading %d%%", index, index+1))
	}
	parts = append(parts, repeat("Compiling module", 1)...)
	for index := 0; index < 30; index++ {
		parts = append(parts, "Resolving dependencies...")
	}
	parts = append(parts, "warning: package foo is deprecated", "Done in 4.2s")
	result := Apply("npm install", lines(parts...), Options{})
	if !result.Changed {
		t.Fatalf("expected a change: %s", result.Reason)
	}
	if strings.Contains(result.Text, "\x1b[") {
		t.Error("ANSI codes kept")
	}
	if !strings.Contains(result.Text, "Resolving dependencies... [x30]") {
		t.Errorf("duplicates not folded:\n%s", result.Text)
	}
	if !strings.Contains(result.Text, "warning: package foo is deprecated") || !strings.Contains(result.Text, "Done in 4.2s") {
		t.Error("lost important tail lines")
	}
}

func TestApply_LongLogKeepsErrorsInTheMiddle(t *testing.T) {
	parts := repeat("info: processed record batch-%d-of-many with a long description of work", 400)
	for index := range parts {
		parts[index] = strings.Repeat("x", index%7) + parts[index] // make lines differ in shape
	}
	parts[200] = "ERROR: database connection lost at worker.go:88"
	result := Apply("./run-job.sh", lines(parts...), Options{})
	if !result.Changed {
		t.Fatalf("expected a change: %s", result.Reason)
	}
	if !strings.Contains(result.Text, "ERROR: database connection lost at worker.go:88") {
		t.Error("middle error lost")
	}
	if !strings.Contains(result.Text, "lines omitted") && !strings.Contains(result.Text, "similar lines omitted") {
		t.Error("nothing omitted")
	}
}

func TestApply_DiffsAndFileViewsUntouched(t *testing.T) {
	big := lines(repeat("line %d", 300)...)
	if result := Apply("cat big.log", big, Options{}); result.Changed || result.Reason != "file or diff view" {
		t.Errorf("cat: %+v", result.Reason)
	}
	diff := "diff --git a/x b/x\n@@ -1,3 +1,3 @@\n" + big
	if result := Apply("some-tool", diff, Options{}); result.Changed {
		t.Error("diff was filtered")
	}
}

func TestApply_CRLFPreservedOnKeptLines(t *testing.T) {
	parts := repeat("Step %d complete\r", 200)
	result := Apply("build.cmd", lines(parts...), Options{})
	if !result.Changed {
		t.Fatalf("expected a change: %s", result.Reason)
	}
	if !strings.Contains(result.Text, "Step 0 complete\r") {
		t.Errorf("CRLF ending dropped: %q", result.Text[:40])
	}
}

func TestVerify_FailsWhenCriticalLineMissing(t *testing.T) {
	raw := []string{"ok", "Error: boom"}
	if verify(raw, "ok") {
		t.Fatal("verifier accepted output without the error line")
	}
	if !verify(raw, "ok\nError: boom [x2]") {
		t.Fatal("verifier rejected a folded duplicate")
	}
}
