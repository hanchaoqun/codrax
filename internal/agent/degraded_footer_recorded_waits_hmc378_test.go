package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
)

// The footer of a degraded delivery lists the deterministic sections the
// system rendered on the recovered draft. The table of recorded waits is
// listed under its own name: it is never called the optimization table and it
// never falls back to the generic section word.
func TestHMC378DegradedFooterNamesTheTableOfRecordedWaits(t *testing.T) {
	// The footer is keyed by the token the degraded export reports.
	if tool.DegradedSectionRecordedWaits != "recorded_waits" {
		t.Fatalf("the degraded export reports the table of recorded waits as %q", tool.DegradedSectionRecordedWaits)
	}
	for _, c := range []struct {
		label, lang     string
		tokens          []string
		present, absent []string
	}{
		{"zh, both tables", "zh", []string{"semantic_optimization", "recorded_waits"},
			[]string{"核查：确定性优化点、已记录的等待。"}, []string{"确定性板块", "recorded"}},
		{"zh, only recorded waits", "zh", []string{"recorded_waits"},
			[]string{"核查：已记录的等待。"}, []string{"确定性板块", "确定性优化点"}},
		{"en, both tables", "en", []string{"semantic_optimization", "recorded_waits"},
			[]string{"recovered draft: deterministic optimization points, recorded waits. "}, []string{"deterministic section"}},
		{"en, only recorded waits", "en", []string{"recorded_waits"},
			[]string{"recovered draft: recorded waits. "}, []string{"deterministic section", "optimization"}},
	} {
		got := degradedDeterministicSectionsCaveat(c.lang, c.tokens)
		for _, want := range c.present {
			if !strings.Contains(got, want) {
				t.Errorf("%s: footer lacks %q:\n%s", c.label, want, got)
			}
		}
		for _, bad := range c.absent {
			if strings.Contains(got, bad) {
				t.Errorf("%s: footer carries %q:\n%s", c.label, bad, got)
			}
		}
	}
}
