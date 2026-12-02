package mihomo

import (
	"fmt"
	"strings"
	"testing"
)

// coreLog builds a log of n level=info lines, as the core writes on its way to
// a rejection.
func coreLog(n int) string {
	var log strings.Builder
	for i := range n {
		fmt.Fprintf(&log, "time=2025-01-01T00:00:00Z level=info msg=\"loading provider %d\" url=https://provider.example.com/sub?token=SECRET%d\n", i, i)
	}
	return log.String()
}

func TestRedactTestOutputPrefersTheErrorLine(t *testing.T) {
	log := coreLog(200) +
		"time=2025-01-01T00:00:00Z level=warn msg=\"rule provider expired\"\n" +
		"time=2025-01-01T00:00:00Z level=error msg=\"parse config: proxy 0: invalid port\"\n"

	got := redactTestOutput([]byte(log))
	if !strings.Contains(got, "level=error") || !strings.Contains(got, "invalid port") {
		t.Fatalf("the summary does not carry the error line: %q", got)
	}
	if strings.Contains(got, "level=info") {
		t.Errorf("the summary carries the info log the core wrote on its way there: %q", got)
	}
	for _, secret := range []string{"SECRET", "token=", "/sub"} {
		if strings.Contains(got, secret) {
			t.Errorf("the summary leaks %q: %q", secret, got)
		}
	}
	if n := len([]rune(got)); n > maxValidationSummary {
		t.Errorf("the summary is %d runes, want at most %d", n, maxValidationSummary)
	}
}

func TestRedactTestOutputMasksTheErrorLine(t *testing.T) {
	got := redactTestOutput([]byte("level=info msg=\"start\"\n" +
		"level=error msg=\"fetch https://provider.example.com/sub?token=SECRET failed\"\n"))
	if strings.Contains(got, "SECRET") || strings.Contains(got, "/sub") {
		t.Fatalf("the summary leaks the provider's address: %q", got)
	}
	if !strings.Contains(got, "provider.example.com") || !strings.Contains(got, "failed") {
		t.Fatalf("masking lost the error's own words: %q", got)
	}
}

func TestRedactTestOutputKeepsTheLastErrorLines(t *testing.T) {
	var log strings.Builder
	for i := range 10 {
		fmt.Fprintf(&log, "level=error msg=\"provider %d failed\"\n", i)
	}
	got := redactTestOutput([]byte(log.String()))
	lines := strings.Split(got, "\n")
	if len(lines) != maxValidationErrorLines {
		t.Fatalf("the summary holds %d lines, want %d: %q", len(lines), maxValidationErrorLines, got)
	}
	for _, want := range []string{"provider 7 failed", "provider 8 failed", "provider 9 failed"} {
		if !strings.Contains(got, want) {
			t.Errorf("the summary is missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, "provider 6 failed") {
		t.Errorf("the summary holds an error line older than the last %d: %q", maxValidationErrorLines, got)
	}
}

func TestRedactTestOutputFallsBackToTheTail(t *testing.T) {
	var log strings.Builder
	for i := range 50 {
		fmt.Fprintf(&log, "level=info msg=\"line %d\"\n", i)
	}
	got := redactTestOutput([]byte(log.String()))
	if !strings.Contains(got, "line 49") {
		t.Fatalf("the summary lost the last line of a log without an error line: %q", got)
	}
	if n := len(strings.Split(got, "\n")); n > maxValidationTailLines {
		t.Errorf("the summary holds %d lines, want at most %d: %q", n, maxValidationTailLines, got)
	}
}

func TestRedactTestOutputWithoutOutput(t *testing.T) {
	for _, output := range [][]byte{nil, {}, []byte(" \n\t\n")} {
		if got := redactTestOutput(output); got != "(no output)" {
			t.Errorf("redactTestOutput(%q) = %q, want %q", output, got, "(no output)")
		}
	}
}

func TestRedactTestOutputBoundsALongErrorLine(t *testing.T) {
	got := redactTestOutput([]byte("level=error msg=\"" + strings.Repeat("x", 4*maxValidationSummary) + "\"\n"))
	if n := len([]rune(got)); n > maxValidationSummary {
		t.Fatalf("the summary is %d runes, want at most %d", n, maxValidationSummary)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("a cut summary does not say it was cut: %q", got[max(0, len(got)-8):])
	}
}
