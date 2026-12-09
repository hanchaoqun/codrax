package skill

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// The launch_instances row is the view's single teaching source verbatim
// (R-391-5 ②): the skill matrix carries the same words as the tool schema
// and the answer-stage handoff, never its own paraphrase.
func TestTraceQueryLaunchInstancesRowIsTheSingleTeachingSource(t *testing.T) {
	rows := 0
	for _, row := range TraceQueryViewTeachings() {
		if row.View != tracequery.ViewLaunchInstances {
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
	if !strings.Contains(RenderTraceQueryViewMatrix(), tracequery.LaunchInstancesTeaching) {
		t.Fatal("the rendered view matrix does not carry the launch teaching")
	}
}
