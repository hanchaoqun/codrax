package agent

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// answerDocLaunchInstancesQueryLimit bounds the launch queries one answer
// request shows; every further query is counted on the omission line.
const answerDocLaunchInstancesQueryLimit = 4

// answerDocLaunchInstancesByteLimit bounds the section's bytes; a query whose
// text would pass it is not shown and is counted on its own.
const answerDocLaunchInstancesByteLimit = (64 << 10) - 1024

// renderAnswerDocLaunchInstances is the answer-stage handoff of the
// launch_instances view (HMC-04.3 slice 6). Like the other dedicated
// sections (transaction handoffs, resource stacks) it reads the ledger
// itself rather than the generic listing's rows: the finalizer throat's
// bounded-target projection keeps generic rows whose subject names the
// user's target, and a launch record names a launch, never a thread, so it
// would drop every launch query. What it shares with the throat is the T2
// decision: a repeated window-table publication takes no slot. A query
// outside the requested source or explicit window is not shown and is
// counted. It appends its own section and rewrites no other one; the
// wording comes from the view's single teaching source: the field legend
// once, under the section heading, then each shown query's text (the
// renderer without the legend). Empty when the view was not called.
func renderAnswerDocLaunchInstances(ctx *types.AgentContext, ledger types.ObservationLedger) string {
	type call struct{ path, scope, payload string }
	keyOf := func(r types.ObservationRecord) call {
		return call{r.SourceRef.Path, r.SourceRef.QueryScopeID, r.SourceRef.PayloadRef}
	}
	members := map[call][]types.ObservationRecord{}
	var windows []types.ObservationRecord
	for _, r := range types.ObservationRecordsWithoutTraceWindowTableTwins(ledger.Records, types.TraceWindowTableRecordTwinsForAgentContext(ctx)) {
		if !tool.IsTraceLaunchInstanceRecord(r) {
			continue
		}
		key := keyOf(r)
		members[key] = append(members[key], r)
		if tool.IsTraceLaunchWindowRecord(r) {
			windows = append(windows, r)
		}
	}
	if len(windows) == 0 {
		return ""
	}
	var b strings.Builder
	seen := map[call]bool{}
	accepted, shown, refused, outside, oversized := 0, 0, 0, 0, 0
	for _, w := range windows {
		key := keyOf(w)
		if seen[key] {
			continue
		}
		seen[key] = true
		p, ok := tool.DecodeTraceLaunchInstances(w, members[key])
		if !ok {
			refused++
			continue
		}
		if profile, qualified := answerDocRuntimeDisplayScope(ctx, ledger, w); !qualified ||
			profile.HasExplicitTimeWindows() && !profile.ContainsExplicitTimeWindow(p.Window.StartTs, p.Window.EndTs) {
			outside++
			continue
		}
		accepted++
		if shown == answerDocLaunchInstancesQueryLimit {
			continue
		}
		text := fmt.Sprintf("查询记录=%q；来源=%q；查询标识=%q；完整数据=%q\n", w.ID, w.SourceRef.Path, w.SourceRef.QueryScopeID, w.SourceRef.PayloadRef) + tool.TraceLaunchInstancesText(p)
		head := ""
		if shown == 0 {
			head = "### 启动实例（来自精确启动协议记录）\n\n" + tracequery.LaunchInstancesLegend + "\n\n"
		}
		// The heading and teaching count toward the section's bytes.
		if b.Len()+len(head)+len(text) > answerDocLaunchInstancesByteLimit {
			oversized++
			continue
		}
		b.WriteString(head)
		b.WriteString(text)
		b.WriteString("\n")
		shown++
	}
	if accepted > 0 || refused > 0 || outside > 0 {
		fmt.Fprintf(&b, "启动实例查询：可展示=%d，已展示=%d，另省略查询=%d（其中超出本节长度上限=%d），记录不完整而未展示的查询=%d，所问来源或时间窗之外而未展示的查询=%d；省略的查询不是不存在的事实，不同来源和窗口不合并。\n\n", accepted, shown, accepted-shown, oversized, refused, outside)
	}
	return b.String()
}
