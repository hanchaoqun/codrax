package tool

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool/width"
)

func TestHMC428HeavyGuardHintMatchesPublicRetry(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/real_traces/donghu.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	// Drive the public large-trace guard on the unmodified fixture.
	oldThreshold := traceQueryWindowedIndexMinBytes
	traceQueryWindowedIndexMinBytes = 1
	t.Cleanup(func() { traceQueryWindowedIndexMinBytes = oldThreshold })
	t.Cleanup(width.Reset)
	for _, tc := range []struct {
		name                       string
		configured, explicit, want int
	}{
		{"default", 0, 0, 40},
		{"configured", 60, 0, 60},
		{"explicit", 60, 7, 7},
		{"restored", 0, 0, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SetWidthGovernor(width.Overrides{TraceQueryEventSearchLimit: tc.configured})
			ctx, _, _ := hmc17NamedPathContext(t)
			params := map[string]any{"source": "path", "path": path, "view": "scheduler_latency_stats"}
			if tc.explicit > 0 {
				params["limit"] = tc.explicit
			}
			guard := hmc17NamedQuery(t, ctx, params)
			hint := guard.Refinement
			if !guard.Success || hint == nil || hint.ReasonCode != "trace_query_heavy_view_requires_scope" ||
				hint.PreferredNextTool != "trace_query" || !sameStringSliceForTest(hint.RequiredFields, []string{"pattern"}) {
				t.Fatalf("expected a guard requiring a pattern, got %+v: %s", hint, guard.Summary)
			}
			next := hint.PreferredParams
			if next["view"] != "event_search" || next["event_types"] != "trace_mark" || next["limit"] != strconv.Itoa(tc.want) {
				t.Fatalf("wrong suggested search: %+v", next)
			}
			want := fmt.Sprintf(`trace_query(view="event_search", pattern="<frame id / jank id / exact timestamp / span label>", event_types=["trace_mark"], limit=%d)`, tc.want)
			if !strings.Contains(guard.Summary, want) {
				t.Errorf("expected %s in guard:\n%s", want, guard.Summary)
			}
			// Replay the actual recommendation, supplying only the missing literal.
			retry := map[string]any{"pattern": "HWC display getLayer"}
			for k, v := range next {
				retry[k] = v
			}
			result := hmc17NamedPayload(t, hmc17NamedQuery(t, ctx, retry))
			c := result.EventSearchCoverage
			if c == nil || !c.ScopeComplete || !c.EnumerationComplete || c.MatchedTotal != 73 ||
				c.Emitted != tc.want || len(result.Events) != tc.want {
				t.Fatalf("want %d of 73 markers, got %d, coverage=%+v", tc.want, len(result.Events), c)
			}
		})
	}
}
