package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC463CoordinateAdvisoryBoundaries(t *testing.T) {
	token := strings.Repeat("ab", 32)
	pair := func(domain, family, digest, fragment string, view types.RuntimeMeasurementView) types.AnswerRuntimeMeasurementReceipt {
		return types.AnswerRuntimeMeasurementReceipt{ObservationID: domain + ":" + family + ":" + digest + "#" + fragment, View: view}
	}
	submitted := pair("trace_query", "proposed", token, "metric", "members")
	good := pair("trace_query", "current", token, "metric", "members")
	issue := nativeFactHandoffViolation{"native_fact_handoff.runtime_measurements[0]", "unknown_id"}
	irrelevant := []types.AnswerRuntimeMeasurementReceipt{
		pair("other", "current", token, "metric", "members"),
		pair("trace_query", "current", token, "other", "members"),
		pair("trace_query", "current", token, "metric", "summary"),
		pair("trace_query", "current", token[1:], "metric", "members"),
		pair("trace_query", "current", "f"+token[1:], "metric", "members"),
	}
	for n := 0; n <= 2; n++ {
		r := nativeFactHandoffCoordinateRepairs([]types.AnswerRuntimeMeasurementReceipt{submitted}, []nativeFactHandoffViolation{issue}, irrelevant)
		if len(r.Entries) != 1 || len(r.Entries[0].CurrentCandidates) != n || r.focused() != (n == 1) || r.Entries[0].Submitted.ObservationID != submitted.ObservationID {
			t.Fatalf("candidates=%d: %+v", n, r)
		}
		if n > 0 && r.Entries[0].CurrentCandidates[0].ObservationID != good.ObservationID {
			t.Fatal("nearby query used as a candidate")
		}
		if n == 0 {
			irrelevant = append(irrelevant, good)
		} else {
			irrelevant = append(irrelevant, pair("trace_query", "second", token, "metric", "members"))
		}
	}
}
