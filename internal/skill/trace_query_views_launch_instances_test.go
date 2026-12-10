package skill

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// The launch_instances row is the view's selection row verbatim (R-391-5 ②,
// U-391-2 ④): the skill matrix carries the same words as the tool schema's
// view description, never its own paraphrase, and no part of the field
// legend, which travels with the view's result. The row is no longer than
// the longest other view row, so it costs every explorer request what a view
// row costs.
func TestTraceQueryLaunchInstancesRowIsTheSingleTeachingSource(t *testing.T) {
	rows, longest := 0, 0
	for _, row := range TraceQueryViewTeachings() {
		if row.View != tracequery.ViewLaunchInstances {
			if len(row.When) > longest {
				longest = len(row.When)
			}
			continue
		}
		rows++
		if row.When != tracequery.LaunchInstancesTeaching {
			t.Fatalf("launch_instances row teaches its own words: %q", row.When)
		}
	}
	if rows != 1 {
		t.Fatalf("launch_instances rows=%d", rows)
	}
	if len(tracequery.LaunchInstancesTeaching) > longest {
		t.Fatalf("launch_instances row %d B is longer than every other view row (longest %d B)", len(tracequery.LaunchInstancesTeaching), longest)
	}
	matrix := RenderTraceQueryViewMatrix()
	if strings.Count(matrix, tracequery.LaunchInstancesTeaching) != 1 {
		t.Fatal("the rendered view matrix does not carry the launch selection row once")
	}
	for _, f := range tracequery.LaunchPublicWordFields() {
		if strings.Contains(matrix, f.Part) {
			t.Fatalf("the view matrix carries the legend part of field %s", f.Field)
		}
	}
	if strings.Contains(matrix, tracequery.AsyncSpanPairingRule) || strings.Contains(matrix, "Record completion:") {
		t.Fatal("the view matrix carries the async pairing rule or the field legend")
	}
	if problems := tracequery.LaunchInstancesInternalNameProblems(matrix); len(problems) > 0 {
		t.Fatalf("the view matrix carries internal names: %v", problems)
	}
}
