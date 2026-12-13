package render

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func RenderFrameRunningAccount(account *types.TraceFrameRunningAccount, language string) string {
	return renderFrameRunningAccount(account, language, "")
}

func renderFrameRunningAccount(account *types.TraceFrameRunningAccount, language, side string) string {
	if account == nil {
		return ""
	}
	var out strings.Builder
	if normalizeAnswerDocLang(language) == answerDocLangZH {
		fmt.Fprintf(&out, "\n### %s业务路径独占 Running\n\n归入业务路径 %.3f ms。\n", side, account.MappedMs)
	} else {
		fmt.Fprintf(&out, "\n### %sExclusive CPU time by call path\n\nRunning assigned to measured paths: %.3f ms.\n", side, account.MappedMs)
	}
	if account.UnassignedMs != nil {
		fmt.Fprintf(&out, "- Unassigned Running: %.3f ms.\n", *account.UnassignedMs)
	}
	for _, path := range account.Paths[:min(8, len(account.Paths))] {
		fmt.Fprintf(&out, "- %s: %.3f ms, %d calls, %.3f ms/call, first line %d.\n",
			strings.Join(path.Path, " › "), path.RunningMs, path.Calls, path.RunningMs/float64(path.Calls), path.FirstLine)
	}
	return out.String()
}

func RenderFrameDelaySections(sections []types.TraceFrameDelaySection, language string) string {
	if len(sections) == 0 {
		return ""
	}
	var out strings.Builder
	zh := normalizeAnswerDocLang(language) == answerDocLangZH
	if zh {
		out.WriteString("\n### 目标侧丢帧分析窗\n\n按原生帧边界拆分线程调度状态。提交或呈现延迟需另有端点证据。\n")
	} else {
		out.WriteString("\n### Declared dropped-frame window\n\nScheduler states split at the selected native frame boundaries. Submission and present delay require independent endpoints.\n")
	}
	for _, phase := range sections {
		name, unknown := phase.Phase, "unknown"
		if zh {
			name = map[string]string{"before_frame": "帧前", "inside_frame": "帧内", "after_frame": "帧后"}[phase.Phase]
			unknown = "未覆盖"
		}
		fmt.Fprintf(&out, "- %s [%.9f, %.9f) s, Running %.3f, Runnable %.3f, Sleep %.3f, D %.3f, IO %.3f, %s %.3f ms.\n",
			name, phase.StartTs, phase.EndTs, phase.RunningMs, phase.RunnableMs, phase.SleepMs, phase.DStateMs, phase.IOWaitMs, unknown, phase.UnknownMs)
	}
	return out.String()
}

func RenderFrameExclusiveRunning(rows []types.TraceFrameSpanDelta, baseline, current *types.TraceFrameRunningAccount, language string) string {
	if len(rows) == 0 {
		b, c := "Baseline: ", "Target: "
		if normalizeAnswerDocLang(language) == answerDocLangZH {
			b, c = "基线侧", "目标侧"
		}
		return renderFrameRunningAccount(baseline, language, b) + renderFrameRunningAccount(current, language, c)
	}
	var out strings.Builder
	if normalizeAnswerDocLang(language) == answerDocLangZH {
		out.WriteString("\n### 业务路径独占 Running 增量\n\n同名调用路径按独占 CPU 时间汇总，父子阶段互不重复。括号内依次是调用次数和单次均值。未列出的路径仍可能有 Running。\n\n")
	} else {
		out.WriteString("\n### Exclusive CPU time changes by call path\n\nParent and child self time are disjoint. Parentheses give calls and mean CPU time per call. Other paths may also contribute.\n\n")
	}
	if baseline != nil && current != nil && baseline.UnassignedMs != nil && current.UnassignedMs != nil {
		fmt.Fprintf(&out, "- Unassigned Running: baseline %.3f ms, target %.3f ms.\n", *baseline.UnassignedMs, *current.UnassignedMs)
	}
	for _, row := range rows {
		b, c := row.Baseline, row.Current
		bn, cn := len(b.Occurrences), len(c.Occurrences)
		bms, cms := *b.ExclusiveRunningMs, *c.ExclusiveRunningMs
		fmt.Fprintf(&out, "- %s: %.3f ms (%d × %.3f ms) → %.3f ms (%d × %.3f ms), %+.3f ms. Trace: `%s:%d` → `%s:%d`.\n",
			strings.Join(row.Path, " › "), bms, bn, bms/float64(bn), cms, cn, cms/float64(cn), *row.ExclusiveRunningDeltaMs,
			filepath.Base(b.Source), b.Occurrences[0].LineStart, filepath.Base(c.Source), c.Occurrences[0].LineStart)
	}
	return out.String()
}

// RenderPairedFrameSpans is shared by the Explorer's native preview and the report.
func RenderFrameWaitEvidence(sides []types.TraceFrameWaitEvidenceSide, language string) string {
	var out strings.Builder
	zh := normalizeAnswerDocLang(language) == answerDocLangZH
	label := func(chinese, english string) string {
		if zh {
			return chinese
		}
		return english
	}
	for _, side := range sides {
		role := side.Side
		if role == "current" {
			role = label("目标", "target")
		} else if role == "baseline" {
			role = label("基线", "baseline")
		}
		source := filepath.Base(side.Source)
		out.WriteString(RenderTraceBlockingDiagnosis(side.Wait.Diagnosis, language, strings.TrimSpace(role+" "+source)))
		var scope string
		if window := side.Window; window != nil {
			name := label("已选帧窗", "selected frame window")
			if window.Kind == types.TraceWaitDeclaredAnalysisWindow {
				name = label("声明的丢帧宽窗", "declared dropped-frame analysis window")
			}
			scope = fmt.Sprintf(label("%s [%.9f, %.9f) s，线程 %d。\n", "%s [%.9f, %.9f) s, TID %d.\n"),
				name, window.StartTs, window.EndTs, side.Wait.TargetTID)
		}
		if account := side.Wait.Dependency; account != nil {
			fmt.Fprintf(&out, label("\n### 等待窗内的对端状态 · %s %s\n\n%s已观测等待 %.3f ms，对端状态覆盖并集 %.3f ms，未覆盖 %.3f ms。对端覆盖可重叠，不可相加为等待耗时。\n",
				"\n### Peer scheduler coverage during waits · %s %s\n\n%sObserved waits %.3f ms, union of peer coverage %.3f ms, uncovered %.3f ms. Peer coverage can overlap and does not establish causality.\n"),
				role, source, scope, account.WaitMs, account.CoveredMs, account.UncoveredMs)
			for _, peer := range account.Peers[:min(8, len(account.Peers))] {
				fmt.Fprintf(&out, "- %s (TID %d, %d occurrences, first line %d): %.3f ms covered, Running %.3f, Runnable %.3f, Sleep %.3f, D %.3f, IO %.3f ms.\n",
					peer.Name, peer.TID, peer.Occurrences, peer.FirstLine, peer.CoveredMs, peer.RunningMs, peer.RunnableMs, peer.SleepMs, peer.DStateMs, peer.IOWaitMs)
			}
			if len(account.Peers) > 8 {
				fmt.Fprintf(&out, label("- 另有 %d 个已量测对端。\n", "- Additional measured peers: %d.\n"), len(account.Peers)-8)
			}
		}
		if account := side.Wait.Buffer; account != nil {
			fmt.Fprintf(&out, label("\n### Buffer 请求等待 · %s %s\n\n%s线程 %d 的实测等待并集 %.3f ms。\n",
				"\n### Buffer request waits · %s %s\n\n%sThread %d observed blocked-time union: %.3f ms.\n"), role, source, scope, account.WaiterTID, account.ObservedWaitMs)
			if len(account.Links) == 0 {
				out.WriteString(label("- 同队列释放端点未确认。\n", "- Same-queue release endpoint unresolved.\n"))
			}
			for _, link := range account.Links[:min(8, len(account.Links))] {
				fmt.Fprintf(&out, label("- queueId=%s，释放序号 %s，释放线程 %d。请求行 %d–%d，释放行 %d，唤醒行 %d。\n",
					"- queueId=%s, released sequence %s, releaser TID %d. Request lines %d–%d, release line %d, wakeup line %d.\n"),
					link.QueueID, link.BufferSequence, link.ReleaserTID, link.RequestLine, link.RequestEndLine, link.ReleaseLine, link.WakeupLine)
			}
			if len(account.Links) > 0 {
				out.WriteString(label("同队列释放和唤醒关系只定位已观测端点。队列耗尽、GPU 慢或释放者造成全部等待仍需独立证据。\n",
					"Same-queue release and wakeup identify the observed endpoints. Queue exhaustion, GPU delay or attribution of the full wait requires separate evidence.\n"))
			}
		}
	}
	return out.String()
}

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
				var zeroMarkers []string
				for _, wait := range side {
					if len(side) > 1 && wait.WaiterTID == side[0].WaiterTID && wait.WaitMs != nil && *wait.WaitMs == 0 &&
						wait.Holder == nil && len(wait.Blocked) == 0 && len(wait.MarkerOwnerChain) == 0 {
						zeroMarkers = append(zeroMarkers, fmt.Sprintf("`%s:%d–%d`", file, wait.Span.LineStart, wait.Span.LineEnd))
						continue
					}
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
				if len(zeroMarkers) > 0 {
					fmt.Fprintf(&out, label("- %s主线程 TID %d，%d 条锁标记实测阻塞均为 0 ms，宿主持锁线程未确认。marker 行 %s。\n",
						"- %s frame thread TID %d, %d lock markers with 0 ms observed blocked time. Host lock holder unresolved. Marker lines %s.\n"),
						name, side[0].WaiterTID, len(zeroMarkers), strings.Join(zeroMarkers, ", "))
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
