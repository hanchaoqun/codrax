package tool

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The partition counts admitted pairs, while issues also includes starts not
// admitted as pairs. Validate once before projecting either margin; no
// endpoint is inferred from clipped intervals, displayed witnesses or totals.
type ioInFlightEndpointAccount struct {
	tracequery.IOInFlightEndpointWindowCounts
	issues int
}

func ioInFlightEndpoints(c *tracequery.IOInFlightEndpointWindowCounts, total, issues int, pairedStarts *int) (ioInFlightEndpointAccount, bool) {
	if c == nil {
		return ioInFlightEndpointAccount{}, false
	}
	remaining := total
	for _, n := range [...]int{c.BothInside, c.IssueOnly, c.CompleteOnly, c.NeitherInside} {
		if n < 0 || n > remaining {
			return ioInFlightEndpointAccount{}, false
		}
		remaining -= n
	}
	a := ioInFlightEndpointAccount{*c, issues}
	started := a.pairedStarts()
	if remaining != 0 || started > issues || (pairedStarts != nil && *pairedStarts != started) {
		return ioInFlightEndpointAccount{}, false
	}
	return a, true
}

func (a ioInFlightEndpointAccount) pairedStarts() int      { return a.BothInside + a.IssueOnly }
func (a ioInFlightEndpointAccount) pairedCompletions() int { return a.BothInside + a.CompleteOnly }

// The producer counts distinct instants before retaining any members. A flat
// depth segment cannot establish absence, nor can two clipped endpoints prove
// simultaneity. Check the optional witness against this row's actual margins.
func (a ioInFlightEndpointAccount) simultaneousNote(s *tracequery.IOInFlightStats, points *tracequery.IOInFlightSimultaneousEndpoints) string {
	if points == nil || !ioInFlightHasEndpointWindow(s) || a.BothInside+a.IssueOnly+a.CompleteOnly+a.NeitherInside == 0 {
		return ""
	}
	n, p := points.Count, points.First
	if n == 0 && p == nil {
		return "发起完成同刻0处。"
	}
	// Each later instant needs another issue and completion. At the first
	// instant the two sides must come from distinct positive-duration pairs.
	if n <= 0 || p == nil || !(s.Window.StartTs <= p.Ts && p.Ts < s.Window.EndTs) ||
		p.Issues <= 0 || p.Completions <= 0 || p.Issues > a.pairedStarts()-(n-1) ||
		p.Completions > a.pairedCompletions()-(n-1) ||
		p.Completions > a.pairedCompletions()-max(0, p.Issues-a.IssueOnly) ||
		p.Ts == s.Window.StartTs && p.Completions > a.CompleteOnly {
		return ""
	}
	return fmt.Sprintf("发起完成同刻%d处，首处%ss（发%d完%d）。", n, traceQueryDisplaySeconds(p.Ts), p.Issues, p.Completions)
}

// Arrivals and intersecting pairs need not be subsets of one another.
// Account for both sides without allocating family-wide diagnostics.
func (a ioInFlightEndpointAccount) balanceNote() string {
	inside := a.pairedStarts()
	outside := a.CompleteOnly + a.NeitherInside
	if outside == 0 && inside == a.issues {
		return ""
	}
	return fmt.Sprintf("窗内发起 %d＝配对 %d＋未纳入 %d；相交配对 %d＝窗内发起 %d＋窗外发起 %d。", a.issues, inside, a.issues-inside, inside+outside, inside, outside)
}

func (a ioInFlightEndpointAccount) cells() []string {
	return []string{strconv.Itoa(a.BothInside), strconv.Itoa(a.IssueOnly), strconv.Itoa(a.CompleteOnly), strconv.Itoa(a.NeitherInside)}
}

// A roster row has no endpoint columns. Keep the validated partition
// alongside that row, independently of a distribution or subtotal selector.
func (a ioInFlightEndpointAccount) partitionNote() string {
	return fmt.Sprintf("已配对请求：两端在窗 %d、仅发起 %d、仅完成 %d、两端在窗外 %d。", a.BothInside, a.IssueOnly, a.CompleteOnly, a.NeitherInside)
}

func (a ioInFlightEndpointAccount) countsNote(layer, family, dev, op string) string {
	return fmt.Sprintf("%s/%s %s %s：窗内发起事件 %d；已配对请求中，发起在窗内 %d，完成在窗内 %d，两端均在窗内 %d。",
		sanitizeForBanner(layer), sanitizeForBanner(family), sanitizeForBanner(dev), sanitizeForBanner(op), a.issues, a.pairedStarts(), a.pairedCompletions(), a.BothInside)
}

func ioInFlightEndpointCells(c *tracequery.IOInFlightEndpointWindowCounts, total, issues int, pairedStarts *int) []string {
	a, ok := ioInFlightEndpoints(c, total, issues, pairedStarts)
	if !ok {
		return nil
	}
	return a.cells()
}

func ioInFlightHasEndpointWindow(s *tracequery.IOInFlightStats) bool {
	return s != nil && s.Window != nil && s.LineStart == 0 && s.LineEnd == 0 &&
		s.Window.StartTs < s.Window.EndTs && !math.IsInf(s.Window.StartTs, 0) && !math.IsInf(s.Window.EndTs, 0)
}

func ioInFlightGroupEndpoints(s *tracequery.IOInFlightStats, g tracequery.IOInFlightGroup) (ioInFlightEndpointAccount, bool) {
	if !ioInFlightHasEndpointWindow(s) {
		return ioInFlightEndpointAccount{}, false
	}
	return ioInFlightEndpoints(g.EndpointWindowCounts, g.AcceptedPairCount, g.IssueCount, g.PairedStartsInWindow)
}

func ioInFlightEndpointNote(stats *tracequery.IOInFlightStats, g tracequery.IOInFlightGroup) string {
	a, ok := ioInFlightGroupEndpoints(stats, g)
	if !ok {
		return ""
	}
	return a.countsNote(g.Layer, g.EndpointFamily, g.Dev, g.Operation) + a.simultaneousNote(stats, g.SimultaneousEndpoints) + a.balanceNote() +
		fmt.Sprintf("已配对请求的实际时点：发起和完成均在窗内 %d，仅发起在窗内 %d，仅完成在窗内 %d，两者均在窗外 %d。", a.BothInside, a.IssueOnly, a.CompleteOnly, a.NeitherInside)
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

func ioResidenceValid(r *tracequery.IOInFlightResidenceRange, count int) bool {
	return r != nil && count > 0 && 0 <= r.Min && r.Min <= r.Max && !math.IsInf(r.Max, 0)
}

func ioResidenceRange(r *tracequery.IOInFlightResidenceRange, count int) string {
	if !ioResidenceValid(r, count) {
		return ""
	}
	return fmt.Sprintf("完整驻留 %.12g–%.12g ms", r.Min, r.Max)
}

func ioResidenceNote(r *tracequery.IOInFlightResidenceRange, count int) string {
	if span := ioResidenceRange(r, count); span != "" {
		return span + "（未裁窗）；"
	}
	return ""
}

const ioEndpointTimeBoundary = "窗内深度段只用裁后端点。两端均在窗外时，跨全窗计满，仅触边计零。正时长配对按窗内实际发起与完成判同刻，同刻不证先后。"

const ioDepthBoundary = ioEndpointTimeBoundary + "四格每笔配对只计一次。完整驻留未裁窗；裁窗后并集用 ms（重叠只计一次），面积用请求·ms（逐笔累计），面积÷窗宽才是平均在途数。零贡献仅指本组没有已配对请求在途。未证明 RQ 与 BIO 逐笔对应或彼此独立，不能断言同一物理 IO，不跨层合计。峰值不代表设备排队深度；不能据此判断设备排队与否、忙闲或线程等待。"

// Every retained full-window sweep is a witness, not just the first.
// Both views share the original detail positions (at most eight), so even
// when labels are long we can cite all matches without listing subtotals.
func ioCoverageWitness(s *tracequery.IOInFlightStats, path string) string {
	if path == "" || !ioInFlightHasEndpointWindow(s) {
		return ""
	}
	var positions, labels []string
	for i, g := range s.Groups {
		d, v := g.DepthDuration, g.Values
		if g.SourcePath != path || g.AcceptedPairCount <= 0 || d == nil || v == nil ||
			d.WindowMs != (s.Window.EndTs-s.Window.StartTs)*1000 || math.IsInf(d.WindowMs, 0) ||
			d.ZeroContributionMs != 0 || d.PeakDepth <= 0 || d.PeakDepth != v.PeakRequests ||
			!(v.BusyMs > 0) || math.IsInf(v.BusyMs, 0) {
			continue
		}
		if _, ok := ioInFlightGroupEndpoints(s, g); ok {
			positions = append(positions, strconv.Itoa(i+1))
			labels = append(labels, fmt.Sprintf("第 %d 行 %s", i+1, ioGroupAddress(g.Layer, g.EndpointFamily, g.Dev, g.Operation)))
		}
	}
	if len(positions) == 0 {
		return ""
	}
	const labelBudgetBytes = 96
	rows := strings.Join(labels, "、") + " "
	if len(rows) > labelBudgetBytes {
		rows = "第 " + strings.Join(positions, "、") + " 行"
	}
	if s.OmittedGroups > 0 {
		rows = "仅看保留的明细，" + rows
	}
	return rows + "的配对在途区间覆盖全窗，其他组的空档不是全局空档。"
}

// Explain the measured ratio, not a synthetic request or a device state.
// Use the sweep's own denominator, even if the table shows only one group.
func ioAreaNote(v *tracequery.IOInFlightValues, d *tracequery.IntervalDepthDuration) string {
	if v == nil || d == nil || !(d.WindowMs > 0) || math.IsInf(d.WindowMs, 0) ||
		!(v.RequestMs >= 0 && v.MeanRequests >= 0) || math.IsInf(v.RequestMs, 0) || math.IsInf(v.MeanRequests, 0) ||
		v.RequestMs/d.WindowMs != v.MeanRequests {
		return ""
	}
	return fmt.Sprintf("%.12g 请求·ms ÷ %.12g ms ≈ %.12g 个。", v.RequestMs, d.WindowMs, v.MeanRequests)
}

// A subtotal has its own sweep. Keep the measured zero time and the two
// different rulers together even when a preview cuts off the count margins.
func ioSweepNote(v *tracequery.IOInFlightValues, d *tracequery.IntervalDepthDuration, standalone bool) string {
	return ioSweepCore(v, d, standalone) + ioConnectedSpans(v, d)
}

// Only the merged timeline owns this partition. Its peak may span
// changes of operation mix, and need not coincide with any group's peak.
func ioMergedPeakNote(g tracequery.IOInFlightOperationRollup) string {
	d, mix := g.DepthDuration, g.PeakComposition
	if mix == nil || d == nil || g.OperationCount < 2 || g.Values == nil ||
		d.PeakDepth < 2 || d.PeakDepth != g.Values.PeakRequests || d.PeakSpans < 1 ||
		!(d.PeakDurationMs > 0 && d.PeakDurationMs <= d.WindowMs) || math.IsInf(d.WindowMs, 0) ||
		!(mix.SingleOperationMs >= 0 && mix.MultipleOperationsMs >= 0) ||
		math.Abs(mix.SingleOperationMs+mix.MultipleOperationsMs-d.PeakDurationMs) > d.PeakDurationMs*1e-12 {
		return ""
	}
	// Repeated peaks already carry their total and run count in ioSweepCore.
	prefix := "合并峰值中"
	if d.PeakSpans == 1 {
		prefix = fmt.Sprintf("合并峰值持续%.12g ms：", d.PeakDurationMs)
	}
	return prefix + fmt.Sprintf("仅一种操作在途%.12g ms，多种操作同时在途%.12g ms。", mix.SingleOperationMs, mix.MultipleOperationsMs)
}

func ioSweepCore(v *tracequery.IOInFlightValues, d *tracequery.IntervalDepthDuration, standalone bool) string {
	if d == nil || !(d.WindowMs > 0 && d.ZeroContributionMs >= 0 && d.ZeroContributionMs <= d.WindowMs) || math.IsInf(d.WindowMs, 0) {
		return ""
	}
	note := fmt.Sprintf("本组零贡献 %.12g ms。", d.ZeroContributionMs)
	// The table already has separate union and mean columns.
	if standalone && v != nil && v.BusyMs >= 0 && (v.BusyMs <= d.WindowMs || ioCoverageBalances(v, d)) {
		note += fmt.Sprintf("并集 %.12g ms。", v.BusyMs)
	}
	if area := ioAreaNote(v, d); area != "" {
		if standalone {
			note += "平均在途 "
		}
		note += area
	}
	return note + disjointPeakDuration(d)
}

// Busy and zero time are sums of separate differences; the window is a
// single difference. Check consistency at display precision only. Never
// infer a zero, merge a gap or change the underlying measurements here.
func ioCoverageBalances(v *tracequery.IOInFlightValues, d *tracequery.IntervalDepthDuration) bool {
	return v != nil && d != nil && d.WindowMs > 0 && !math.IsInf(d.WindowMs, 0) &&
		v.BusyMs >= 0 && d.ZeroContributionMs >= 0 &&
		math.Abs(v.BusyMs+d.ZeroContributionMs-d.WindowMs) <= d.WindowMs*1e-12
}

// Only the complete sweep can say how many times the group entered or
// left the positive state. Never reconstruct it from preview segments.
func ioConnectedSpans(v *tracequery.IOInFlightValues, d *tracequery.IntervalDepthDuration) string {
	if !ioCoverageBalances(v, d) {
		return ""
	}
	if d.PositiveSpans == 0 && d.ZeroSpans == 1 && v.BusyMs == 0 && d.LongestPositiveMs == 0 && d.PeakDepth == 0 {
		return "在途并集0段；本组空档1段。"
	}
	if d.PositiveSpans < 1 || d.ZeroSpans < 0 ||
		!(0 < d.LongestPositiveMs && d.LongestPositiveMs <= v.BusyMs) ||
		(d.ZeroSpans == 0) != (d.ZeroContributionMs == 0) ||
		d.PositiveSpans-d.ZeroSpans > 1 || d.ZeroSpans-d.PositiveSpans > 1 {
		return ""
	}
	return fmt.Sprintf("在途并集分%d段，最长连续%.12g ms；本组空档%d段。", d.PositiveSpans, d.LongestPositiveMs, d.ZeroSpans)
}

func ioGroupAddress(layer, family, device, operation string) string {
	return sanitizeForBanner(layer) + "/" + sanitizeForBanner(family) + " " + sanitizeForBanner(device) + " " + sanitizeForBanner(operation)
}

// Native notes use one-based display positions like the endpoint margins.
// Include only rows in this view: a rollup has no position on the roster.
func ioInFlightRowMeasures(stats *tracequery.IOInFlightStats, includeRollups bool) (rows []string, sharedBytes, coreBytes []int) {
	add := func(i int, address string, r *tracequery.IOInFlightResidenceRange, count int, account ioInFlightEndpointAccount, ok bool, values *tracequery.IOInFlightValues, depth *tracequery.IntervalDepthDuration, points *tracequery.IOInFlightSimultaneousEndpoints) {
		note := ioSweepCore(values, depth, includeRollups && i >= len(stats.Groups))
		// Share the unclipped-residence definition once across the table.
		if span := ioResidenceRange(r, count); span != "" {
			note += span + "。"
		}
		if ok {
			note += account.simultaneousNote(stats, points) + account.balanceNote()
		}
		if note != "" || !includeRollups && ok {
			note = fmt.Sprintf("%d.%s:%s", i+1, address, note)
		}
		if includeRollups && i >= len(stats.Groups) && ok {
			roll := stats.OperationRollups[i-len(stats.Groups)]
			note += ioMergedPeakNote(roll) + ioResidenceOwners(stats, roll) + account.boundaryOwners(roll)
		}
		// Only the distribution can present the partition in its own
		// columns. The roster still requires the complete text below.
		if includeRollups {
			coreBytes = append(coreBytes, len(note))
		}
		note += ioConnectedSpans(values, depth)
		if !includeRollups {
			sharedBytes = append(sharedBytes, len(note))
			if ok { // distribution rows already contain all four cells
				note += account.partitionNote()
			}
		}
		rows = append(rows, note)
	}
	for i, g := range stats.Groups {
		a, ok := ioInFlightGroupEndpoints(stats, g)
		add(i, ioGroupAddress(g.Layer, g.EndpointFamily, g.Dev, g.Operation), g.FullResidenceMs, g.AcceptedPairCount, a, ok, g.Values, g.DepthDuration, g.SimultaneousEndpoints)
	}
	if includeRollups {
		for i, g := range stats.OperationRollups {
			a, ok := ioInFlightEndpoints(g.EndpointWindowCounts, g.AcceptedPairCount, g.IssueCount, nil)
			add(len(stats.Groups)+i, ioGroupAddress(g.Layer, g.EndpointFamily, g.Dev, "合并"), g.FullResidenceMs, g.AcceptedPairCount, a, ok && ioInFlightHasEndpointWindow(stats), g.Values, g.DepthDuration, g.SimultaneousEndpoints)
		}
	}
	return rows, sharedBytes, coreBytes
}

// Attribute only a complete allocation of the three non-interior cells.
// The rollup is pre-limit: a matching visible group or member is neither
// necessary nor sufficient. Neither-inside can also mean a touch, not a span.
func (a ioInFlightEndpointAccount) boundaryOwners(g tracequery.IOInFlightOperationRollup) string {
	if len(g.BoundaryOperations) == 0 || len(g.BoundaryOperations) > g.OperationCount || g.OperationCount < 2 ||
		g.SourcePath == "" || g.Dev == "" || g.Dev == "unknown" || g.EndpointFamily == "" || g.Layer == "" {
		return ""
	}
	left := [...]int{a.CompleteOnly, a.IssueOnly, a.NeitherInside}
	var cells [3][]string
	last := ""
	for _, op := range g.BoundaryOperations {
		name := op.Operation
		if name <= last || name == "unknown" || sanitizeForBanner(name) != name || strings.ContainsAny(name, "、；：。×") ||
			(op.IssueOnly == 0 && op.CompleteOnly == 0 && op.NeitherInside == 0) {
			return ""
		}
		last = name
		for i, n := range [...]int{op.CompleteOnly, op.IssueOnly, op.NeitherInside} {
			if n < 0 || n > left[i] {
				return ""
			}
			if n > 0 {
				left[i] -= n
				cells[i] = append(cells[i], name+"×"+strconv.Itoa(n))
			}
		}
	}
	var parts []string
	for i, prefix := range [...]string{"窗前发起→窗内完成：", "窗内发起→窗末或以后完成：", "两端在窗外："} {
		if left[i] != 0 {
			return ""
		}
		if len(cells[i]) > 0 {
			parts = append(parts, prefix+strings.Join(cells[i], "、"))
		}
	}
	note := strings.Join(parts, "；") + "。"
	if len(note) > 192 {
		return "" // a partial label would misattribute the entire cell
	}
	return note
}

// The matcher keeps seconds as float64. Even equal decimal intervals
// can give different binary differences. Each endpoint of an intersecting
// pair lies within one full residence of the window. Budget one ULP for
// each endpoint, the subtraction and the ms conversion, for both contenders.
// This only withholds an uncertain label. Never change the values or tie
// distinct readings by rounding the displayed numbers.
func ioResidenceComparisonError(w *tracequery.IOInFlightWindow, maxMs float64) float64 {
	up := func(v float64) float64 { return math.Nextafter(v, math.Inf(1)) }
	span := up(maxMs / 1000)
	coord := up(max(math.Abs(w.StartTs), math.Abs(w.EndTs)) + span)
	if math.IsInf(coord, 1) {
		return math.Inf(1)
	}
	return 2 * ((2*(up(coord)-coord)+(up(span)-span))*1000 + (up(maxMs) - maxMs))
}

// The subtotal comes from the complete pre-limit population. Only attach
// owners when its own domain is still fully represented. Exact unrounded
// values (including ties) come from the same sweep, never display text.
func ioResidenceOwners(stats *tracequery.IOInFlightStats, roll tracequery.IOInFlightOperationRollup) string {
	bounds := roll.FullResidenceMs
	if !ioInFlightHasEndpointWindow(stats) || roll.OperationCount < 2 || roll.SourcePath == "" ||
		roll.Dev == "" || roll.Dev == "unknown" || roll.EndpointFamily == "" || roll.Layer == "" ||
		!ioResidenceValid(bounds, roll.AcceptedPairCount) {
		return ""
	}
	seen := make(map[string]bool)
	remaining := roll.AcceptedPairCount
	margin := ioResidenceComparisonError(stats.Window, bounds.Max)
	uncertainMin, uncertainMax := false, false
	var shortest, longest, labels []string
	for i, g := range stats.Groups {
		if g.SourcePath != roll.SourcePath || g.Layer != roll.Layer || g.EndpointFamily != roll.EndpointFamily || g.Dev != roll.Dev {
			continue
		}
		if g.Operation == "" || g.Operation == "unknown" || seen[g.Operation] || g.AcceptedPairCount > remaining {
			return ""
		}
		seen[g.Operation] = true
		if g.AcceptedPairCount == 0 {
			continue
		}
		r := g.FullResidenceMs
		if !ioResidenceValid(r, g.AcceptedPairCount) || r.Min < bounds.Min || r.Max > bounds.Max {
			return ""
		}
		remaining -= g.AcceptedPairCount
		uncertainMin = uncertainMin || r.Min != bounds.Min && r.Min-bounds.Min <= margin
		uncertainMax = uncertainMax || r.Max != bounds.Max && bounds.Max-r.Max <= margin
		if r.Min == bounds.Min || r.Max == bounds.Max {
			labels = append(labels, fmt.Sprintf("%d=%s", i+1, sanitizeForBanner(g.Operation)))
		}
		if r.Min == bounds.Min {
			shortest = append(shortest, strconv.Itoa(i+1))
		}
		if r.Max == bounds.Max {
			longest = append(longest, strconv.Itoa(i+1))
		}
	}
	if remaining != 0 || len(seen) != roll.OperationCount || len(shortest) == 0 || len(longest) == 0 {
		return ""
	}
	owner := func(rows []string, uncertain bool) string {
		if uncertain {
			return "归属受时间精度限制"
		}
		return "见明细第" + strings.Join(rows, "、") + "行"
	}
	note := "单笔完整驻留最短" + owner(shortest, uncertainMin) + "，最长" + owner(longest, uncertainMax)
	if names := strings.Join(labels, "、"); !uncertainMin && !uncertainMax && len(names) <= 96 {
		note += "（" + names + "）"
	}
	return note + "。"
}

// Keep a subtotal and its supporting row addresses atomic across the blob
// preview boundary. Overflow stays with the full IO section, never repeated.
func writeIOResidencePreview(b *strings.Builder, stats *tracequery.IOInFlightStats) string {
	if !ioInFlightHasEndpointWindow(stats) {
		return ""
	}
	const budget = 1280
	start := b.Len()
	var overflow strings.Builder
	for _, roll := range stats.OperationRollups {
		if summary := ioInFlightRollupSummary(stats, roll); summary != "" {
			line := fmt.Sprintf("  - source=%s — %s\n", sanitizeForBanner(roll.SourcePath), summary)
			if overflow.Len() == 0 && b.Len()-start+len(line) <= budget {
				b.WriteString(line)
			} else {
				overflow.WriteString(line)
			}
		}
	}
	return overflow.String()
}

func ioInFlightRollupSummary(stats *tracequery.IOInFlightStats, g tracequery.IOInFlightOperationRollup) string {
	a, ok := ioInFlightEndpoints(g.EndpointWindowCounts, g.AcceptedPairCount, g.IssueCount, nil)
	if !ok {
		return ""
	}
	v := ioInFlightValueCells(g.Values)
	// The balance already names all three populations. Repeating those
	// counts can push the entire atomic subtotal out of the early preview.
	counts := a.balanceNote()
	if a.pairedStarts() == g.IssueCount {
		counts = fmt.Sprintf("窗内发起 %d，获配 %d；相交配对 %d。", g.IssueCount, a.pairedStarts(), g.AcceptedPairCount)
	}
	return ioSubtotalScope(stats, g.Layer) + fmt.Sprintf("%s（%d 种操作小计）：", ioGroupAddress(g.Layer, g.EndpointFamily, g.Dev, "合并"), g.OperationCount) +
		ioSweepNote(g.Values, g.DepthDuration, true) + ioMergedPeakNote(g) + ioResidenceOwners(stats, g) +
		fmt.Sprintf("峰值 %s 请求，平均 %s 请求。", v[0], v[1]) + a.simultaneousNote(stats, g.SimultaneousEndpoints) + counts +
		fmt.Sprintf("配对中窗内完成 %d。", a.pairedCompletions()) +
		a.partitionNote() + a.boundaryOwners(g) + ioResidenceNote(g.FullResidenceMs, g.AcceptedPairCount) + "不能据此判断设备排队。"
}

// Both views use the same parent dimensions as the accepted-pair witnesses.
// The distribution inserts a scope column before the operation column.
func ioInFlightGrouping(details, operationColumn int, hasSubtotals bool) *types.RuntimeMeasurementGrouping {
	g := &types.RuntimeMeasurementGrouping{
		DetailRows: details,
		DetailBy:   map[string]int{"layer": 0, "endpoint_family": 1, "device": 2, "operation": operationColumn},
	}
	if hasSubtotals {
		g.SubtotalBy = map[string]int{"layer": 0, "endpoint_family": 1, "device": 2}
	}
	return g
}

// A second view on the same original query. Unlike the members view, it
// grants no roster/completion authority: subtotals overlap their detail rows.
func ioInFlightEndpointDistribution(r types.ObservationRecord, stats *tracequery.IOInFlightStats) (types.RuntimeMeasurementTable, bool) {
	columns := append([]string{"层级", "端点类型", "设备", "统计范围", "操作"}, ioInFlightEndpointColumns()...)
	t := types.RuntimeMeasurementTable{ObservationID: r.ID, View: types.RuntimeMeasurementDistribution,
		Label:   "已配对请求：发起与完成时点、在途时长",
		Columns: append(columns, "已配对请求数", "窗内发起数（含未配对）", "最多同时在途（请求）", "平均在途（请求）", "在途区间并集（ms）", "累计请求时间（请求·ms）")}
	if !ioInFlightHasEndpointWindow(stats) || ioInFlightSingleGroup(stats) {
		return t, false
	}
	var rowNotes []string
	add := func(path, layer, family, dev, scope, op string, total, issues int, c *tracequery.IOInFlightEndpointWindowCounts, started *int, v *tracequery.IOInFlightValues, combined bool) bool {
		a, ok := ioInFlightEndpoints(c, total, issues, started)
		if path != r.SourceRef.Path || !ok {
			return false
		}
		row := append([]string{layer, family, dev, scope, op}, a.cells()...)
		row = append(row, strconv.Itoa(total), strconv.Itoa(issues))
		t.Rows = append(t.Rows, append(row, ioInFlightValueCells(v)...))
		label := op
		if combined {
			op = scope
			label = "合并"
		}
		t.RowLabels = append(t.RowLabels, layer+"/"+family+" "+dev+" "+label)
		// The row address stays unambiguous even if long display names share
		// a shortened banner. It is local to this table, not a causal binding.
		rowNotes = append(rowNotes, fmt.Sprintf("第 %d 行 — %s", len(t.Rows), a.countsNote(layer, family, dev, op)))
		return true
	}
	for _, g := range stats.Groups {
		if !add(g.SourcePath, g.Layer, g.EndpointFamily, g.Dev, "单项操作", g.Operation, g.AcceptedPairCount, g.IssueCount, g.EndpointWindowCounts, g.PairedStartsInWindow, g.Values, false) {
			return t, false
		}
	}
	for _, g := range stats.OperationRollups {
		if !add(g.SourcePath, g.Layer, g.EndpointFamily, g.Dev, fmt.Sprintf("同层同设备 %d 种操作合并", g.OperationCount), "全部已纳入操作", g.AcceptedPairCount, g.IssueCount, g.EndpointWindowCounts, nil, g.Values, true) {
			return t, false
		}
	}
	t.Notes = []string{ioInFlightQueryScope(stats) + "，按原始发起、完成时点分别分类；恰在右端的完成事件不在窗内，即使请求区间完全落在窗内。", "来源：" + r.SourceRef.Path}
	t.Grouping = ioInFlightGrouping(len(stats.Groups), 4, len(stats.OperationRollups) > 0)
	t.AppendRowNotes(rowNotes)
	// Preserve the source/window prefix and the boundary-note suffix in
	// limited model previews, just as for the original distribution.
	details, _, cores := ioInFlightRowMeasures(stats, true)
	t.RowDetailCoreBytes = cores
	t.AppendRowDetails(fmt.Sprintf("完整配对后再限展示：单项操作共 %d 组，省略 %d 组；合并行省略 %d 组。合并行从该域的完整时间轴得出，不能再与明细相加。", stats.GroupCount, stats.OmittedGroups, stats.OmittedOperationRollups), details)
	t.Notes = append(t.Notes,
		ioCoverageWitness(stats, r.SourceRef.Path)+"窗内发起事件还可能未配对；配对内完成数不是所有完成事件数。"+ioDepthBoundary+
			strings.Join(ioInFlightCoverageNotes(stats, stats.Groups, stats.OperationRollups), ""))
	return t, len(t.Rows) != 0
}
