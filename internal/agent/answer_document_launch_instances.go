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

// renderAnswerDocLaunchInstances is the answer-stage handoff of the
// launch_instances view (HMC-04.3 slice 6). It reads only records that passed
// the finalizer throat (repeated window-table publications already left out),
// appends its own section and rewrites no other one. The wording comes from
// the view's single teaching source. Empty when the view was not called.
func renderAnswerDocLaunchInstances(ledger types.ObservationLedger) string {
	type call struct{ path, scope, payload string }
	keyOf := func(r types.ObservationRecord) call {
		return call{r.SourceRef.Path, r.SourceRef.QueryScopeID, r.SourceRef.PayloadRef}
	}
	members := map[call][]types.ObservationRecord{}
	var windows []types.ObservationRecord
	for _, r := range ledger.Records {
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
	accepted, shown, refused := 0, 0, 0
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
		accepted++
		if shown == answerDocLaunchInstancesQueryLimit {
			continue
		}
		text := fmt.Sprintf("查询记录=%q；来源=%q；查询标识=%q；完整数据=%q\n", w.ID, w.SourceRef.Path, w.SourceRef.QueryScopeID, w.SourceRef.PayloadRef) + tool.TraceLaunchInstancesText(p)
		if b.Len()+len(text) > (64<<10)-1024 {
			continue
		}
		if shown == 0 {
			b.WriteString("### 启动实例（来自精确启动协议记录）\n\n")
			b.WriteString(tracequery.LaunchInstancesHandoffTeaching + "\n\n")
		}
		b.WriteString(text)
		b.WriteString("\n")
		shown++
	}
	if accepted > 0 || refused > 0 {
		fmt.Fprintf(&b, "启动实例查询：可展示=%d，已展示=%d，另省略查询=%d，记录不完整而未展示的查询=%d；省略的查询不是不存在的事实，不同来源和窗口不合并。\n\n", accepted, shown, accepted-shown, refused)
	}
	return b.String()
}
