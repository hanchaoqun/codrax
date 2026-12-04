package tool

import (
	"fmt"
	"strconv"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// These cells classify event instants, not clipped residence intervals.
// Never reconstruct a missing matrix from marginal counts or preview rows.
func ioInFlightEndpointCells(c *tracequery.IOInFlightEndpointWindowCounts, total, issues int, pairedStarts *int) []string {
	if c == nil {
		return nil
	}
	remaining := total
	var cells []string
	for _, n := range [...]int{c.BothInside, c.IssueOnly, c.CompleteOnly, c.NeitherInside} {
		if n < 0 || n > remaining {
			return nil
		}
		remaining -= n
		cells = append(cells, strconv.Itoa(n))
	}
	started := c.BothInside + c.IssueOnly
	if remaining != 0 || started > issues || (pairedStarts != nil && *pairedStarts != started) {
		return nil
	}
	return cells
}

func ioInFlightEndpointNote(g tracequery.IOInFlightGroup) string {
	cells := ioInFlightEndpointCells(g.EndpointWindowCounts, g.AcceptedPairCount, g.IssueCount, g.PairedStartsInWindow)
	if cells == nil {
		return ""
	}
	return fmt.Sprintf("已配对请求的实际时点：发起和完成均在窗内 %s，仅发起在窗内 %s，仅完成在窗内 %s，两者均在窗外 %s。", cells[0], cells[1], cells[2], cells[3])
}

// A full census of exactly one group already has a current, source-bound
// summary selector. A one-row preview of a larger census does not.
func ioInFlightSingleGroup(stats *tracequery.IOInFlightStats) bool {
	return stats.GroupCount == 1 && stats.OmittedGroups == 0 && len(stats.Groups) == 1 &&
		len(stats.OperationRollups) == 0 && stats.OmittedOperationRollups == 0
}

func ioInFlightEndpointColumns() []string {
	return []string{"两端均在窗内", "仅发起在窗内", "仅完成在窗内", "两端均在窗外"}
}

func ioInFlightRollupSummary(g tracequery.IOInFlightOperationRollup) string {
	c := ioInFlightEndpointCells(g.EndpointWindowCounts, g.AcceptedPairCount, g.IssueCount, nil)
	if len(c) == 0 {
		return ""
	}
	v := ioInFlightValueCells(g.Values)
	return fmt.Sprintf("%s/%s，设备 %s 的 %d 种操作合并：配对 %d；均在窗内 %s，仅发起 %s，仅完成 %s，两端均在窗外 %s；在途并集 %s ms，累计 %s 请求·ms，峰值 %s 请求。不能据此判断设备排队。",
		sanitizeForBanner(g.Layer), sanitizeForBanner(g.EndpointFamily), sanitizeForBanner(g.Dev), g.OperationCount, g.AcceptedPairCount, c[0], c[1], c[2], c[3], v[2], v[3], v[0])
}

// A second view on the same original query. Unlike the members view, it
// grants no roster/completion authority: subtotals overlap their detail rows.
func ioInFlightEndpointDistribution(r types.ObservationRecord, stats *tracequery.IOInFlightStats) (types.RuntimeMeasurementTable, bool) {
	columns := append([]string{"层级", "端点类型", "设备", "统计范围", "操作"}, ioInFlightEndpointColumns()...)
	t := types.RuntimeMeasurementTable{ObservationID: r.ID, View: types.RuntimeMeasurementDistribution,
		Label:   "已配对请求：发起与完成时点、在途时长",
		Columns: append(columns, "已配对请求数", "窗内发起数（含未配对）", "最多同时在途（请求）", "平均在途（请求）", "在途区间并集（ms）", "累计请求时间（请求·ms）")}
	if stats.Window == nil || stats.LineStart != 0 || stats.LineEnd != 0 || ioInFlightSingleGroup(stats) {
		return t, false
	}
	add := func(path, layer, family, dev, scope, op string, total, issues int, c *tracequery.IOInFlightEndpointWindowCounts, started *int, v *tracequery.IOInFlightValues) bool {
		counts := ioInFlightEndpointCells(c, total, issues, started)
		if path != r.SourceRef.Path || counts == nil {
			return false
		}
		row := append([]string{layer, family, dev, scope, op}, counts...)
		row = append(row, strconv.Itoa(total), strconv.Itoa(issues))
		t.Rows = append(t.Rows, append(row, ioInFlightValueCells(v)...))
		return true
	}
	for _, g := range stats.Groups {
		if !add(g.SourcePath, g.Layer, g.EndpointFamily, g.Dev, "单项操作", g.Operation, g.AcceptedPairCount, g.IssueCount, g.EndpointWindowCounts, g.PairedStartsInWindow, g.Values) {
			return t, false
		}
	}
	for _, g := range stats.OperationRollups {
		if !add(g.SourcePath, g.Layer, g.EndpointFamily, g.Dev, fmt.Sprintf("同层同设备 %d 种操作合并", g.OperationCount), "全部已纳入操作", g.AcceptedPairCount, g.IssueCount, g.EndpointWindowCounts, nil, g.Values) {
			return t, false
		}
	}
	t.Notes = []string{fmt.Sprintf("查询窗 [%s, %s) 秒，按原始发起、完成时点分别分类；恰在右端的完成事件不在窗内，即使请求区间完全落在窗内。", traceQueryDisplaySeconds(stats.Window.StartTs), traceQueryDisplaySeconds(stats.Window.EndTs)),
		"来源：" + r.SourceRef.Path,
		fmt.Sprintf("完整配对后再限展示：单项操作共 %d 组，省略 %d 组；合并行省略 %d 组。合并行从该域的完整时间轴得出，不能再与明细相加。", stats.GroupCount, stats.OmittedGroups, stats.OmittedOperationRollups),
		"同一时刻，多笔在途请求只为区间并集计时一次，累计请求时间则逐笔计时。窗内发起事件还可能未配对；配对请求的在途时间不代表设备排队、硬件忙闲或线程等待。"}
	return t, len(t.Rows) != 0
}
