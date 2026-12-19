package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestTraceResourceGuidanceWithOmittedMarkerNameHMC423(t *testing.T) {
	// No counter or second row can independently select the shared guidance.
	for _, tc := range []struct {
		name, marker string
		want         int
	}{
		{"operation", "I|23|NativeHook:AllocEvent", 1},
		{"span", "B|23|NativeHook:AllocEvent", 0},
		{"unrelated", "I|23|Render NativeHook:AllocEvent", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "worker-23 (23) [002] .... 2.030000: tracing_mark_write: " + tc.marker +
				` source_addr_i64=-9223372036854775808 source_addr_bits_hex=0x8000000000000000 source_sub_type_id=null source_sub_type_name="` +
				strings.Repeat("x", types.TraceEventSemanticValueByteLimit+1) + "\"\n"
			ctx := traceEventInventoryPublicContext([]types.ToolResult{traceSemanticPublicResult(t, source)})
			prompt := traceEventInventoryActualFinalizerPrompt(t, ctx)
			views := traceEventInventoryPromptViews(t, prompt)
			if len(views) != 1 || len(views[0].Inventory.Rows) != 1 {
				t.Fatal("missing single-row receipt")
			}
			row := views[0].Inventory.Rows[0]
			if !row.RawTruncated || row.Semantics == nil {
				t.Fatal("expected a bounded preview with typed fields")
			}
			fields := make(map[string]types.TraceEventSemanticField)
			for _, field := range row.Semantics.Fields {
				fields[field.Key] = field
			}
			if fields["marker.name"].Status != "omitted" {
				t.Fatal("marker name must exceed the semantic display limit")
			}
			if tc.want == 1 && (traceEventSemanticKnownText(row.Semantics, "resource.operation") != "AllocEvent" ||
				traceEventSemanticKnownText(row.Semantics, "resource.address_i64") != "-9223372036854775808" ||
				traceEventSemanticKnownText(row.Semantics, "resource.address_bits_hex") != "0x8000000000000000" ||
				fields["resource.sub_type_id"].IssueReason != "source_null") {
				t.Fatal("typed operation, exact address or local NULL lost")
			}
			if got := strings.Count(prompt, skill.TraceResourceObservationContract); got != tc.want {
				t.Errorf("resource guidance copies = %d, want %d", got, tc.want)
			}
		})
	}
}
