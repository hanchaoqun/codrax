package tool

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

type frameLocalCost struct {
	kind    string
	label   string
	terms   []string
	frameID int
	tid     int64
	window  types.WorkbenchFrameRange
	ns      int64
}

func (c frameLocalCost) String() string {
	return fmt.Sprintf("Frame %d, TID %d, measurement window [%.9f, %.9f) s: %s %.3f ms. Keep this measurement scoped to its own window; it is not a frame-to-frame regression by itself.", c.frameID, c.tid, float64(c.window.StartNS)/1e9, float64(c.window.EndNS)/1e9, c.label, float64(c.ns)/1e6)
}

type savedWorkbenchCauses struct {
	Window      types.WorkbenchFrameRange `json:"window"`
	EvidenceRef string                    `json:"evidence_ref"`
	Conclusions []struct {
		ID           string `json:"root_cause_id"`
		Title        string `json:"root_cause"`
		Status       string `json:"status"`
		Rank         int    `json:"rank"`
		EvidenceRef  string `json:"evidence_ref"`
		RootCauseRef string `json:"root_cause_ref"`
		State        string `json:"scheduler_state"`
		Function     string `json:"function"`
		Primary      string `json:"primary_function"`
		TID          int64  `json:"thread_id"`
		ImpactNS     int64  `json:"impact_duration_ns"`
		Dependency   struct {
			Name string `json:"blocker_name"`
			TID  int64  `json:"blocker_tid"`
			Wait int64  `json:"observed_wait_ns"`
		} `json:"saved_sleep_dependency"`
	} `json:"conclusions"`
}

func workbenchFrameSavedCauses(side *types.WorkbenchFrameSide) savedWorkbenchCauses {
	var scoped savedWorkbenchCauses
	if raw := side.Facts["local_causes_by_window"]; len(raw) > 0 {
		if json.Unmarshal(raw, &scoped) == nil {
			return scoped
		}
	} else if side.Window != nil {
		scoped.Window = side.Window.WorkbenchFrameRange
		if json.Unmarshal(side.Facts["conclusions"], &scoped.Conclusions) == nil {
			return scoped
		}
	}
	return savedWorkbenchCauses{}
}

func workbenchFrameLocalCosts(frame *types.WorkbenchFrameResult) []frameLocalCost {
	var costs []frameLocalCost
	for _, side := range []*types.WorkbenchFrameSide{&frame.Target, frame.Baseline} {
		if side == nil || side.Frame == nil || (side == &frame.Target && !frame.Selection.Target.Verified) ||
			(side == frame.Baseline && (frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified)) {
			continue
		}
		scoped := workbenchFrameSavedCauses(side)
		for _, c := range scoped.Conclusions {
			if c.Status != "supported" || c.ImpactNS <= 0 {
				continue
			}
			cost := frameLocalCost{kind: c.ID, frameID: int(side.Frame.ID), tid: c.TID, window: scoped.Window, ns: c.ImpactNS}
			switch c.ID {
			case "function_load":
				name := c.Function
				if name == "" {
					name = c.Primary
				}
				if name == "" || c.State != "running" {
					continue
				}
				cost.label = name + " measured Running CPU"
				cost.terms = []string{strings.ToLower(name)}
			case "io_blocking":
				cost.label = "I/O-classified wait (request or device identity is a separate question)"
				cost.terms = []string{"io", "i/o", "i／o", "输入输出"}
			case "sleep_dependency":
				dep := c.Dependency
				if dep.Name == "" || dep.TID <= 0 || dep.Wait <= 0 {
					continue
				}
				cost.label = fmt.Sprintf("wait segment associated with %s (TID %d); a specific lock or completion dependency requires separate endpoints; observed wait", dep.Name, dep.TID)
				cost.terms = []string{strings.ToLower(dep.Name), strconv.FormatInt(dep.TID, 10)}
				cost.ns = dep.Wait
			default:
				continue
			}
			costs = append(costs, cost)
		}
	}
	return costs
}

var frameWrittenMilliseconds = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*(?:ms\b|毫秒)`)

func (c frameLocalCost) writtenIn(text string) bool {
	lower := strings.ToLower(text)
	if !slices.ContainsFunc(c.terms, func(term string) bool { return strings.Contains(lower, term) }) {
		return false
	}
	for _, m := range frameWrittenMilliseconds.FindAllStringSubmatch(text, -1) {
		v, _ := strconv.ParseFloat(m[1], 64)
		if math.Abs(v-float64(c.ns)/1e6) <= frameAnswerRounding(m[1])+1e-9 {
			return true
		}
	}
	return false
}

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

// A closed callback has the same endpoints on both sides even when the two
// wider jank windows use different anchors. Its elapsed time is a phase cost.
func frameCallbackComparison(frame *types.WorkbenchFrameResult) (frameBusinessComparison, bool) {
	b := frame.Baseline
	if b == nil || frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified ||
		(frame.Comparison != "descriptive" && frame.Comparison != "attribution_allowed") {
		return frameBusinessComparison{}, false
	}
	t, r := frame.Target.Frame, b.Frame
	if t == nil || r == nil || t.EndNS <= t.StartNS || r.EndNS <= r.StartNS {
		return frameBusinessComparison{}, false
	}
	return frameBusinessComparison{"doFrame callback elapsed", t.EndNS - t.StartNS, r.EndNS - r.StartNS}, true
}

func leadingClosedPhase(frame *types.WorkbenchFrameResult, callback frameBusinessComparison) (frameBusinessComparison, bool) {
	if callback.target == callback.baseline {
		return frameBusinessComparison{}, false
	}
	var best frameBusinessComparison
	var largest int64
	for _, name := range slices.Sorted(maps.Keys(frame.Target.ClosedPhaseWallNS)) {
		b, ok := frame.Baseline.ClosedPhaseWallNS[name]
		if !ok {
			continue
		}
		t := frame.Target.ClosedPhaseWallNS[name]
		excess := t - b
		if callback.target < callback.baseline {
			excess = -excess
		}
		if excess > largest {
			best, largest = frameBusinessComparison{name, t, b}, excess
		}
	}
	return best, largest > 0
}

// Both agents start from the same measured operands. The independent jank
// window and the windows used to form a pair can have different anchors.
func WorkbenchFramePairFocus(frame *types.WorkbenchFrameResult) string {
	callback, ok := frameCallbackComparison(frame)
	if !ok || !frame.Selection.Target.Verified {
		return ""
	}
	var b strings.Builder
	fmt.Fprintln(&b, "Aligned closed callbacks (elapsed wall time):", callback.String())
	if stage, ok := leadingClosedPhase(frame, callback); ok {
		fmt.Fprintln(&b, "Largest aligned named phase in the direction of the callback difference, inclusive marker wall time (overlapping subphases cannot be added):", stage.String())
		target, targetOK := frame.Target.ClosedPhaseWindows[stage.symbol]
		baseline, baselineOK := frame.Baseline.ClosedPhaseWindows[stage.symbol]
		if targetOK && baselineOK {
			fmt.Fprintf(&b, "The phase is already closed on both sides. For missing CPU/wait evidence, query these exact phase windows directly; no marker search is needed. Target TID %d [%.9f, %.9f) s; reference TID %d [%.9f, %.9f) s.\n",
				frame.Target.Frame.TID, float64(target.StartNS)/1e9, float64(target.EndNS)/1e9,
				frame.Baseline.Frame.TID, float64(baseline.StartNS)/1e9, float64(baseline.EndNS)/1e9)
		}
	} else {
		fmt.Fprintln(&b, "No named callback substage with a measured difference in that direction on both sides.")
	}
	for _, entry := range []struct {
		role string
		side *types.WorkbenchFrameSide
	}{{"target", &frame.Target}, {"reference", frame.Baseline}, {"paired target", frame.PairedTarget}} {
		if entry.side == nil || entry.side.Frame == nil {
			continue
		}
		s := entry.side
		fmt.Fprintf(&b, "%s TID %d doFrame [%.9f, %.9f) s", entry.role, s.Frame.TID, float64(s.Frame.StartNS)/1e9, float64(s.Frame.EndNS)/1e9)
		if w := s.Window; w != nil {
			fmt.Fprintf(&b, "; %s [%.9f, %.9f) s = %.3f ms", w.Rule, float64(w.StartNS)/1e9, float64(w.EndNS)/1e9, float64(w.EndNS-w.StartNS)/1e6)
		}
		fmt.Fprintln(&b)
	}
	if x, y := frame.Target.ClosedRunningNS, frame.Baseline.ClosedRunningNS; x != nil && y != nil {
		fmt.Fprintln(&b, (frameBusinessComparison{"doFrame main-thread Running", *x, *y}).String())
	}
	target := &frame.Target
	if frame.PairedTarget != nil {
		target = frame.PairedTarget
	}
	if t, r := target.Window, frame.Baseline.Window; t != nil && r != nil && t.Rule == r.Rule && t.Rule != "" {
		for _, key := range slices.Sorted(maps.Keys(frame.Deltas)) {
			d := frame.Deltas[key]
			if d.BaselineStatus == "measured" {
				fmt.Fprintln(&b, "Paired windows only:", (frameBusinessComparison{t.Rule + " " + key + " (" + d.Caliber + ")", d.TargetNS, d.BaselineNS}).String())
			}
		}
	}
	for _, row := range frameBusinessComparisons(frame) {
		fmt.Fprintln(&b, "Matched symbol, exclusive CPU:", row.String())
	}
	if frame.PairedPriority != nil {
		fmt.Fprintln(&b, workbenchPairedPriorityEvidence(frame.PairedPriority))
	}
	for _, cause := range frame.PairedDifferences {
		fmt.Fprintf(&b, "Paired %s (%s), %s: target %.3f ms, baseline %.3f ms (%s), state increased %.3f ms, attributed impact %.3f ms (%s).\n",
			cause.Mechanism, cause.State, cause.Target.Identity, float64(cause.Target.AmountNS)/1e6, float64(cause.Baseline.AmountNS)/1e6, cause.BaselineStatus,
			float64(cause.StateDeltaNS)/1e6, float64(cause.ImpactNS)/1e6, cause.ImpactKind)
	}
	for _, cost := range workbenchFrameLocalCosts(frame) {
		fmt.Fprintln(&b, cost.String())
	}
	b.WriteString(WorkbenchFrameSupplyEvidence(frame))
	return b.String()
}

// Project measured facts omitted from a paired lead without replacing its
// authored interpretation. Contradictions still go through normal validation.
func retainPairedFrameLead(doc *types.AnswerDocumentV2, frame *types.WorkbenchFrameResult, zh bool) {
	findings := frameSupplyStatements(frame)
	// Single and paired frames carry the same measured context. Only an
	// exact previous rendering suppresses re-insertion on a patch retry.
	var overlaps []string
	for _, f := range findings {
		if f.overlapEN == "" {
			continue
		}
		line := f.overlapEN + "."
		if zh {
			line = f.text + "。"
		}
		if !slices.Contains(overlaps, line) {
			overlaps = append(overlaps, line)
		}
	}
	if len(overlaps) != 0 {
		note := "These overlaps do not establish the cause or time recoverable."
		if zh {
			note = "仅凭这些重叠不能断定卡顿原因或可节省的时长。"
		}
		paragraph := strings.Join(append(overlaps, note), " ")
		for i := range doc.Blocks {
			block := &doc.Blocks[i]
			if block.SystemGeneratedKind == "" && strings.TrimSpace(block.Text) != "" {
				if !strings.Contains(block.Text, paragraph) {
					block.Text += "\n\n" + paragraph
				}
				break
			}
		}
	}
	row, ok := frameCallbackComparison(frame)
	if !ok {
		return
	}
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if block.SystemGeneratedKind != "" || strings.TrimSpace(block.Text) == "" {
			continue
		}
		lead, rest, more := strings.Cut(block.Text, "\n\n")
		text := strings.ToLower(lead)
		parts := []string{lead}
		for _, c := range workbenchFrameLocalCosts(frame) {
			if c.frameID != int(frame.Target.Frame.ID) || c.tid != int64(frame.Target.Frame.TID) || c.writtenIn(lead) {
				continue
			}
			if !zh {
				parts = append(parts, c.String())
				continue
			}
			label := c.terms[0] + " 的 CPU 运行"
			switch c.kind {
			case "io_blocking":
				label = "归类为 I/O 的等待"
			case "sleep_dependency":
				label = "与 " + c.terms[0] + "（TID " + c.terms[1] + "）关联的等待"
			}
			parts = append(parts, fmt.Sprintf("目标主线程在 [%.6f, %.6f) s 内，%s为 %.3f ms。", float64(c.window.StartNS)/1e9, float64(c.window.EndNS)/1e9, label, float64(c.ns)/1e6))
			if c.kind == "sleep_dependency" {
				parts = append(parts, "唤醒端点定位了关联线程，具体阻塞资源还需独立证据。")
			}
		}
		if zh {
			for _, finding := range findings {
				if finding.overlapEN == "" && finding.target && !finding.capOnly && (!finding.mentioned(text) ||
					finding.savedNS > 0 && !strings.Contains(text, fmt.Sprintf("%.3f", float64(finding.savedNS)/1e6))) {
					parts = append(parts, finding.text+"。")
				}
			}
		}
		t, b, d := fmt.Sprintf("%.3f", float64(row.target)/1e6), fmt.Sprintf("%.3f", float64(row.baseline)/1e6), fmt.Sprintf("%+.3f", float64(row.target-row.baseline)/1e6)
		if !strings.Contains(text, "doframe") || !strings.Contains(text, t) || !strings.Contains(text, b) || !strings.Contains(text, d[1:]) {
			if zh {
				parts = append(parts, fmt.Sprintf("闭合 doFrame 耗时目标 %s ms、参考 %s ms，目标减参考为 %s ms。", t, b, d))
			} else {
				parts = append(parts, row.String()+".")
			}
		}
		if stage, ok := leadingClosedPhase(frame, row); ok {
			st, sb, sd := fmt.Sprintf("%.3f", float64(stage.target)/1e6), fmt.Sprintf("%.3f", float64(stage.baseline)/1e6), fmt.Sprintf("%+.3f", float64(stage.target-stage.baseline)/1e6)
			if !strings.Contains(text, strings.ToLower(stage.symbol)) || !strings.Contains(text, st) || !strings.Contains(text, sb) || !strings.Contains(text, sd[1:]) {
				if zh {
					parts = append(parts, fmt.Sprintf("回调内同名阶段 %s 的墙钟耗时为目标 %s ms、参考 %s ms，相差 %s ms。", stage.symbol, st, sb, sd))
				} else {
					parts = append(parts, "Within the callback, measured stage wall time: "+stage.String()+".")
				}
			}
		}
		block.Text = strings.Join(parts, " ")
		if more {
			block.Text += "\n\n" + rest
		}
		return
	}
}

// WorkbenchFrameAnswerEvidence supplies the shared Finalizer with the native
// scope of independent scheduler probes and directly comparable named work.
func WorkbenchFrameAnswerEvidence(frame *types.WorkbenchFrameResult, records []types.ObservationRecord) string {
	if !frame.Selection.Target.Verified {
		return ""
	}
	var b strings.Builder
	for _, entry := range []struct {
		role string
		side *types.WorkbenchFrameSide
	}{{"target", &frame.Target}, {"baseline", frame.Baseline}} {
		if entry.side == nil || entry.side.Frame == nil ||
			(entry.side == frame.Baseline && (frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified)) {
			continue
		}
		saved := workbenchFrameSavedCauses(entry.side)
		for _, cause := range saved.Conclusions {
			if cause.Status != "supported" || cause.ID == "" || cause.ID == "unknown" || cause.ImpactNS <= 0 || !saved.Window.Valid() {
				continue
			}
			fmt.Fprintf(&b, "Saved Workbench diagnosis for %s frame %d, original window [%.9f, %.9f) s: %s (%s), reported impact %.3f ms",
				entry.role, entry.side.Frame.ID, float64(saved.Window.StartNS)/1e9, float64(saved.Window.EndNS)/1e9,
				cause.Title, cause.ID, float64(cause.ImpactNS)/1e6)
			if cause.Rank > 0 {
				fmt.Fprintf(&b, ", published rank %d", cause.Rank)
			}
			if cause.TID > 0 {
				fmt.Fprintf(&b, ", cause TID %d", cause.TID)
			}
			if ref := firstNonEmpty(cause.EvidenceRef, cause.RootCauseRef, saved.EvidenceRef); ref != "" {
				fmt.Fprintf(&b, ", evidence %s", ref)
			}
			b.WriteString(".\n")
		}
	}
	if b.Len() > 0 {
		b.WriteString("Preserve the saved supported root causes and their order when explaining each original frame. Keep independently investigated refinements and paired-window excess scoped to their own evidence.\n")
	}
	pair := WorkbenchFramePairFocus(frame)
	if pair != "" {
		b.WriteString("Use the following measured operands, named target-side local costs AND mechanisms in the FIRST prose paragraph. Give the strongest comparable substage, both callback wall times and signed difference in milliseconds (3 decimals). State the specific unresolved link. Put reference-only local costs in the comparison body.\n")
		b.WriteString(pair)
	}
	if p, t := frame.PairedTarget, &frame.Target; p != nil && p.Window != nil && t.Window != nil && p.Window.Rule != t.Window.Rule {
		fmt.Fprintf(&b, "The target has TWO distinct windows. First explain the target's original window (%.3f ms), including its main Running and observed local mechanisms. Locate the intervals relative to doFrame using their timestamps; a pre-callback interval cannot execute inside that callback. Give callback wall-time comparison separately in this opening paragraph. Keep every paired-window statistic in its OWN paragraph, labeled with its target duration %.3f ms; never attach the original duration or its main Running to that comparison.\n", float64(t.Window.EndNS-t.Window.StartNS)/1e6, float64(p.Window.EndNS-p.Window.StartNS)/1e6)
	}
	if pair == "" {
		b.WriteString(WorkbenchFrameSupplyEvidence(frame))
		for _, cost := range workbenchFrameLocalCosts(frame) {
			fmt.Fprintln(&b, "Explain this directly measured local cost in the answer prose:", cost.String())
		}
	}

	b.WriteString("\nFrame accounting for the reader-facing answer. Identify the selected frames, then explain measured occupancy in the whole analysis window. Work inside that window can precede doFrame. A candidate on another thread needs a demonstrated dependency to establish its effect. Use bounded_window_candidate if the completion schema offers this caliber. The associated, clipped iowait-D intervals and the scheduler wait-occurrence roster have different membership. Use the measured IRQ-woken S component. Subtracting generic scheduler I/O from the classified total does not reconstruct that component.\n")
	if frame.Target.Frame != nil && strings.Contains(strings.ToLower(frame.Target.Frame.Marker), "doframe") {
		b.WriteString("A Choreographer#doFrame resynced marker, when present, records a change of vsync target. Start to marker is elapsed wall time. The printed offset does not count missed refreshes. Resync alone cannot establish that the callback stopped, all drawing was skipped, or its buffer was discarded. Account for any draw or postAndWait spans observed after the marker within the same callback; establishing display outcome requires a linked presentation or drop endpoint.\n")
	}
	for _, side := range []*types.WorkbenchFrameSide{&frame.Target, frame.Baseline} {
		if side == nil || side.Frame == nil || side.Frame.EndNS <= side.Frame.StartNS || (side == frame.Baseline && (frame.Selection.Baseline == nil || !frame.Selection.Baseline.Verified)) {
			continue
		}
		a := side.Frame
		lo, hi := a.Seconds()
		w := side.Window
		cpu := side.Metrics["main.running"]
		running := cpu.ValueNS
		if cpu.Coverage != "complete" {
			running = nil
		}
		if original := side.OriginalJankWindow; original != nil {
			w, running = &original.Window, original.MainRunningNS
		}
		if w != nil && w.Rule == types.WorkbenchJankMarkerWindowRule {
			wall := w.EndNS - w.StartNS
			fmt.Fprintf(&b, "Frame %d: use the whole jank frame [%.9f, %.9f) s = %.3f ms for the conclusion, from the jank marker lookback to the end of this frame's RenderThread DrawFrame. ", a.ID, float64(w.StartNS)/1e9, float64(w.EndNS)/1e9, float64(wall)/1e6)
			if running != nil && wall > 0 {
				fmt.Fprintf(&b, "Whole-frame main-thread Running %.3f ms / %.3f ms = %.1f%%. ", float64(*running)/1e6, float64(wall)/1e6, 100*float64(*running)/float64(wall))
			}
			b.WriteString("The doFrame callback is a subinterval. Describe work before the callback as part of the whole frame when it falls inside these bounds. Name the comparison window separately if it differs.\n")
		}
		if jank := side.JankEvent; jank != nil {
			fmt.Fprintf(&b, "Frame %d/TID %d has an observed jank_event_sync marker at L%d, jank_frames=%d, event payload bounds [%.9f, %.9f) s. Acknowledge the recorded jank in the lead. The marker's count and interval describe the event, and the specific frame's presentation and upstream cause require separate evidence.\n",
				a.ID, a.TID, jank.Line, jank.Frames, float64(jank.StartNS)/1e9, float64(jank.EndNS)/1e9)
		}
		if j := side.JankEvent; j != nil && j.MarkerNS != 0 && (w == nil || w.Rule != types.WorkbenchJankMarkerWindowRule) {
			b.WriteString("Whole jank-frame accounting is unavailable. Label any measured callback or comparison window with its own bounds.\n")
		}
		if side.ClosedRunningNS != nil {
			fmt.Fprintf(&b, "Frame %d/TID %d: measured main-thread CPU running INSIDE exact doFrame [%.9f, %.9f) s is %.3f ms; invocation wall duration is %.3f ms. Use this running value only for the closed callback and keep onVsync-to-end or other wider values in their original windows.\n",
				a.ID, a.TID, lo, hi, float64(*side.ClosedRunningNS)/1e6, float64(a.EndNS-a.StartNS)/1e6)
		}
		exact := side.ClosedRunningNS != nil
		seen := make(map[string]bool)
		for _, record := range records {
			ref := record.SourceRef
			if !types.RuntimeObservationProducerIsDeterministicQuery(record.Producer) || ref.QueryTargetPID != a.TID || !ref.QueryWindowKnown ||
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
	frameAnswerCallbackScope    = regexp.MustCompile(`(?i)(闭|closed|doFrame)[^，,。；;]{0,25}$`)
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
	var narrative strings.Builder
	pendingCosts := workbenchFrameLocalCosts(frame)
	var lead string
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
		if lead == "" && strings.TrimSpace(block.Text) != "" {
			lead = strings.ToLower(strings.TrimSpace(block.Text))
			lead, _, _ = strings.Cut(lead, "\n\n")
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
			if p := frame.PairedTarget; p != nil && p.Window != nil && block.Text == text {
				d := frame.Deltas["main.running"]
				if d.BaselineStatus == "measured" {
					diff := fmt.Sprintf("%.3f", math.Abs(float64(d.TargetNS-d.BaselineNS)/1e6))
					if w := frame.Target.Window; w != nil && w.Rule != p.Window.Rule && strings.Contains(text, fmt.Sprintf("%.3f", float64(d.TargetNS)/1e6)) {
						pairedMS := fmt.Sprintf("%.3f", float64(p.Window.EndNS-p.Window.StartNS)/1e6)
						originalMS := fmt.Sprintf("%.3f", float64(w.EndNS-w.StartNS)/1e6)
						for _, paragraph := range strings.Split(text, "\n\n") {
							if strings.Contains(paragraph, fmt.Sprintf("%.3f", float64(d.TargetNS)/1e6)) && (!strings.Contains(paragraph, pairedMS) || originalMS != pairedMS && strings.Contains(paragraph, originalMS)) {
								problems = append(problems, fmt.Sprintf("block %q: Separate the paired Running comparison into its own paragraph and state its measured target window length %s ms there. Remove original-window durations and states from that paragraph.", block.ID, pairedMS))
							}
						}
					}
					for _, sentence := range strings.FieldsFunc(text, func(r rune) bool { return r == '。' || r == '\n' || r == '；' }) {
						if strings.Contains(sentence, diff+" ms") && (strings.Contains(strings.ToLower(sentence), "running") || strings.Contains(sentence, "运行")) &&
							(!strings.Contains(sentence, fmt.Sprintf("%.3f", float64(d.TargetNS)/1e6)) || !strings.Contains(sentence, fmt.Sprintf("%.3f", float64(d.BaselineNS)/1e6))) {
							problems = append(problems, fmt.Sprintf("block %q: A paired Running difference must keep both matched-window operands in the same sentence: %s, target %.3f ms minus baseline %.3f ms = %+.3f ms. The original jank window is a separate population.", block.ID, p.Window.Rule, float64(d.TargetNS)/1e6, float64(d.BaselineNS)/1e6, float64(d.TargetNS-d.BaselineNS)/1e6))
						}
					}
				}
			}
			pendingCosts = slices.DeleteFunc(pendingCosts, func(cost frameLocalCost) bool { return cost.writtenIn(text) })
			narrative.WriteString(strings.ToLower(text))
			narrative.WriteByte('\n')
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
				measuredSide := &frame.Target
				if baseline && !target {
					measuredSide = frame.Baseline
				}
				stateScope := func(prefix string) (float64, *int64, string) {
					if measuredSide == nil {
						return frameCap, nil, "doFrame"
					}
					if original := measuredSide.OriginalJankWindow; original != nil && !frameAnswerCallbackScope.MatchString(prefix) {
						return float64(original.Window.EndNS-original.Window.StartNS) / 1e6, original.MainRunningNS, "whole jank frame"
					}
					if w := measuredSide.Window; w != nil && w.Rule == types.WorkbenchJankMarkerWindowRule && !frameAnswerCallbackScope.MatchString(prefix) {
						cpu := measuredSide.Metrics["main.running"]
						var running *int64
						if cpu.Coverage == "complete" {
							running = cpu.ValueNS
						}
						return float64(w.EndNS-w.StartNS) / 1e6, running, "whole jank frame"
					}
					return frameCap, measuredSide.ClosedRunningNS, "doFrame"
				}
				for _, m := range frameAnswerClosedState.FindAllStringSubmatchIndex(sentence, -1) {
					frameCap, running, scope := stateScope(sentence[:m[2]])
					raw := sentence[m[2]:m[3]]
					v, _ := strconv.ParseFloat(raw, 64)
					if frameCap > 0 && v > frameCap+frameAnswerRounding(raw) && !frameAnswerQualification.MatchString(sentence[:m[0]]) && !frameAnswerWiderAttribution.MatchString(sentence[m[1]:]) {
						problems = append(problems, fmt.Sprintf("block %q: %q exceeds the selected %s bound (%.3f ms). Name the actual query window wherever you report this number, including the lead.", block.ID, sentence[m[0]:m[1]], scope, frameCap))
					}
					if frameAnswerExactRunning.MatchString(sentence[m[0]:m[2]]) && !(baseline && target) &&
						!frameAnswerQualification.MatchString(sentence[:m[0]]) && !frameAnswerWiderAttribution.MatchString(sentence[m[1]:]) {
						if running != nil && math.Abs(v-float64(*running)/1e6) > frameAnswerRounding(raw) {
							problems = append(problems, fmt.Sprintf("block %q: exact %s running is %.3f ms; use that value for this scope.", block.ID, scope, float64(*running)/1e6))
						}
					}
				}
				for _, m := range frameAnswerRunningAfter.FindAllStringSubmatchIndex(sentence, -1) {
					if baseline && target || frameAnswerQualification.MatchString(sentence[:m[0]]) || frameAnswerWiderAttribution.MatchString(sentence[m[1]:]) {
						continue
					}
					_, running, scope := stateScope(sentence[:m[2]])
					if running != nil {
						raw := sentence[m[2]:m[3]]
						v, _ := strconv.ParseFloat(raw, 64)
						if math.Abs(v-float64(*running)/1e6) > frameAnswerRounding(raw) {
							problems = append(problems, fmt.Sprintf("block %q: exact %s running is %.3f ms; use that value for this scope.", block.ID, scope, float64(*running)/1e6))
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
	for _, cost := range pendingCosts {
		problems = append(problems, "Include the measured local cost and its duration on its stated window: "+cost.String())
	}
	if row, ok := frameCallbackComparison(frame); ok {
		if p, t := frame.PairedTarget, &frame.Target; p != nil && p.Window != nil && t.Window != nil && p.Window.Rule != t.Window.Rule {
			if running := t.Metrics["main.running"]; running.ValueNS != nil && running.Coverage == "complete" && !strings.Contains(lead, fmt.Sprintf("%.3f", float64(*running.ValueNS)/1e6)) {
				problems = append(problems, fmt.Sprintf("First explain why the target's original %.3f ms frame window was long: its own main Running was %.3f ms. Locate its observed supply intervals before/inside/after the callback using timestamps. Then give the measured doFrame difference independently.", float64(t.Window.EndNS-t.Window.StartNS)/1e6, float64(*running.ValueNS)/1e6))
			}
		}
		if !strings.Contains(lead, "doframe") || !slices.ContainsFunc([]string{"毫秒", "ms"}, func(unit string) bool { return strings.Contains(lead, unit) }) ||
			!strings.Contains(lead, fmt.Sprintf("%.3f", math.Abs(float64(row.target-row.baseline)/1e6))) ||
			!strings.Contains(lead, fmt.Sprintf("%.3f", float64(row.target)/1e6)) || !strings.Contains(lead, fmt.Sprintf("%.3f", float64(row.baseline)/1e6)) {
			problems = append(problems, "In the opening paragraph state the measured callback wall times and their signed difference (3 decimals): "+row.String())
		}
		for _, c := range workbenchFrameLocalCosts(frame) {
			if c.frameID == int(frame.Target.Frame.ID) && c.tid == int64(frame.Target.Frame.TID) && !slices.ContainsFunc(c.terms, func(s string) bool { return strings.Contains(lead, s) }) {
				problems = append(problems, "Name this measured target-side local mechanism in the opening paragraph, with its window clear: "+c.String())
			}
		}
	}
	for _, finding := range frameSupplyStatements(frame) {
		if finding.overlapEN != "" {
			continue
		}
		if finding.target && finding.atCap && (frameSupplyDeniedJoin.MatchString(narrative.String()) || frameSupplyDeniedObservedBinding.MatchString(narrative.String())) {
			problems = append(problems, "Correct the denial of target-thread overlap. Cite this measured Running interval at the policy cap: "+finding.text+". Only the upstream trigger or counterfactual frame latency can be open.")
			break
		}
		if finding.target && !finding.capOnly && !finding.mentioned(lead) {
			problems = append(problems, "Name this local mechanism in the FIRST prose paragraph, even when its contribution is secondary: "+finding.text)
		} else if finding.target && !finding.mentioned(narrative.String()) {
			problems = append(problems, "Explain the directly observed local CPU mechanism and its recorded type: "+finding.text+". Keep the modeled contribution separate from wall-clock impact.")
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("selected frame evidence: %s", strings.Join(slices.Compact(problems), "\n"))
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
