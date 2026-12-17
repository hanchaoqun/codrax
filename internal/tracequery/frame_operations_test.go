package tracequery

import (
	"math"
	"testing"
)

func TestFrameOperationsNestedCacheAndSibling(t *testing.T) {
	span := func(name string, a, b int) TraceSpanSummary {
		return TraceSpanSummary{Thread: ThreadRef{PID: 7}, SourcePath: "capture", Kind: "sync", Name: name, StartLine: a, EndLine: b, StartTs: float64(a) / 1000, EndTs: float64(b) / 1000, SemanticClass: traceSpanSemanticClass(name)}
	}
	spans := []TraceSpanSummary{span("layout", 2, 42), span("inflate", 4, 10), span("inflate", 5, 8), span("shader_compile", 45, 55), span("cache_hit", 46, 53), span("cache_hit", 56, 58), span("driver_compile_shader", 59, 60), span("shader_compile", 61, 72), span("cache_miss", 62, 65), span("FillRectOp", 82, 86)}
	stampShaderCacheOutcomeSubcategories(spans, spans)
	ops := frameOperations(spans, span("DrawFrames 42", 1, 80), []Interval{{State: StateRunning, StartTs: 0, EndTs: 0.08}}, false)
	want := map[string]float64{"layout": 40, "inflate": 6, "shader_cache_hit": 10, "cache_hit": 7, "driver_compile_shader": 1, "shader_cache_miss": 11}
	for _, op := range ops {
		if math.Abs(op.WallMs-want[op.Kind]) > 0.0001 || op.Kind == "layout" && math.Abs(op.SelfRunningMs-34) > 0.0001 {
			t.Fatalf("unexpected measurement %+v", op)
		}
		if op.Kind == "inflate" && op.Within != "layout" {
			t.Fatal(op)
		}
		delete(want, op.Kind)
	}
	if len(want) > 0 {
		t.Fatalf("missing measurements: %v", want)
	}
}
