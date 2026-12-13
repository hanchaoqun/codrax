package render

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func RenderTraceBlockingDiagnosis(d *types.TraceBlockingDiagnosis, lang, side string) string {
	if d == nil {
		return ""
	}
	zh := normalizeAnswerDocLang(lang) == answerDocLangZH
	label := func(a, b string) string {
		if zh {
			return a
		}
		return b
	}
	var out strings.Builder
	var placementUnresolved bool
	if side != "" {
		side = " · " + side
	}
	fmt.Fprintf(&out, "\n### %s%s\n\n", label("主要等待与对端耗时", "Major waits and counterpart timing"), side)
	for _, wait := range d.Waits {
		hop := &wait
		for depth := 0; hop != nil; depth++ {
			prefix := strings.Repeat("  ", depth) + "- "
			ms := (hop.Wait.EndTs - hop.Wait.StartTs) * 1000
			state := hop.State
			switch state {
			case "s_sleep":
				state = label("睡眠", "sleep")
			case "d_sleep":
				state = label("不可中断等待", "uninterruptible wait")
			case "io_wait":
				state = label("调度器标记 I/O 等待", "scheduler-marked I/O wait")
			}
			fmt.Fprintf(&out, "%s**%s %s %.3f ms** ([%.6f, %.6f) s，L%d–L%d)。", prefix,
				types.RuntimeWakeupThreadLabel(hop.Waiter), state, ms, hop.Wait.StartTs, hop.Wait.EndTs, hop.Wait.LineStart, hop.Wait.LineEnd)
			if hop.Caller != "" {
				fmt.Fprintf(&out, label(" 内核等待点 `%s`。", " Kernel wait site `%s`."), hop.Caller)
			}
			if lock := hop.Lock; lock != nil {
				fmt.Fprintf(&out, label(" 锁争用 `%s`（L%d），标记 owner %s。", " Lock contention `%s` (L%d), marker owner %s."),
					lock.Object, lock.MarkerLine, blockingMarkerOwner(lock))
			}
			if lock := hop.PrecedingLock; lock != nil {
				markerMs := (lock.Marker.EndTs - lock.Marker.StartTs) * 1000
				fmt.Fprintf(&out, label(" 切出前记录 `%s` 竞争 %.3f ms（L%d–L%d，标记 owner %s），该打点在睡眠开始前已闭合。",
					" Before switch-out, a `%s` contention marker lasted %.3f ms (L%d–L%d, marker owner %s) and closed before the sleep."),
					lock.Object, markerMs, lock.Marker.LineStart, lock.Marker.LineEnd, blockingMarkerOwner(lock))
			}
			if hop.Peer == nil {
				out.WriteString(label(" 等待完成对端未定位。\n", " No completion peer was identified.\n"))
				break
			}
			p := hop.Peer
			peer := types.RuntimeWakeupThreadLabel(p.Thread)
			switch {
			case hop.Binder != nil:
				service := hop.Binder.Service
				fmt.Fprintf(&out, label(" 同步 Binder 事务 %d 的接收方是 %s，收到请求至发出回复 %.3f ms（L%d–L%d）。",
					" Synchronous Binder transaction %d reached %s. Request receipt to reply took %.3f ms (L%d–L%d)."),
					hop.Binder.Transaction, peer, (service.EndTs-service.StartTs)*1000, service.LineStart, service.LineEnd)
			case hop.Lock != nil && (hop.Lock.Source == "contention_payload" || hop.Lock.Source == "ns_span_derivation"):
				fmt.Fprintf(&out, label(" 持有方 %s。", " Lock holder %s."), peer)
			default:
				fmt.Fprintf(&out, label(" 唤醒者 %s（L%d），等待入口与对端完成动作的绑定未证。", " Wakeup from %s (L%d). The wait entry could not be linked to the peer's completion operation."), peer, hop.WakeupLine)
			}
			if hop.Waker.PID > 0 && hop.Waker.PID != p.Thread.PID {
				fmt.Fprintf(&out, label(" 调度记录的唤醒者是 %s（L%d）。", " The scheduler recorded %s issuing the wakeup (L%d)."),
					types.RuntimeWakeupThreadLabel(hop.Waker), hop.WakeupLine)
			}
			fmt.Fprintf(&out, label(" 对端同窗运行 %.3f、排队等 CPU %.3f、睡眠 %.3f、D %.3f、I/O 等待 %.3f ms。",
				" Same-window peer time in ms: running %.3f, ready %.3f, sleeping %.3f, D %.3f, I/O wait %.3f."),
				p.RunningMs, p.RunnableMs, p.SleepMs, p.DStateMs, p.IOWaitMs)
			if p.UncoveredMs > 0.0005 {
				fmt.Fprintf(&out, label(" 另有 %.3f ms 无调度覆盖。", " A further %.3f ms has no scheduler coverage."), p.UncoveredMs)
			}
			if len(p.WaitSites) > 0 {
				fmt.Fprintf(&out, label(" 对端等待点 %s。", " Peer wait sites: %s."), strings.Join(p.WaitSites, "、"))
			}
			if run := p.LongestRun; run.EndTs-run.StartTs >= 0.001 {
				cpu := ""
				if p.LongestRunCPU != nil {
					cpu = fmt.Sprintf(" CPU%d", *p.LongestRunCPU)
				}
				fmt.Fprintf(&out, label(" 对端最长连续执行片为%s %.3f ms（L%d–L%d）。",
					" Longest continuous peer run:%s %.3f ms (L%d–L%d)."), cpu, (run.EndTs-run.StartTs)*1000, run.LineStart, run.LineEnd)
			}
			if len(p.WorkGroups) > 0 {
				fmt.Fprintf(&out, label(" 同窗执行打点去重后覆盖 %.3f ms CPU 时间，其余 %.3f ms 运行缺少成对打点。",
					" Paired execution markers cover %.3f ms of CPU time after removing overlaps, leaving %.3f ms of execution without paired markers."),
					p.MarkedRunningMs, max(0, p.RunningMs-p.MarkedRunningMs))
				var families []string
				for _, group := range p.WorkGroups {
					sample := group.Example
					name := sample.Name
					switch group.Kind {
					case "class_definition":
						name = label("ART 类定义", "ART class definition")
					case "lock_contention":
						name = label("锁争用打点", "lock contention markers")
					}
					description := fmt.Sprintf(label("%s %d 段、覆盖 %.3f ms CPU，例 `%s` %.3f ms（L%d–L%d）",
						"%s, %d spans covering %.3f ms CPU, e.g. `%s` %.3f ms (L%d–L%d)"),
						name, group.Count, group.RunningMs, sample.Name, sample.RunningMs, sample.Span.LineStart, sample.Span.LineEnd)
					if first, last := group.FirstNamed, group.LastNamed; first != nil && last != nil && first.Span.LineStart != last.Span.LineStart {
						description += fmt.Sprintf(label("，窗内还可沿 `%s`（L%d）到 `%s`（L%d）定位这批工作",
							", with work spanning `%s` (L%d) through `%s` (L%d)"),
							first.Name, first.Span.LineStart, last.Name, last.Span.LineStart)
					}
					families = append(families, description)
				}
				fmt.Fprintf(&out, label(" 可识别工作包括 %s（不同工作可嵌套，不相加）。",
					" Observed work: %s (groups can overlap and are not additive)."), strings.Join(families, " / "))
			} else if p.RunningMs >= 1 {
				out.WriteString(label(" 同窗缺少可量化的对端执行打点，具体工作未定位。",
					" This window has no measurable peer execution markers, so its specific work remains unresolved."))
			}
			if len(p.CPUTime) > 0 {
				var placement []string
				var lower float64
				for _, cpu := range p.CPUTime {
					name := cpu.Class
					switch cpu.Class {
					case "big":
						name = label("大核", "big cores")
					case "mid", "middle", "medium":
						name = label("中核", "middle cores")
						lower += cpu.RunningMs
					case "little", "small":
						name = label("小核", "little cores")
						lower += cpu.RunningMs
					}
					placementUnresolved = placementUnresolved || strings.HasPrefix(cpu.Class, "CPU")
					placement = append(placement, fmt.Sprintf("%s %.3f ms", name, cpu.RunningMs))
				}
				fmt.Fprintf(&out, label(" 对端运行分布为 %s。", " Peer CPU residency: %s."), strings.Join(placement, " / "))
				if lower > 0 && p.RunningMs > 0 {
					fmt.Fprintf(&out, label(" 中小核占运行 %.1f%%（%.3f ms），这部分执行使用了较低容量的核。",
						" Lower-capacity cores accounted for %.1f%% of execution (%.3f ms)."), 100*lower/p.RunningMs, lower)
				}
			}
			if p.PlacementModelMs != nil {
				fmt.Fprintf(&out, label(" 按最高容量核参考、以相同频率条件折算，核簇放置对应约 %.3f ms 的执行时间差，主线程可缩短的时间未测。",
					" At equal frequency, the core placement model estimates %.3f ms of extra execution versus the highest-capacity core. Main-thread savings were not measured."), *p.PlacementModelMs)
			}
			if p.SupplyModelMs != nil {
				fmt.Fprintf(&out, label(" 把核放置和实测频点一起折到最高容量核 %.3f GHz，估算对端执行时间差 %.3f ms。该值已含放置影响，主线程能提前多久醒来未测。",
					" Folding placement and observed frequencies together to the highest-capacity core at %.3f GHz yields an estimated peer execution difference of %.3f ms. This includes placement; main-thread wakeup savings were not measured."),
					float64(p.SupplyReferenceKHz)/1000000, *p.SupplyModelMs)
			}
			if len(p.WorkGroups) == 0 && len(p.Work) > 0 {
				var work []string
				for _, item := range p.Work {
					work = append(work, fmt.Sprintf("`%s` %.3f ms (L%d–L%d)", item.Name, item.RunningMs, item.Span.LineStart, item.Span.LineEnd))
				}
				fmt.Fprintf(&out, label(" 同窗可识别工作 %s（含嵌套，不相加）。", " Observed work in this wait: %s (nested values can overlap)."), strings.Join(work, " / "))
			}
			out.WriteByte('\n')
			hop = hop.Upstream
		}
	}
	if placementUnresolved {
		out.WriteString(label("\n部分运行只有 CPU 编号。当前采集缺少对应的核簇或频率证据，排队时间无法回答这些 CPU 上的运行供给。\n",
			"\nSome execution is attributable only to CPU IDs. This capture did not establish the corresponding capacity or frequency, and CPU queue time cannot answer execution supply.\n"))
	}
	if d.Omitted > 0 {
		fmt.Fprintf(&out, label("\n另有 %d 段已量测的等待未逐段展开。\n", "\n%d additional measured waits are omitted from this breakdown.\n"), d.Omitted)
	}
	for _, group := range d.Recurring {
		scope := group.Phase
		if scope == "" {
			scope = label("其余阶段", "other phases")
		}
		fmt.Fprintf(&out, label("- %s 内 %d 段等待由 %s 唤醒，合计 %.3f ms，首条唤醒 L%d。该合计可包含上面逐段展开的等待。\n",
			"- %s: %s ended %d repeated waits, totalling %.3f ms, first wake line %d. These totals can include waits listed above.\n"),
			scope, group.Count, types.RuntimeWakeupThreadLabel(group.Waker), group.WaitMs, group.FirstLine)
	}
	return out.String() + "\n"
}

func blockingMarkerOwner(lock *types.TraceBlockingLock) string {
	if lock.Holder.PID > 0 && (lock.Source == "contention_payload" || lock.Source == "ns_span_derivation") {
		return types.RuntimeWakeupThreadLabel(lock.Holder)
	}
	if lock.OwnerName != "" {
		return fmt.Sprintf("%s (%d)", lock.OwnerName, lock.OwnerID)
	}
	if lock.OwnerID > 0 {
		return fmt.Sprint(lock.OwnerID)
	}
	return "—"
}
