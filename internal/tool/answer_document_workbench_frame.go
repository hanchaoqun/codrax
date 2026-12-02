package tool

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

type frameBusinessComparison struct {
	symbol           string
	target, baseline int64
}

func frameBusinessComparisons(frame *types.WorkbenchFrameResult) []frameBusinessComparison {
	base := frame.Baseline
	if base == nil || frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified ||
		(frame.Comparison != "descriptive" && frame.Comparison != "attribution_allowed") {
		return nil
	}
	target := &frame.Target
	if alt := frame.PairedTarget; alt != nil && alt.Window != nil && base.Window != nil && alt.Window.Rule == base.Window.Rule {
		target = alt
	}
	left, right := workbenchKnownFunctionBreakdowns(target), workbenchKnownFunctionBreakdowns(base)
	var out []frameBusinessComparison
	for _, group := range slices.Sorted(maps.Keys(left)) {
		d, ok := frame.Deltas["function."+group]
		if !ok || d.BaselineStatus != "measured" || d.Caliber != "exclusive_running" || left[group].Breakdown == nil || right[group].Breakdown == nil {
			continue
		}
		for _, l := range left[group].Breakdown.TopSymbols {
			for _, r := range right[group].Breakdown.TopSymbols {
				if l.Name != "" && l.Name == r.Name {
					out = append(out, frameBusinessComparison{l.Name, l.ExclusiveRunningNS, r.ExclusiveRunningNS})
				}
			}
		}
	}
	return out
}

func (row frameBusinessComparison) String() string {
	return fmt.Sprintf("%s: target %.3f ms, baseline %.3f ms, target minus baseline %+.3f ms", row.symbol,
		float64(row.target)/1e6, float64(row.baseline)/1e6, float64(row.target-row.baseline)/1e6)
}

// WorkbenchFrameAnswerEvidence supplies the shared Finalizer with the native
// scope of independent scheduler probes and directly comparable named work.
func WorkbenchFrameAnswerEvidence(frame *types.WorkbenchFrameResult, records []types.ObservationRecord) string {
	if !frame.Selection.Target.Verified {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nFrame accounting for the reader-facing answer. Open with the measured occupancy and whether a frame dependency was actually demonstrated. A candidate outside the closed invocation has no established frame effect without that dependency. Use bounded_window_candidate if the completion schema offers this caliber. The associated, clipped iowait-D intervals and the scheduler wait-occurrence roster have different membership. Use the measured IRQ-woken S component. Subtracting generic scheduler I/O from the classified total does not reconstruct that component.\n")
	if frame.Target.Frame != nil && strings.Contains(strings.ToLower(frame.Target.Frame.Marker), "doframe") {
		b.WriteString("A Choreographer#doFrame resynced marker, when present, records a change of vsync target. Start to marker is elapsed wall time. The printed offset does not count missed refreshes. Resync alone cannot establish that the callback stopped, all drawing was skipped, or its buffer was discarded. Account for any draw or postAndWait spans observed after the marker within the same callback; establishing display outcome requires a linked presentation or drop endpoint.\n")
	}
	for _, side := range []*types.WorkbenchFrameSide{&frame.Target, frame.Baseline} {
		if side == nil || side.Frame == nil || side.Frame.EndNS <= side.Frame.StartNS || (side == frame.Baseline && (frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified)) {
			continue
		}
		a := side.Frame
		lo, hi := a.Seconds()
		if jank := side.JankEvent; jank != nil {
			fmt.Fprintf(&b, "Frame %d/TID %d has an observed jank_event_sync marker at L%d, jank_frames=%d, event payload bounds [%.9f, %.9f) s. Acknowledge the recorded jank in the lead. The marker's count and interval describe the event, and the specific frame's presentation and upstream cause require separate evidence.\n",
				a.ID, a.TID, jank.Line, jank.Frames, float64(jank.StartNS)/1e9, float64(jank.EndNS)/1e9)
		}
		if side.ClosedRunningNS != nil {
			fmt.Fprintf(&b, "Frame %d/TID %d: measured main-thread CPU running INSIDE exact doFrame [%.9f, %.9f) s is %.3f ms; invocation wall duration is %.3f ms. Use this running value only for the closed callback and keep onVsync-to-end or other wider values in their original windows.\n",
				a.ID, a.TID, lo, hi, float64(*side.ClosedRunningNS)/1e6, float64(a.EndNS-a.StartNS)/1e6)
		}
		exact := side.ClosedRunningNS != nil
		seen := make(map[string]bool)
		for _, record := range records {
			ref := record.SourceRef
			if record.Producer != "trace_query" || ref.QueryTargetPID != a.TID || !ref.QueryWindowKnown ||
				(record.Predicate != "target_cpu_running" && !types.TraceObservationHasStateAccounting(record)) ||
				(!types.RuntimeArtifactComparisonPathEqual(ref.Path, side.Path, "") && !types.RuntimeArtifactComparisonPathEqual(ref.CaptureIdentityPath, side.Path, "")) {
				continue
			}
			if types.TraceCausalProjectionPrincipalValueSameWindow(ref.QueryWindowStartTs, ref.QueryWindowEndTs, lo, hi) {
				exact = true
				continue
			}
			scope := fmt.Sprintf("[%.6f, %.6f) s (%.3f ms)", ref.QueryWindowStartTs, ref.QueryWindowEndTs, 1000*(ref.QueryWindowEndTs-ref.QueryWindowStartTs))
			if !seen[scope] {
				fmt.Fprintf(&b, "Frame %d/TID %d: scheduler query %s is a separate interval. Its state durations belong only to this query.\n", a.ID, a.TID, scope)
				seen[scope] = true
			}
		}
		fmt.Fprintf(&b, "Frame %d/TID %d: closed invocation [%.6f, %.6f) s = %.3f ms. Each mutually exclusive state on this thread is bounded by that duration. Exact-scope scheduler evidence in this ledger: %t. Without an exact-scope account, report the duration and known overlap; leave closed-frame state totals unmeasured.\n", a.ID, a.TID, lo, hi, float64(a.EndNS-a.StartNS)/1e6, exact)
	}
	if rows := frameBusinessComparisons(frame); len(rows) > 0 {
		b.WriteString("Measured matching business symbols, exclusive CPU on each side. Include a named example with both values and its signed difference in the main comparison. A symbol missing from a top roster has no zero baseline.\n")
		for _, row := range rows {
			fmt.Fprintln(&b, row.String())
		}
	}
	return b.String()
}

var (
	frameAnswerClosedState      = regexp.MustCompile(`(?i)(?:闭(?:环)?(?:帧(?:区间)?|(?:执行)?区间)\s*(?:[0-9]+(?:\.[0-9]+)?\s*(?:ms|毫秒)\s*)?(?:内|里)?|帧内|帧区间内|within the (?:closed )?frame(?: interval)?|inside the (?:closed )?frame(?: interval)?)[ :：]*(?:主线程|目标线程|main thread)?[ :：]*(?:运行|可运行等待|睡眠|running|runnable|sleep)(?:时间|时长|共计|合计|总计|共| time| duration)?[ :：|为]*([0-9]+(?:\.[0-9]+)?)\s*(?:ms|毫秒)`)
	frameAnswerWiderAttribution = regexp.MustCompile(`(?i)^\s*[，,（(]?\s*(?:(?:的?读数|这一数值|该数值)\s*)?(?:实际(?:上)?\s*)?(?:属于|来自|取自|对应|comes? from|belongs? to|was measured in)\s*(?:(?:the|a)\s+)?(?:更宽|较宽|宽窗|子窗|探针窗|补充查询窗|wider|broader|[0-9]+(?:\.[0-9]+)?\s*(?:ms|毫秒)\s*(?:子窗|窗口|查询窗|subwindow|window))`)
	frameAnswerResyncInference  = regexp.MustCompile(`(?i)(?:说明|表明|证明|意味着|因此|proves? (?:that )?|means (?:that )?|shows (?:that )?|therefore)\s*(?:[0-9]+\s*)?(?:(?:该帧|这一帧|该拍|这一拍|该回调|整个帧|the (?:whole |entire )?(?:frame|callback))\s*)?(?:没有执行完就(?:交棒|中止)|(?:被(?:整体|整拍|完全)?跳过)|提前中止|未执行(?:绘制|回调)|整帧被丢弃|never (?:ran|executed)|was (?:aborted|discarded|entirely skipped))`)
	frameAnswerIOCause          = regexp.MustCompile(`(?i)(?:丢帧|掉帧|超时)(?:的)?(?:主因|根因)(?:是|为|来自)(?:帧前的?|主线程的?|明确的?)*\s*(?:I/O|IO)\s*(?:类)?等待|(?:root|primary) cause (?:of the (?:jank|dropped frame) )?(?:is|was) (?:pre-frame )?I/O wait`)
	frameAnswerIOFull           = regexp.MustCompile(`(?i)(?:I/O|IO)\s*(?:类)?等待(?:已|完全)?占满(?:了)?(?:判定|分析)?窗口|I/O wait (?:filled|occupied) the (?:entire|whole) (?:analysis )?window`)
	frameAnswerSameD            = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*(?:ms|毫秒)\s*[，,]?\s*(?:与|和)\s*(?:I/O|IO)\s*(?:分类)?(?:里|中|内)?的?\s*D\s*(?:态)?(?:分量|区间|时长|总量)(?:相)?(?:吻合|一致|相等)`)
	frameAnswerExactRunning     = regexp.MustCompile(`(?i)(?:运行|running)(?:时间|时长|共计|合计|总计|共| time| duration)?[ :：|为]*$`)
	frameAnswerRunningAfter     = regexp.MustCompile(`(?i)(?:闭(?:环)?(?:帧(?:区间)?|区间)内|帧区间内|帧内)\s*(?:主线程|目标线程)?\s*([0-9]+(?:\.[0-9]+)?)\s*(?:ms|毫秒)\s*(?:在跑\s*CPU|在\s*CPU\s*(?:上)?运行|用于\s*CPU\s*运行)`)
	frameAnswerNoJank           = regexp.MustCompile(`(?i)(?:没有|无|未见)(?:任何)?(?:证据表明(?:这(?:一)?帧|它)?是|观测到|记录到)(?:发生)?(?:丢帧|卡顿)|(?:no (?:recorded )?jank|no evidence of jank)`)
	frameAnswerQualification    = regexp.MustCompile(`(?i)(?:不能|无法|不足以|并非|不能断言|尚未|未经|不能证明|不代表|不表示|不能认定|未证明|不能确定|不确定|是否|未必|可能|does not|cannot|whether|unclear|unproven)[^，。,.；;]{0,10}$`)
)

func checkWorkbenchFrameAnswer(doc *types.AnswerDocumentV2, frame *types.WorkbenchFrameResult, ctx *types.BusContext) error {
	var problems []string
	var targetCap, baselineCap float64
	var markedD []float64
	for _, side := range []*types.WorkbenchFrameSide{&frame.Target, frame.Baseline} {
		if side == nil || side.Frame == nil || (side == frame.Baseline && (frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified)) {
			continue
		}
		ms := float64(side.Frame.EndNS-side.Frame.StartNS) / 1e6
		if side == &frame.Target {
			targetCap = ms
		} else {
			baselineCap = ms
		}
		if d := side.IOIntervalBreakdown(); d != nil && d.Coverage == "complete" {
			markedD = append(markedD, float64(d.MarkedDNS)/1e6)
		}
	}
	for _, block := range doc.Blocks {
		if block.SystemGeneratedKind != "" {
			continue
		}
		texts := []string{block.Text}
		for _, item := range block.Items {
			texts = append(texts, item.Label+" "+item.Text+" "+strings.Join(item.Cells, " "))
			if len(block.Columns) == len(item.Cells)+1 {
				for i, cell := range item.Cells {
					texts = append(texts, block.Columns[i+1]+" "+item.Label+" "+cell)
				}
			}
		}
		for _, text := range texts {
			text = strings.ReplaceAll(text, "**", "")
			for _, sentence := range pairedLockWaitSentence.Split(text, -1) {
				frameCap := max(targetCap, baselineCap)
				baseline := strings.Contains(sentence, "基线") || strings.Contains(sentence, "基准") || strings.Contains(strings.ToLower(sentence), "baseline")
				target := strings.Contains(sentence, "目标") || strings.Contains(strings.ToLower(sentence), "target")
				if conflict := workbenchIRQTotalConflict(sentence, target, baseline, frame); conflict != "" {
					problems = append(problems, fmt.Sprintf("block %q: %s", block.ID, conflict))
				}
				if target && !baseline {
					frameCap = targetCap
				} else if baseline && !target {
					frameCap = baselineCap
				}
				for _, m := range frameAnswerClosedState.FindAllStringSubmatchIndex(sentence, -1) {
					raw := sentence[m[2]:m[3]]
					v, _ := strconv.ParseFloat(raw, 64)
					if frameCap > 0 && v > frameCap+frameAnswerRounding(raw) && !frameAnswerQualification.MatchString(sentence[:m[0]]) && !frameAnswerWiderAttribution.MatchString(sentence[m[1]:]) {
						problems = append(problems, fmt.Sprintf("block %q: %q exceeds the selected closed invocation bound (%.3f ms). Name the actual query window wherever you report this number, including the lead.", block.ID, sentence[m[0]:m[1]], frameCap))
					}
					if frameAnswerExactRunning.MatchString(sentence[m[0]:m[2]]) && !(baseline && target) &&
						!frameAnswerQualification.MatchString(sentence[:m[0]]) && !frameAnswerWiderAttribution.MatchString(sentence[m[1]:]) {
						side := &frame.Target
						if baseline {
							side = frame.Baseline
						}
						if side != nil && side.ClosedRunningNS != nil && math.Abs(v-float64(*side.ClosedRunningNS)/1e6) > frameAnswerRounding(raw) {
							problems = append(problems, fmt.Sprintf("block %q: exact doFrame running is %.3f ms; keep wider onVsync-accounting values in their measured window.", block.ID, float64(*side.ClosedRunningNS)/1e6))
						}
					}
				}
				for _, m := range frameAnswerRunningAfter.FindAllStringSubmatchIndex(sentence, -1) {
					if baseline && target || frameAnswerQualification.MatchString(sentence[:m[0]]) || frameAnswerWiderAttribution.MatchString(sentence[m[1]:]) {
						continue
					}
					side := &frame.Target
					if baseline {
						side = frame.Baseline
					}
					if side != nil && side.ClosedRunningNS != nil {
						raw := sentence[m[2]:m[3]]
						v, _ := strconv.ParseFloat(raw, 64)
						if math.Abs(v-float64(*side.ClosedRunningNS)/1e6) > frameAnswerRounding(raw) {
							problems = append(problems, fmt.Sprintf("block %q: exact doFrame running is %.3f ms; use that value for the closed callback.", block.ID, float64(*side.ClosedRunningNS)/1e6))
						}
					}
				}
				if frame.Target.JankEvent != nil && !baseline && frameAnswerNoJank.MatchString(sentence) {
					problems = append(problems, fmt.Sprintf("block %q: acknowledge recorded jank_event_sync at L%d and distinguish its presence from the unresolved presentation outcome or root cause.", block.ID, frame.Target.JankEvent.Line))
				}
				for _, m := range frameAnswerResyncInference.FindAllStringIndex(sentence, -1) {
					premise := strings.ToLower(sentence[:m[0]])
					if i := strings.LastIndex(premise, ". "); i >= 0 {
						premise = premise[i+2:]
					}
					marker := max(strings.LastIndex(premise, "resync"), strings.LastIndex(premise, "重同步"))
					negatesInference := slices.ContainsFunc([]string{"未", "未能", "没有", "不", "did not"}, func(negative string) bool {
						return strings.HasSuffix(strings.TrimSpace(premise), negative)
					})
					if marker < 0 || negatesInference || frameAnswerQualification.MatchString(premise) {
						continue
					}
					// A separate abort/drop endpoint offered as the premise goes
					// through the usual evidence checks, not this marker-only rule.
					separate := slices.ContainsFunc([]string{"取消事件", "中止事件", "丢弃事件", "呈现回执", "abort event", "drop event", "presentation receipt"}, func(endpoint string) bool {
						return strings.Contains(premise[marker:], endpoint)
					})
					if !separate {
						problems = append(problems, fmt.Sprintf("block %q: %q does not follow from a timing resync. Report the new timing target and separately observed work after that marker. Callback abortion and failure to present a buffer require their own linked evidence.", block.ID, sentence[m[0]:m[1]]))
					}
				}
				if m := frameAnswerSameD.FindStringSubmatch(sentence); len(m) > 0 && len(markedD) > 0 {
					v, _ := strconv.ParseFloat(m[1], 64)
					if !slices.ContainsFunc(markedD, func(ms float64) bool { return math.Abs(v-ms) <= frameAnswerRounding(m[1]) }) {
						problems = append(problems, fmt.Sprintf("block %q: %q equates a scheduler occurrence total with a different measured population. Report the associated iowait-D values %v ms independently.", block.ID, m[0], markedD))
					}
				}
				if m := frameAnswerIOFull.FindString(sentence); m != "" && !frameAnswerQualification.MatchString(strings.SplitN(sentence, m, 2)[0]) {
					side := &frame.Target
					if baseline && !target {
						side = frame.Baseline
					}
					if d := side.IOIntervalBreakdown(); d != nil && d.Coverage == "complete" && d.TotalNS < d.EndNS-d.StartNS {
						problems = append(problems, fmt.Sprintf("block %q: %q conflicts with measured I/O occupancy: %.3f of %.3f ms.", block.ID, m, float64(d.TotalNS)/1e6, float64(d.EndNS-d.StartNS)/1e6))
					}
				}
				if m := frameAnswerIOCause.FindString(sentence); m != "" && !frameAnswerQualification.MatchString(strings.SplitN(sentence, m, 2)[0]) {
					linked := slices.ContainsFunc(frame.Candidates, func(c types.WorkbenchFrameCandidate) bool {
						return c.Mechanism == "io_blocking" && c.CriticalPath
					})
					view := types.BuildAnswerSemanticViewForBusContext(ctx)
					if !linked && (view == nil || !view.TraceCausalClaimContract.Allows(types.TraceCausalClaimTypedFrame)) {
						problems = append(problems, fmt.Sprintf("block %q: %q asserts causal impact or full-window occupancy without the corresponding frame dependency. Lead with observed I/O time over its window and its established overlap. Leave frame impact unresolved.", block.ID, m))
					}
				}
			}
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("selected frame evidence: %s", strings.Join(problems, " "))
	}
	return nil
}

func frameAnswerRounding(number string) float64 {
	_, decimals, _ := strings.Cut(number, ".")
	return 0.5*math.Pow10(-len(decimals)) + 1e-6
}

const frameIRQSleepClass = `(?:被\s*)?IRQ\s*(?:唤醒的?\s*(?:短\s*)?S\s*(?:段|态)?|[- ]woken\s+S(?:\s+sleep)?)`

var frameAnswerIRQTotal = regexp.MustCompile(`(?i)(?:(?:其余|剩余|余下|剩下|总计|合计|总|the remaining)\s*([0-9]+(?:\.[0-9]+)?)\s*(?:ms|毫秒)\s*(?:的?\s*I/?O\s*分类时间)?\s*(?:全部|全|都|均)?\s*(?:来自|属于|归于|归入|归|是|为|comes? from|is|was)\s*` + frameIRQSleepClass + `|` + frameIRQSleepClass + `\s*(?:的)?(?:全窗)?(?:总量|总时长|总计|合计|共计|in total|total)\s*(?:为|是|达|is|was|[:：])?\s*([0-9]+(?:\.[0-9]+)?)\s*(?:ms|毫秒))`)

var frameAnswerIRQSubset = regexp.MustCompile(`(?i)(?:[a-z][\w:/.-]*[-/][\w:/.-]+|irq\s*\d+)\s*的\s*$|(?:唤醒者|waker)\s*[:：=]?\s*[\w:/.-]+|(?:单个|某个|该)\s*(?:IRQ\s*)?唤醒者|单一来源|单段|最长一段|子窗|窄窗|微窗|局部窗|subwindow|single (?:waker|interval)|未(?:经|获)?(?:验证|证实|确认)|待证|待核实|unconfirmed`)

// The IRQ-woken S total can be compared only against complete coverage of
// the selected side. A subtotal for a named waker or narrower window is a
// different measurement. When the side is implicit, reject only a value that
// disagrees with every possible measured side.
func workbenchIRQTotalConflict(sentence string, target, baseline bool, frame *types.WorkbenchFrameResult) string {
	match := frameAnswerIRQTotal.FindStringSubmatchIndex(sentence)
	if match == nil || frameAnswerQualification.MatchString(sentence[:match[0]]) || frameAnswerIRQSubset.MatchString(sentence[:match[0]]) {
		return ""
	}
	after := sentence[match[1]:]
	if i := strings.Index(after, "其中"); i >= 0 {
		after = after[:i]
	}
	if frameAnswerIRQSubset.MatchString(after) {
		return ""
	}
	num := match[2:4]
	if num[0] < 0 {
		num = match[4:6]
	}
	raw := sentence[num[0]:num[1]]
	value, _ := strconv.ParseFloat(raw, 64)
	var expected []string
	for _, side := range []*types.WorkbenchFrameSide{&frame.Target, frame.Baseline} {
		if side == nil || target && !baseline && side == frame.Baseline || baseline && !target && side != frame.Baseline {
			continue
		}
		d := side.IOIntervalBreakdown()
		if d == nil || d.Coverage != "complete" || side == frame.Baseline && (frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified) {
			return ""
		}
		amount := float64(d.IRQSleepNS) / 1e6
		if math.Abs(value-amount) <= frameAnswerRounding(raw) {
			return ""
		}
		expected = append(expected, fmt.Sprintf("TID %d [%.6f, %.6f) s = %.3f ms", d.TID, float64(d.StartNS)/1e9, float64(d.EndNS)/1e9, amount))
	}
	if len(expected) == 0 {
		return ""
	}
	return fmt.Sprintf("%q conflicts with measured IRQ-woken S totals: %s. Use the matched S intervals. The generic scheduler D/I/O roster cannot be subtracted from classified I/O.", sentence[match[0]:match[1]], strings.Join(expected, "; "))
}
