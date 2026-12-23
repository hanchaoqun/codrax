package tool

import (
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func hmc451Residence(t *testing.T, body string) (string, string, string) {
	t.Helper()
	bus, result, _ := ioActivityPublicQuery(t, body, map[string]any{"time_start": 1, "time_end": 1.01, "pid": 40})
	view := types.BuildAnswerSemanticViewForBusContext(bus)
	for _, o := range result.Observations {
		if o.Predicate != types.RuntimeIOInFlightGroupsPredicate {
			continue
		}
		r := types.AnswerRuntimeMeasurementReceipt{ObservationID: o.ID, View: types.RuntimeMeasurementDistribution}
		if !types.BindRuntimeMeasurementReceipt(&r, view.RuntimeMeasurementContract) || r.BoundTable == nil {
			t.Fatal("no native IO table")
		}
		return result.Summary, o.Summary, strings.Join(r.BoundTable.Notes, " ")
	}
	t.Fatal("no group facts")
	return "", "", ""
}

func TestHMC451PublicResidenceOwners(t *testing.T) {
	const body = `reader-40 (40) [001] .... 1.000000000: block_rq_issue: 8,0 R 4096 () 1000 + 8 [reader]
irq-80 (2) [001] .... 1.001000000: block_rq_complete: 8,0 R () 1000 + 8 [0]
writer-60 (60) [003] .... 1.003000000: block_rq_issue: 8,0 W 4096 () 6000 + 8 [writer]
irq-83 (2) [003] .... 1.004000000: block_rq_complete: 8,0 W () 6000 + 8 [0]
`
	for _, tc := range []struct {
		name, end string
		distinct  bool
	}{{"same_decimal_span", "1.004000000", false}, {"longer_by_a_nanosecond", "1.004000001", true}} {
		t.Run(tc.name, func(t *testing.T) {
			q, g, n := hmc451Residence(t, strings.Replace(body, "1.004000000", tc.end, 1))
			want := "最短归属受时间精度限制，最长归属受时间精度限制"
			if tc.distinct {
				want = "最短见明细第2行，最长见明细第1行（1=W、2=R）"
			}
			if !strings.Contains(q, "块层配对可用") || !strings.Contains(g, "块层配对可用") {
				t.Error("fully paired population marked incomplete")
			}
			for face, text := range map[string]string{"query": q, "observation": g, "bound": n} {
				if !strings.Contains(text, "block/block_rq 8,0 合并") || !strings.Contains(text, "完整驻留") {
					t.Errorf("%s: lost measured residence subtotal", face)
				}
				if strings.Contains(text, "最短见明细第") != tc.distinct || !strings.Contains(text, want) {
					t.Errorf("%s: incorrect ownership for %s", face, tc.name)
				}
			}
		})
	}
	// Resolving the maximum does not require breaking a tie at the minimum.
	q, g, n := hmc451Residence(t, body+`reader-40 (40) [001] .... 1.005000000: block_rq_issue: 8,0 R 4096 () 2000 + 8 [reader]
irq-80 (2) [001] .... 1.009000000: block_rq_complete: 8,0 R () 2000 + 8 [0]
`)
	for face, text := range map[string]string{"query": q, "observation": g, "bound": n} {
		if !strings.Contains(text, "最短归属受时间精度限制，最长见明细第1行") {
			t.Errorf("%s: lost independently resolved maximum", face)
		}
	}
}

func TestHMC451PublicSubtotalScope(t *testing.T) {
	data, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	q, g, n := hmc451Residence(t, string(data))
	if !strings.Contains(n, "全部发起线程，查询窗 [1.000000, 1.010000) 秒") {
		t.Error("distribution lost the actual issuer or time bounds")
	}
	for face, text := range map[string]string{"query": q, "observation": g} {
		before, _, found := strings.Cut(text, "block/block_rq 8,0 合并")
		if !found {
			t.Fatalf("%s: no subtotal", face)
		}
		line := before[strings.LastIndexByte(before, '\n')+1:]
		for _, want := range []string{"全部发起线程", "1.000000", "1.010000", "块层配对部分可用", "不能推断设备忙闲"} {
			if !strings.Contains(line, want) {
				t.Errorf("%s: missing %s before subtotal", face, want)
			}
		}
	}
	if !strings.Contains(n, "发起按事件计，相交按配对请求计") || !strings.Contains(n, "全族窗内发起事件 10，其中获配 7；相交配对 8") {
		t.Error("family note needs separate issue and pair units")
	}
}
