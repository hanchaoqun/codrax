package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC393PublicDirectionsAreNotRequestOperations(t *testing.T) {
	body := strings.Replace(ioActivityPublicTrace, "R 8192", "RS 8192", 1)
	for _, tc := range []struct {
		name            string
		params          map[string]any
		breakdown, read string
	}{
		{"time", map[string]any{"time_start": 2, "time_end": 2.25}, "read=(2,8) write=(1,4) other=(0,0)", "8"},
		{"lines", map[string]any{"line_start": 1, "line_end": 3}, "read=(2,unavailable) write=(1,unavailable) other=(0,unavailable)", "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, result, stats := ioActivityPublicQuery(t, body, tc.params)
			if len(stats.Groups) != 1 || !strings.Contains(result.Summary, tc.breakdown) {
				t.Fatalf("missing direction partition: %s", tc.breakdown)
			}
			for _, obs := range result.Observations {
				if obs.Predicate != "io_activity" {
					continue
				}
				p, ok := types.DecodeRuntimeMeasurementPublication(obs)
				if !ok || !strings.Contains(obs.Summary, tc.breakdown) {
					t.Fatal("lost observation partition")
				}
				for _, table := range p.Tables {
					if table.View == types.RuntimeMeasurementSummary && len(table.Rows) == 4 && table.Rows[0][1] == "3" && table.Rows[1][0] == "read" && table.Rows[1][1] == "2" && table.Rows[1][5] == tc.read {
						return
					}
				}
			}
			t.Fatal("raw R and RS were not counted in the same read direction")
		})
	}
}
