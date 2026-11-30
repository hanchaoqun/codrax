package render

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func renderTraceLockWorkLead(b *strings.Builder, comparisons []types.TraceLockWorkComparison, lang answerDocLang) {
	var selected *types.TraceLockWorkGroup
	var lock types.TraceLockWorkComparison
	var runningDelta float64
	for _, pair := range comparisons {
		wait := pair.Current.WaitMs - pair.Baseline.WaitMs
		if wait <= 0 {
			continue
		}
		for i := range pair.Groups {
			group := &pair.Groups[i]
			if !group.Paired {
				continue
			}
			shorter, _, rising, _ := lockWorkTrends(group.Baseline)
			_, flat, _, flatFrequency := lockWorkTrends(group.Current)
			if !shorter || !rising || !flat || !flatFrequency {
				continue
			}
			var delta float64
			lowerFrequencyOnSlowerWork := false
			for i, baseline := range group.Baseline {
				current := group.Current[i]
				delta += current.RunningMs - baseline.RunningMs
				lowerFrequencyOnSlowerWork = lowerFrequencyOnSlowerWork ||
					(math.Round((current.RunningMs-baseline.RunningMs)*1e6) > 0 &&
						math.Round(*current.WeightedKHz-*baseline.WeightedKHz) < 0)
			}
			if lowerFrequencyOnSlowerWork && delta > runningDelta {
				selected, lock, runningDelta = group, pair, delta
			}
		}
	}
	if selected == nil {
		return
	}
	first, last := selected.Baseline[0], selected.Baseline[len(selected.Baseline)-1]
	target := selected.Current[0]
	waitDelta := lock.Current.WaitMs - lock.Baseline.WaitMs
	b.WriteString("\n")
	if lang == answerDocLangZH {
		fmt.Fprintf(b, "**目标帧发生锁竞争，帧线程 TID %d 被持锁线程 TID %d 阻塞 %.3f ms。** 持锁线程的供给差异体现在频率上。目标执行 `%s` 时，各次运行时加权频率均为 %.0f MHz、耗时均为 %.3f ms。基线也发生锁竞争，持锁线程 TID %d 的加权频率从 %.0f MHz 逐次升至 %.0f MHz，单次耗时从 %.3f ms 缩短到 %.3f ms。目标这组工作合计多运行 %.3f ms，基线锁等待为 %.3f ms，比目标短 **%.3f ms**。\n\n",
			lock.Current.WaiterTID, lock.Current.HolderTID, lock.Current.WaitMs, selected.Name, *target.WeightedKHz/1000, target.ElapsedMs,
			lock.Baseline.HolderTID, *first.WeightedKHz/1000, *last.WeightedKHz/1000, first.ElapsedMs, last.ElapsedMs,
			runningDelta, lock.Baseline.WaitMs, waitDelta)
		return
	}
	fmt.Fprintf(b, "**Lock contention blocked the target frame thread (TID %d) for %.3f ms.** The lock holder (TID %d) ran each `%s` instance at a running-time-weighted frequency of %.0f MHz and took %.3f ms each time. The baseline also encountered lock contention. Its holder (TID %d) went from %.0f to %.0f MHz across repetitions, and elapsed time fell from %.3f to %.3f ms. The target group accumulated %.3f ms more CPU running time. The baseline waited %.3f ms, **%.3f ms less** than the target.\n\n",
		lock.Current.WaiterTID, lock.Current.WaitMs, lock.Current.HolderTID, selected.Name, *target.WeightedKHz/1000, target.ElapsedMs,
		lock.Baseline.HolderTID, *first.WeightedKHz/1000, *last.WeightedKHz/1000, first.ElapsedMs, last.ElapsedMs,
		runningDelta, lock.Baseline.WaitMs, waitDelta)
}

// RenderTraceLockWorkComparisons serves the investigation and common report
// from the same native comparison facts.
func RenderTraceLockWorkComparisons(comparisons []types.TraceLockWorkComparison, language string) string {
	return renderTraceLockWorkComparisons(comparisons, normalizeAnswerDocLang(language))
}

func renderTraceLockWorkComparisons(comparisons []types.TraceLockWorkComparison, lang answerDocLang) string {
	label := func(zh, en string) string {
		if lang == answerDocLangZH {
			return zh
		}
		return en
	}
	var b strings.Builder
	for i, pair := range comparisons {
		if i == 0 {
			b.WriteString(label("\n### 持锁线程的重复工作对比\n\n", "\n### Repeated work on the lock holders\n\n"))
		}
		fmt.Fprintf(&b, label(
			"基线等待 %.3f ms，持锁线程 TID %d（`%s:%d–%d`）。目标等待 %.3f ms，持锁线程 TID %d（`%s:%d–%d`）。\n\n",
			"Baseline waited %.3f ms with holder TID %d (`%s:%d–%d`). Target waited %.3f ms with holder TID %d (`%s:%d–%d`).\n\n"),
			pair.Baseline.WaitMs, pair.Baseline.HolderTID, filepath.Base(pair.Baseline.Source), pair.Baseline.Lock.LineStart, pair.Baseline.Lock.LineEnd,
			pair.Current.WaitMs, pair.Current.HolderTID, filepath.Base(pair.Current.Source), pair.Current.Lock.LineStart, pair.Current.Lock.LineEnd)
		if len(pair.Groups) == 0 {
			b.WriteString(label("等待区间内未取得可比较的重复工作记录。\n\n", "No comparable repeated-work records were available inside the wait.\n\n"))
		}
		for _, group := range pair.Groups {
			name := strings.Join(append(append([]string(nil), group.Parents...), group.Name), " › ")
			if !group.Paired {
				fmt.Fprintf(&b, label("`%s` 在基线有 %d 次、目标有 %d 次，实例未能确定对齐。\n\n",
					"`%s` has %d baseline and %d target instances. Instance alignment is unresolved.\n\n"),
					name, len(group.Baseline), len(group.Current))
				continue
			}
			fmt.Fprintf(&b, label("`%s` 两侧各 %d 次，按同一父阶段内的出现顺序对齐。\n\n",
				"`%s` occurs %d times on each side, aligned in occurrence order within the corresponding parent scope.\n\n"), name, len(group.Baseline))
			b.WriteString(label(
				"| 实例 | 基线耗时 | 目标耗时 | 目标 − 基线 | 基线运行 / 就绪 / 核 / 频率 | 目标运行 / 就绪 / 核 / 频率 | 基线 / 目标 Trace 行 |\n",
				"| Instance | Baseline elapsed | Target elapsed | Target − baseline | Baseline running / runnable / CPU / frequency | Target running / runnable / CPU / frequency | Baseline / target Trace lines |\n"))
			b.WriteString("| ---: | ---: | ---: | ---: | --- | --- | --- |\n")
			var elapsedDelta, runningDelta, runnableDelta float64
			schedulerComplete := true
			supply := func(w types.TraceLockWorkInstance) string {
				if math.Round(w.SchedulerCoveredMs*1e6) != math.Round(w.ElapsedMs*1e6) {
					return label("调度覆盖不足", "incomplete scheduler coverage")
				}
				frequency := label("频率缺测", "frequency unavailable")
				if w.WeightedKHz != nil {
					frequency = fmt.Sprintf("%.0f MHz (%.0f%%)", *w.WeightedKHz/1000, w.FrequencyCoveredMs/w.RunningMs*100)
				}
				cpus := label("核未知", "CPU unknown")
				if len(w.CPUs) > 0 {
					cpus = fmt.Sprint(w.CPUs)
				}
				return fmt.Sprintf("%.3f ms / %.3f ms / %s / %s", w.RunningMs, w.RunnableMs, cpus, frequency)
			}
			for i, a := range group.Baseline {
				z := group.Current[i]
				delta := float64(int64(math.Round((z.ElapsedMs-a.ElapsedMs)*1e6))) / 1e6
				elapsedDelta += delta
				runningDelta += math.Round((z.RunningMs-a.RunningMs)*1e6) / 1e6
				runnableDelta += math.Round((z.RunnableMs-a.RunnableMs)*1e6) / 1e6
				schedulerComplete = schedulerComplete &&
					math.Round((a.ElapsedMs-a.SchedulerCoveredMs)*1e6) == 0 &&
					math.Round((z.ElapsedMs-z.SchedulerCoveredMs)*1e6) == 0
				fmt.Fprintf(&b, "| %d | %.3f ms | %.3f ms | %+.3f ms | %s | %s | %d–%d / %d–%d |\n", i+1,
					a.ElapsedMs, z.ElapsedMs, delta, supply(a), supply(z), a.Span.LineStart, a.Span.LineEnd, z.Span.LineStart, z.Span.LineEnd)
			}
			b.WriteString("\n")
			if schedulerComplete {
				fmt.Fprintf(&b, label("这组对齐实例合计耗时变化 %+.3f ms，运行时间变化 %+.3f ms，就绪时间变化 %+.3f ms。\n\n",
					"Across these aligned instances, elapsed time changed by %+.3f ms, running time by %+.3f ms and runnable time by %+.3f ms.\n\n"),
					elapsedDelta, runningDelta, runnableDelta)
			}
			for side, work := range [][]types.TraceLockWorkInstance{group.Baseline, group.Current} {
				shorter, flat, risingFrequency, flatFrequency := lockWorkTrends(work)
				sideLabel := []string{label("基线", "Baseline"), label("目标", "Target")}[side]
				if shorter && risingFrequency {
					fmt.Fprintf(&b, label("%s侧耗时逐次缩短，运行时加权频率逐次上升。\n\n",
						"%s elapsed time fell on every repetition while the running-time-weighted frequency rose.\n\n"), sideLabel)
				}
				if flat && flatFrequency {
					fmt.Fprintf(&b, label("%s侧各次耗时和运行时加权频率均持平。\n\n",
						"%s elapsed times and running-time-weighted frequencies stayed flat.\n\n"), sideLabel)
				}
			}
		}
	}
	if b.Len() > 0 {
		b.WriteString(label("频率括号内为运行时间的覆盖率。频率和核是供给观测，因果归因还需要可比工作量和核能力证据。\n\n",
			"The frequency percentage is coverage of observed running time. Frequency and CPU placement describe delivery. Attribution requires comparable workload and CPU capacity evidence.\n\n"))
	}
	return b.String()
}

func lockWorkTrends(work []types.TraceLockWorkInstance) (shorter, flat, risingFrequency, flatFrequency bool) {
	shorter, flat, risingFrequency, flatFrequency = true, true, true, true
	for i := 1; i < len(work); i++ {
		a, b := work[i-1], work[i]
		delta := math.Round((b.ElapsedMs - a.ElapsedMs) * 1e6)
		shorter, flat = shorter && delta < 0, flat && delta == 0
		if a.WeightedKHz == nil || b.WeightedKHz == nil ||
			math.Round((a.RunningMs-a.FrequencyCoveredMs)*1e6) != 0 || math.Round((b.RunningMs-b.FrequencyCoveredMs)*1e6) != 0 ||
			math.Round((a.ElapsedMs-a.SchedulerCoveredMs)*1e6) != 0 || math.Round((b.ElapsedMs-b.SchedulerCoveredMs)*1e6) != 0 {
			risingFrequency, flatFrequency = false, false
			continue
		}
		deltaKHz := math.Round(*b.WeightedKHz - *a.WeightedKHz)
		risingFrequency, flatFrequency = risingFrequency && deltaKHz > 0, flatFrequency && deltaKHz == 0
	}
	return
}
