package tool

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool/width"
)

func TestHMC424EventSearchLimitTeachingMatchesPublicQuery(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/real_traces/donghu.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	// The startup governor is process-wide; keep the transitions serial.
	t.Cleanup(width.Reset)
	for _, tc := range []struct {
		name                     string
		configured, explicit     int
		wantDefault, wantEmitted int
	}{
		{"default", 0, 0, 40, 40},
		{"configured", 60, 0, 60, 60},
		{"explicit", 60, 7, 60, 7},
		{"restored", 0, 0, 40, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SetWidthGovernor(width.Overrides{TraceQueryEventSearchLimit: tc.configured})
			var schema struct {
				Properties map[string]struct{ Description string }
			}
			if err := json.Unmarshal((&TraceQuery{}).Parameters(), &schema); err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf("event_search inline row cap; default %d. For view=window_sweep this is the hotspot top-K; default 8. PCAP previews: 1..64, default 32.", tc.wantDefault)
			if got := schema.Properties["limit"].Description; got != want {
				t.Errorf("limit description = %q, want %q", got, want)
			}

			ctx, _, _ := hmc17NamedPathContext(t)
			params := map[string]any{
				"source": "path", "path": path, "view": "event_search",
				"event_names": []string{"mm_filemap_add_to_page_cache"},
			}
			if tc.explicit > 0 {
				params["limit"] = tc.explicit
			}
			result := hmc17NamedPayload(t, hmc17NamedQuery(t, ctx, params))
			coverage := result.EventSearchCoverage
			// The inline cap must not truncate the full matching census.
			if coverage == nil || !coverage.ScopeComplete || !coverage.EnumerationComplete || coverage.MatchedTotal != 581 ||
				coverage.Emitted != tc.wantEmitted || len(result.Events) != tc.wantEmitted {
				t.Fatalf("want %d rows from 581 matches; got %d rows, coverage=%+v", tc.wantEmitted, len(result.Events), coverage)
			}
		})
	}
}
