package tool

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func renderRequiredPairedLockWaits(e *types.TraceFrameComparisonEvidence) string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	for _, pair := range e.LockWaits {
		if pair.DeltaMs == nil {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("## Required native lock-wait comparisons\n\n" +
				"Use these matched waiter-side scheduler measurements for actual lock waiting in the principal answer. " +
				"A priority_inversion_runnable_wait candidate's effective attribution is a different metric and cannot bound or replace actual lock wait. " +
				"Actual lock wait is already included in the frame thread's scheduler-state account. Compare the matched wait delta with the frame delta to show its scale; do not attribute the remaining frame delta to a cause by subtraction. " +
				"Holder identity can remain unresolved while wait is measured; label wakeup-edge holder evidence as a candidate. When comparing counterpart states, use the per-side values below; a delta is not a side value and D-state already includes the I/O subset.\n")
		}
		totals := [2]float64{}
		var witnesses [2][]string
		for i, side := range [][]types.TraceFrameLockWait{pair.Baseline, pair.Current} {
			for _, wait := range side {
				totals[i] += *wait.WaitMs
				ref := fmt.Sprintf("TID %d marker lines %d–%d", wait.WaiterTID, wait.Span.LineStart, wait.Span.LineEnd)
				for _, interval := range wait.Blocked {
					ref += fmt.Sprintf(", blocked interval %.6f–%.6f s, start/end lines %d–%d", interval.StartTs, interval.EndTs, interval.LineStart, interval.LineEnd)
				}
				if holder := wait.Holder; holder != nil {
					ref += fmt.Sprintf(", counterpart %s/%d (%s)", holder.Comm, holder.TID, holder.Source)
					if holder.WakeupLine > 0 {
						ref += fmt.Sprintf(", actual wakeup line %d", holder.WakeupLine)
					}
					ref += fmt.Sprintf(", counterpart in this wait window: running %.3f ms, runnable %.3f ms, sleep %.3f ms, D-state %.3f ms (scheduler-marked I/O subset %.3f ms)",
						holder.RunningMs, holder.RunnableMs, holder.SleepMs, holder.DStateMs, holder.IOWaitMs)
				}
				witnesses[i] = append(witnesses[i], ref)
			}
		}
		fmt.Fprintf(&b, "- %s: baseline actual wait %.3f ms (%s); current actual wait %.3f ms (%s); target minus baseline %+.3f ms.\n",
			strings.Join(pair.Path, " / "), totals[0], strings.Join(witnesses[0], "; "), totals[1], strings.Join(witnesses[1], "; "), *pair.DeltaMs)
		if states := pair.HolderStateDelta; states != nil {
			fmt.Fprintf(&b, "  Counterpart state changes (target minus baseline, both during their own wait): running %+.3f ms; runnable %+.3f ms; sleep %+.3f ms; D-state including I/O %+.3f ms; scheduler-marked I/O subset %+.3f ms.\n",
				states.Running, states.Runnable, states.Sleep, states.DState, states.IOWait)
		}
	}
	if b.Len() > 0 {
		for _, state := range e.States {
			if state.Metric == "thread.scheduler_marked_io_wait_wall_time" && state.Delta != nil {
				fmt.Fprintf(&b, "Whole-frame waiter-side scheduler-marked I/O is a separate scope: baseline %.3f ms; current %.3f ms. Use the monitor interval above when describing lock waiting.\n", float64(*state.Baseline.Value)/1e6, float64(*state.Current.Value)/1e6)
			}
		}
		if additional := positiveUnpairedLockWaits(e, ""); additional > 0 {
			fmt.Fprintf(&b, "The trace also retained %d nonzero one-sided waited occurrences; this required section covers the matched wait comparison. Do not describe the matched wait as the only actual lock wait in either frame.\n", additional)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

var (
	pairedLockWaitDeltaClaim = regexp.MustCompile(`(?i)(?:锁等待(?:时间|时长)?(?:的)?(?:差值|差异|增量|增加|变化)|(?:actual |observed |monitor )?lock[- ]wait(?: time)? (?:delta|difference|increase|change))\s*(?:(?:为|是|约为|约|is|was|of|about)\s*)?(小于|低于|不足|不到|不超过|超过|大于|至少|至多|less than|under|at most|greater than|over|at least|[<>≤≥=]|<=|>=)?\s*([+−-]?[0-9]+(?:\.[0-9]+)?)\s*(?:ms\b|毫秒)`)
	pairedLockWaitDenial     = regexp.MustCompile(`(?i)(?:两侧|两帧|目标(?:侧|帧)|基线(?:侧|帧))\s*(?:都|均|也)?\s*(?:没有|无|未发现|未观测到)\s*(?:任何|实际|可量化的)?\s*(?:monitor\s*)?(?:锁等待|锁争用)|\b(?:no|zero) (?:actual |observed |monitor )?lock (?:wait(?:ing)?|contention)\s+(?:on either side|in either frame|on the target|on the baseline)`)
	pairedLockWaitExhaustive = regexp.MustCompile(`(?i)唯一(?:被|有|一条|一次|一处)?(?:实测到的|观测到的|可量化的)?(?:实际)?(?:锁等待|锁争用)|\b(?:the )?only (?:measured |observed |actual )*lock wait\b`)
	pairedLockWaitSentence   = regexp.MustCompile(`[。！!?；;\n]+`)
)

// Check explicit claims about the observed measure. Rank candidates and their
// own deltas remain valid when prose keeps their candidate scope.
func validatePairedLockWaitClaims(doc *types.AnswerDocumentV2, e *types.TraceFrameComparisonEvidence) error {
	if e == nil {
		return nil
	}
	var measured []types.TraceFrameLockWaitComparison
	for _, pair := range e.LockWaits {
		if pair.DeltaMs != nil {
			measured = append(measured, pair)
		}
	}
	if len(measured) == 0 {
		return nil
	}
	for _, block := range doc.Blocks {
		if block.SystemGeneratedKind != "" {
			continue
		}
		texts := []string{block.Text}
		for _, item := range block.Items {
			texts = append(texts, item.Text)
		}
		for _, text := range texts {
			for _, sentence := range pairedLockWaitSentence.Split(text, -1) {
				lower := strings.ToLower(sentence)
				if claim := pairedLockWaitExhaustive.FindString(lower); claim != "" && positiveUnpairedLockWaits(e, lower) > 0 &&
					!strings.Contains(lower, "双侧配对") && !strings.Contains(lower, "两侧都匹配") && !strings.Contains(lower, "matched") {
					return fmt.Errorf("block %q: %q overstates the matched lock-wait scope. The original Trace also retained nonzero one-sided lock waits; describe the AssetManager pair as the matched comparison", block.ID, claim)
				}
				for _, pair := range measured {
					delta := *pair.DeltaMs
					if claim := pairedLockWaitDenial.FindString(lower); claim != "" &&
						!strings.Contains(lower, "futex") && !strings.Contains(lower, "mutex") &&
						!strings.Contains(lower, "binder") && lockWaitDenialConflicts(claim, pair) {
						return pairedLockWaitConflict(block.ID, claim, pair)
					}
					for _, m := range pairedLockWaitDeltaClaim.FindAllStringSubmatch(lower, -1) {
						lead, _, _ := strings.Cut(lower, m[0])
						// A breakdown/estimate explicitly scoped to a candidate
						// remains about that candidate, unless it claims actual wait.
						if strings.HasSuffix(strings.TrimSpace(lead), "候选的") ||
							strings.HasSuffix(strings.TrimSpace(lead), "candidate's") {
							continue
						}
						v, _ := strconv.ParseFloat(strings.ReplaceAll(m[2], "−", "-"), 64)
						if delta < 0 && !strings.HasPrefix(m[2], "-") && !strings.HasPrefix(m[2], "−") && !strings.HasPrefix(m[2], "+") {
							delta = math.Abs(delta)
						}
						conflict := false
						switch m[1] {
						case "<", "小于", "低于", "不足", "不到", "less than", "under":
							conflict = delta >= v
						case "≤", "<=", "不超过", "至多", "at most":
							conflict = delta > v
						case ">", "超过", "大于", "greater than", "over":
							conflict = len(measured) == 1 && delta <= v
						case "≥", ">=", "至少", "at least":
							conflict = len(measured) == 1 && delta < v
						default:
							_, fraction, _ := strings.Cut(m[2], ".")
							conflict = len(measured) == 1 && math.Abs(delta-v) > 0.5*math.Pow10(-len(fraction))+1e-9
						}
						if conflict {
							return pairedLockWaitConflict(block.ID, m[0], pair)
						}
					}
				}
			}
		}
	}
	return nil
}

func positiveUnpairedLockWaits(e *types.TraceFrameComparisonEvidence, scope string) int {
	var count int
	for _, pair := range e.LockWaits {
		if len(pair.Baseline) > 0 && len(pair.Current) > 0 {
			continue
		}
		for i, side := range [][]types.TraceFrameLockWait{pair.Baseline, pair.Current} {
			if i == 0 && (strings.Contains(scope, "目标") || strings.Contains(scope, "target")) && !strings.Contains(scope, "基线") && !strings.Contains(scope, "baseline") ||
				i == 1 && (strings.Contains(scope, "基线") || strings.Contains(scope, "baseline")) && !strings.Contains(scope, "目标") && !strings.Contains(scope, "target") {
				continue
			}
			for _, wait := range side {
				if wait.WaitMs != nil && *wait.WaitMs > 0 {
					count++
				}
			}
		}
	}
	return count
}

func lockWaitDenialConflicts(claim string, pair types.TraceFrameLockWaitComparison) bool {
	for i, side := range [][]types.TraceFrameLockWait{pair.Baseline, pair.Current} {
		if i == 0 && (strings.Contains(claim, "目标") || strings.Contains(claim, "the target")) ||
			i == 1 && (strings.Contains(claim, "基线") || strings.Contains(claim, "the baseline")) {
			continue
		}
		for _, wait := range side {
			if wait.WaitMs != nil && *wait.WaitMs > 0 {
				return true
			}
		}
	}
	return false
}

func pairedLockWaitConflict(block, claim string, pair types.TraceFrameLockWaitComparison) error {
	return fmt.Errorf("block %q: %q contradicts the verified actual lock-wait delta %+.3f ms for %s. State the verified actual waiter-side measurement, and leave priority-inversion candidate attribution separately qualified",
		block, claim, *pair.DeltaMs, strings.Join(pair.Path, " / "))
}

// A citation belongs to one capture, one scheduler wait and one peer span.
// Native binding has already checked containment and waker identity.
func framePeerReferences(e *types.TraceFrameComparisonEvidence) map[string]string {
	refs := map[string]string{}
	for i, f := range []*types.TraceFrameJointAnalysis{e.BaselineJoint, e.CurrentJoint} {
		if f == nil {
			continue
		}
		for _, w := range f.PhaseWaits {
			for _, l := range w.WakerLocks {
				key := fmt.Sprintf("[[peer:%s:%d:%d]]", []string{"baseline", "target"}[i], w.Wait.LineStart, l.Span.LineStart)
				phase := w.Phase
				if phase == "" {
					phase = "未定位阶段"
				}
				refs[key] = fmt.Sprintf("%s帧 %d（%s）%s 等待 [%.6f, %.6f) 秒内，唤醒线程 %s-%d 在 %s 的锁竞争打点为 %.3f ms（L%d–%d）。时间重叠不足以证明因果。", []string{"基线", "目标"}[i], f.Frame.ID, phase, w.Object, w.Wait.StartTs, w.Wait.EndTs, w.Waker.Comm, w.Waker.PID, l.Site, (l.Span.EndTs-l.Span.StartTs)*1000, l.Span.LineStart, l.Span.LineEnd)
			}
		}
	}
	return refs
}

// Match only an explicit comparison of the two whole frames, never a
// phase duration, percentage, unlabelled magnitude or secondary interval.
var frameTotalClaim = regexp.MustCompile(`目标帧\s*([0-9]*)\s*比基线帧\s*([0-9]*)\s*(慢|快|长|短)\s*([0-9]+(?:\.[0-9]+)?)\s*(?:ms\b|毫秒)`)

func validateFrameTotalClaim(text string, e *types.TraceFrameComparisonEvidence) error {
	if e.Window == nil || e.Window.Delta == nil {
		return nil
	}
	for _, m := range frameTotalClaim.FindAllStringSubmatch(text, -1) {
		if m[1] != "" && m[1] != strconv.FormatUint(e.Pair.Current.ID, 10) || m[2] != "" && m[2] != strconv.FormatUint(e.Pair.Baseline.ID, 10) {
			return fmt.Errorf("summary names an unbound frame in %q; use target %d and baseline %d", m[0], e.Pair.Current.ID, e.Pair.Baseline.ID)
		}
		want := float64(*e.Window.Delta) / 1e6
		if m[3] == "快" || m[3] == "短" {
			want = -want
		}
		_, fraction, _ := strings.Cut(m[4], ".")
		got, err := strconv.ParseFloat(m[4], 64)
		if err != nil || want <= 0 || math.Abs(got-want) > 0.5*math.Pow10(-len(fraction)) {
			return fmt.Errorf("summary frame difference %q conflicts with verified target minus baseline %+.6f ms", m[0], float64(*e.Window.Delta)/1e6)
		}
	}
	return nil
}

var metricReference = regexp.MustCompile(`\[\[metric:[^\]\n]*\]\]`)
var explicitMilliseconds = regexp.MustCompile(`[0-9]\s*(?:ms\b|毫秒)`)

func bindFramePeerReferences(doc *types.AnswerDocumentV2, e *types.TraceFrameComparisonEvidence) error {
	metrics := render.FrameMetricReferences(e)
	var refs map[string]string
	pending := map[int]string{}
	for i, b := range doc.Blocks {
		if b.SystemGeneratedKind != "" {
			continue
		}
		if len(metrics) > 0 && b.Kind == types.BlockSummary && explicitMilliseconds.MatchString(b.Text) {
			// A retained draft may already contain the expanded measurements.
			rest := b.Text
			for _, label := range metrics {
				rest = strings.ReplaceAll(rest, label, "")
			}
			if explicitMilliseconds.MatchString(rest) {
				return &frameSummaryMetricError{fmt.Errorf("block %q: use the supplied [[metric:...]] references for summary durations or omit the numbers. Keep scope and delta together", b.ID)}
			}
		}
		if strings.Contains(b.Text, "[[metric:") {
			if b.Kind != types.BlockSummary && b.Kind != types.BlockSection {
				return fmt.Errorf("block %q: metric references require summary or section text", b.ID)
			}
			b.Text = metricReference.ReplaceAllStringFunc(b.Text, func(key string) string {
				if v, ok := metrics[key]; ok {
					return v
				}
				return key
			})
			if strings.Contains(b.Text, "[[metric:") {
				err := fmt.Errorf("block %q: unknown scope or metric, use a supplied reference or omit it", b.ID)
				if b.Kind == types.BlockSummary {
					return &frameSummaryMetricError{err}
				}
				return err
			}
			pending[i] = b.Text
		}
		if !strings.Contains(b.Text, "[[peer:") {
			continue
		}
		if refs == nil {
			refs = framePeerReferences(e)
		}
		var out strings.Builder
		rest := b.Text
		for {
			before, after, found := strings.Cut(rest, "[[peer:")
			out.WriteString(before)
			if !found {
				break
			}
			id, tail, closed := strings.Cut(after, "]]")
			fact, ok := refs["[[peer:"+id+"]]"]
			if !closed || !ok || b.Kind != types.BlockSection {
				return fmt.Errorf("block %q: use only a supplied peer reference in a section, keeping its side, wait line and peer lock line together, or omit the unsupported claim", b.ID)
			}
			out.WriteString("\n\n" + fact + "\n\n")
			rest = tail
		}
		pending[i] = strings.TrimSpace(out.String())
	}
	for i, text := range pending {
		doc.Blocks[i].Text = text
	}
	return nil
}
