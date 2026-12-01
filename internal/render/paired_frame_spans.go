package render

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// RenderPairedFrameSpans is shared by the Explorer's native preview and the report.
func RenderPairedFrameSpans(spans []types.TraceFrameSpanDelta, waits []types.TraceFrameLockWaitComparison, language string) string {
	zh := normalizeAnswerDocLang(language) == answerDocLangZH
	label := func(a, b string) string {
		if zh {
			return a
		}
		return b
	}
	var out strings.Builder
	if len(waits) > 0 {
		out.WriteString(label("\n### 双侧锁等待与持锁侧证据\n\n", "\n### Lock waits and counterpart evidence\n\n"))
		for _, group := range waits {
			fmt.Fprintf(&out, "**%s**\n\n", strings.Join(group.Path, " › "))
			if group.DeltaMs != nil {
				fmt.Fprintf(&out, label("实际阻塞时间增量 **%+.3f ms**。该等待已计入主线程调度状态。\n\n", "Observed blocked time changed by **%+.3f ms**. This wait is already included in the frame thread's scheduler states.\n\n"), *group.DeltaMs)
			}
			for i, side := range [][]types.TraceFrameLockWait{group.Baseline, group.Current} {
				name := [2]string{label("基线", "Baseline"), label("目标", "Target")}[i]
				file := filepath.Base([2]string{group.BaselineSource, group.CurrentSource}[i])
				if len(side) == 0 {
					fmt.Fprintf(&out, label("- %s侧未观测到对应锁等待。\n", "- %s has no matching lock wait observation.\n"), name)
				}
				for _, wait := range side {
					duration := label("调度覆盖不足，实际阻塞时长未定量", "blocked time unavailable due to scheduler coverage")
					if wait.WaitMs != nil {
						duration = fmt.Sprintf(label("实际阻塞 **%.3f ms**", "observed blocked time **%.3f ms**"), *wait.WaitMs)
					}
					fmt.Fprintf(&out, label("- %s主线程 TID %d，%s，marker 行 `%s:%d–%d`。", "- %s frame thread TID %d, %s, marker lines `%s:%d–%d`."),
						name, wait.WaiterTID, duration, file, wait.Span.LineStart, wait.Span.LineEnd)
					for _, segment := range wait.Blocked {
						fmt.Fprintf(&out, label(" 等待起止行 %d–%d。", " Blocked interval lines %d–%d."), segment.LineStart, segment.LineEnd)
					}
					if wait.Holder == nil {
						out.WriteString(label(" 宿主持锁线程未确认。\n", " Host lock holder unresolved.\n"))
						continue
					}
					holder := wait.Holder
					status := label("持锁线程", "lock holder")
					if holder.Source == "wakeup_edge" {
						status = label("同进程唤醒线程，仅作为持锁方候选", "same-process closing waker, holder candidate")
					}
					if len(wait.MarkerOwnerChain) > 0 {
						status += label("，marker 有 owner 链，单线程持锁区间未定", ", marker has an owner chain with unresolved per-holder tenure")
					}
					fmt.Fprintf(&out, label("\n  - %s `%s`（TID %d），身份来源 `%s`。", "\n  - %s `%s` (TID %d), identity source `%s`."), status, holder.Comm, holder.TID, holder.Source)
					if holder.WakeupLine > 0 {
						fmt.Fprintf(&out, label(" 唤醒行 `%s:%d`。", " Wakeup line `%s:%d`."), file, holder.WakeupLine)
					}
					if activity := holder.Activity; activity != nil {
						fmt.Fprintf(&out, label(" 唤醒前结束的重叠工作 `%s`（行 %d–%d）。", " Overlapping work that closed before the wakeup, `%s` (lines %d–%d)."), activity.Name, activity.Span.LineStart, activity.Span.LineEnd)
					}
					fmt.Fprintf(&out, label(" 在等待窗口内 running %.3f ms、runnable %.3f ms、sleep %.3f ms、D 态 %.3f ms（含调度标记 I/O %.3f ms）。调度覆盖 %.3f / %.3f ms。\n",
						" During the wait, running %.3f ms, runnable %.3f ms, sleep %.3f ms, D-state %.3f ms (including scheduler-marked I/O %.3f ms). Scheduler coverage %.3f / %.3f ms.\n"),
						holder.RunningMs, holder.RunnableMs, holder.SleepMs, holder.DStateMs, holder.IOWaitMs, holder.CoveredMs, holder.RequestedMs)
				}
			}
			if delta := group.HolderStateDelta; delta != nil {
				fmt.Fprintf(&out, label("\n同窗持锁侧观测变化，running **%+.3f ms**，D 态 **%+.3f ms**（其中调度标记 I/O **%+.3f ms**）。\n", "\nCounterpart state changes over the matched wait windows, running **%+.3f ms**, D-state **%+.3f ms** (including scheduler-marked I/O **%+.3f ms**).\n"),
					delta.Running, delta.DState, delta.IOWait)
			}
			out.WriteByte('\n')
		}
	}
	if len(spans) > 0 {
		out.WriteString(label("\n### 调用路径耗时差值 Top\n\n两侧共有路径按墙钟差值绝对值排序。父子 span 共享时间。\n\n", "\n### Top elapsed changes by call path\n\nPaths observed on both sides are ranked by absolute elapsed change. Parent and child spans overlap.\n\n"))
		out.WriteString(label("| 路径 | 基线 ms | 目标 ms | 差值 ms | 双侧 Trace 行（首个实例） |\n", "| Path | Baseline ms | Target ms | Delta ms | First occurrence lines |\n"))
		out.WriteString("| --- | ---: | ---: | ---: | --- |\n")
		for _, span := range spans {
			b, c := span.Baseline.Occurrences[0], span.Current.Occurrences[0]
			fmt.Fprintf(&out, "| `%s` | %.3f | %.3f | %+.3f | %d–%d / %d–%d |\n", strings.ReplaceAll(strings.Join(span.Path, " › "), "|", "\\|"),
				span.Baseline.ElapsedMs, span.Current.ElapsedMs, span.DeltaMs, b.LineStart, b.LineEnd, c.LineStart, c.LineEnd)
		}
		out.WriteByte('\n')
	}
	return out.String()
}
