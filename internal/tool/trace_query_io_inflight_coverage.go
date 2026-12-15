package tool

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// Groups select which query-wide diagnostics to disclose, never how to
// allocate them. In particular block RQ and BIO share a pairing family;
// neither displayed rows nor the intersection of starts and pairs can
// recover its exclusions. Keep these notes outside row annotations.
func ioInFlightCoverageNote(stats *tracequery.IOInFlightStats, groups ...tracequery.IOInFlightGroup) string {
	var block, storage bool
	for _, g := range groups {
		switch g.Layer {
		case "":
			continue
		case "block":
			block = true
		default:
			storage = true
		}
	}
	var b strings.Builder
	for _, c := range stats.Coverage {
		var family string
		switch {
		case c.Family == "block" && block:
			family = "块层"
		case c.Family == "storage" && storage:
			family = "存储层（非块层）"
		default:
			continue
		}
		var status string
		switch c.Status {
		case tracequery.IOInFlightCoverageAvailable:
			status = "可用"
		case tracequery.IOInFlightCoveragePartial:
			status = "部分可用"
		case tracequery.IOInFlightCoverageUnavailable:
			status = "不可用，诊断计数不代表实测值"
		default:
			// An absent status cannot distinguish missing counters from
			// a real zero. Preserve the unknown, not default Go values.
			fmt.Fprintf(&b, "%s全族配对可用性未知，不能确定排除数量。", family)
			continue
		}
		fmt.Fprintf(&b, "%s全族配对（%s，不限于单设备或窗内发起）：已配对 %d，未配对发起 %d、完成 %d，配对歧义 %d 组，抑制配对 %d 次，拒收 %d 行，来源未明 %d。采集完整性未知。",
			family, status, c.AcceptedPairCount, c.UnpairedStartCount, c.UnpairedDoneCount,
			c.AmbiguousCohortCount, c.PairingSuppressedCount, c.RejectedEndpointRows, c.UnresolvedSources)
	}
	return b.String()
}
