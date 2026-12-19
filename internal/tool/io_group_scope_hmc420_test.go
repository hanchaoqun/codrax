package tool

import (
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC420PublicIOGroupCoverage(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		start   float64
		covered bool
	}{{1, true}, {0.997999999, false}} {
		bus, result, _ := ioActivityPublicQuery(t, string(body), map[string]any{"time_start": tc.start, "time_end": 1.01})
		check := func(input string) {
			t.Helper()
			if strings.Contains(input, "配对在途区间覆盖全窗") != tc.covered || tc.covered && !strings.Contains(input, "其他组的空档不是全局空档") {
				t.Errorf("start %.10f: coverage mismatch: %.230s", tc.start, input)
			}
		}
		n := 0
		for _, r := range result.Observations {
			if r.Predicate == types.RuntimeIOInFlightGroupsPredicate {
				check(r.Summary)
				n++
			}
		}
		for _, tb := range types.BuildAnswerSemanticViewForBusContext(bus).RuntimeMeasurementContract.Choices() {
			if tb.Grouping == nil || !strings.HasSuffix(tb.ObservationID, "#"+types.RuntimeIOInFlightGroupsPredicate) {
				continue
			}
			notes := strings.Join(tb.Notes, " ")
			check(notes)
			if !strings.Contains(notes, "未证明 RQ 与 BIO 逐笔对应或彼此独立") {
				t.Error("lost cross-layer identity bound")
			}
			n++
		}
		if n != 3 {
			t.Fatal("missing group observation, roster or distribution:", n)
		}
	}
}
