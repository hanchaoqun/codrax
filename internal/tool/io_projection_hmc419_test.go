package tool

import (
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC419ProjectionOwnsFineWindows(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_business_io_chain/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	path := hmc081WriteTrace(t, string(body))
	bus, _, _ := hmc17NamedPathContext(t)
	var records []types.ObservationRecord
	start, end := 1.0000001, 1.0510004
	for _, q := range []struct {
		view, predicate, object string
		a, b                    float64
	}{
		{"critical_blocking_calls", "critical_blocking", "backup-irq-81", start, end},
		{"root_cause_rank", "root_cause_background", "io_latency", 1.0040001, 1.0500004},
	} {
		result := hmc17NamedQuery(t, bus, map[string]any{"source": "path", "path": path, "view": q.view, "pid": 100, "time_start": q.a, "time_end": q.b})
		for _, r := range result.Observations {
			if r.Predicate != q.predicate || r.Object != q.object || r.Subject != "backup-900" {
				continue
			}
			a, b, ok := types.TraceCausalProjectionSelectedWindowNote(r.RichNotes)
			if !ok || a != q.a || b != q.b {
				t.Errorf("%s rounded query: %v..%v", q.view, a, b)
			}
			records = append(records, r)
		}
	}
	if len(records) != 2 {
		t.Fatal("need both retained background facts")
	}
	for _, lang := range []string{"zh", "en"} {
		projection := types.CompileTraceCausalProjection(requestedScopePublicationLedger())
		projection.WindowScope = types.TraceQueryWindowScope{Role: types.TraceQueryWindowScopeSupportingExploration, RequestedWindowCount: 2, QueryWindowStartTs: start, QueryWindowEndTs: end}
		blocks := runtimeTraceCausalProjectionCluster(projection, lang, runtimeTraceProjUserFocus{})
		if len(blocks) == 0 || !strings.Contains(blocks[0].Title, "1.0000001–1.0510004") {
			t.Errorf("missing query on %s title", lang)
		}
		md := ioFoldScopeCompact(p3mRenderUserFace(t, records, lang))
		for _, needle := range []string{"1.0000001–1.0510004", "1.0040001–1.0500004"} {
			if !strings.Contains(md, needle) {
				t.Errorf("%s: folded evidence lacks %s: %s", lang, needle, md)
			}
		}
	}
}
