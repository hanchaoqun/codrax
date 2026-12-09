package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Pins of the launch handoff's own rules (critic B4, N2): the identity line
// of every shown query, the byte cap and its typed count, and the refusal of
// a query on a source the request does not ask about.

// launchHandoffLargeFixture: twelve activities of one process whose class
// names are long, so one query's text is tens of KiB.
func launchHandoffLargeFixture(t *testing.T) (string, float64) {
	t.Helper()
	var lines []string
	ts := 10.0
	row := func(tid, tgid int, event string) {
		ts += 0.001
		lines = append(lines, fmt.Sprintf(" t-%d (%5d) [000] .... %.6f: %s", tid, tgid, ts, event))
	}
	row(400, 400, "sched_wakeup_new: comm=new pid=600 prio=120 target_cpu=001")
	row(600, 600, "tracing_mark_write: B|3131|ActivityThreadMain")
	row(600, 600, "tracing_mark_write: E|3131")
	for i := 0; i < tracequery.LaunchInstancesInstanceCap; i++ {
		class := fmt.Sprintf("com.c.%s%02d", strings.Repeat("LongActivityName", 40), i)
		row(600, 600, "tracing_mark_write: B|3131|activityStart")
		row(600, 600, "tracing_mark_write: B|3131|performCreate:"+class)
		row(600, 600, "tracing_mark_write: E|3131")
		row(600, 600, "tracing_mark_write: B|3131|activityResume")
		row(600, 600, "tracing_mark_write: E|3131")
		row(600, 600, "tracing_mark_write: E|3131")
	}
	path := filepath.Join(t.TempDir(), "launch.ftrace")
	if err := os.WriteFile(path, []byte(strings.Join(append(lines, ""), "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, ts
}

// A query that would take the section past its byte cap is not shown and is
// counted on its own; the heading and teaching count toward the cap.
func TestLaunchInstancesHandoffByteCapIsCountedOnItsOwn(t *testing.T) {
	path, last := launchHandoffLargeFixture(t)
	ctx := launchHandoffCtx(t)
	var results []types.ToolResult
	for i := 0; i < answerDocLaunchInstancesQueryLimit; i++ {
		results = append(results, launchHandoffCall(t, ctx, path, last+float64(i+1)*0.001))
	}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
	got := renderAnswerDocLaunchInstances(ctx, answerDocObservationLedger(ctx))
	shown := strings.Count(got, "## 启动实例（launch_instances）")
	if shown == 0 || shown >= answerDocLaunchInstancesQueryLimit {
		t.Fatalf("fixture: %d of %d queries fit the cap; the pin needs some over it (section %d B)", shown, answerDocLaunchInstancesQueryLimit, len(got))
	}
	want := fmt.Sprintf("启动实例查询：可展示=%d，已展示=%d，另省略查询=%d（其中超出本节长度上限=%d），记录不完整而未展示的查询=0，所问来源或时间窗之外而未展示的查询=0；",
		answerDocLaunchInstancesQueryLimit, shown, answerDocLaunchInstancesQueryLimit-shown, answerDocLaunchInstancesQueryLimit-shown)
	if !strings.Contains(got, want) {
		t.Fatalf("byte-cap omission line %q missing:\n%s", want, got[strings.Index(got, "启动实例查询："):])
	}
	if body := strings.Index(got, "启动实例查询："); body > answerDocLaunchInstancesByteLimit {
		t.Fatalf("section before its omission line is %d B, over the cap %d", body, answerDocLaunchInstancesByteLimit)
	}
}

// Every shown query begins with its identity line: the window record, its
// source, its query identity and the full data reference.
func TestLaunchInstancesHandoffNamesEveryShownQuery(t *testing.T) {
	path := launchHandoffFixture(t)
	ctx := launchHandoffCtx(t)
	r := launchHandoffCall(t, ctx, path, 10.02)
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
	got := renderAnswerDocLaunchInstances(ctx, answerDocObservationLedger(ctx))
	var window types.ObservationRecord
	for _, o := range answerDocObservationLedger(ctx).Records {
		if tool.IsTraceLaunchWindowRecord(o) {
			window = o
		}
	}
	want := fmt.Sprintf("查询记录=%q；来源=%q；查询标识=%q；完整数据=%q\n## 启动实例（launch_instances）\n", window.ID, window.SourceRef.Path, window.SourceRef.QueryScopeID, window.SourceRef.PayloadRef)
	if window.ID == "" || window.SourceRef.QueryScopeID == "" || window.SourceRef.PayloadRef == "" || !strings.Contains(got, want) {
		t.Fatalf("identity line %q missing:\n%s", want, got)
	}
}

// A query on a source the request does not compare is never shown; it is
// counted with the queries outside the requested source or window.
func TestLaunchInstancesHandoffRefusesAnotherSource(t *testing.T) {
	path := launchHandoffFixture(t)
	ctx := launchHandoffCtx(t)
	dir := t.TempDir()
	ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeFullArtifact,
		Comparison: &types.RuntimeArtifactComparisonScope{Baseline: types.RuntimeArtifactComparisonSide{Path: filepath.Join(dir, "a.ftrace")},
			Current: types.RuntimeArtifactComparisonSide{Path: filepath.Join(dir, "b.ftrace")}}}
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{launchHandoffCall(t, ctx, path, 10.02)}})
	got := renderAnswerDocLaunchInstances(ctx, answerDocObservationLedger(ctx))
	if strings.Contains(got, "## 启动实例（launch_instances）") ||
		!strings.Contains(got, "启动实例查询：可展示=0，已展示=0，另省略查询=0（其中超出本节长度上限=0），记录不完整而未展示的查询=0，所问来源或时间窗之外而未展示的查询=1；") {
		t.Fatalf("a query on another source was shown or not counted:\n%s", got)
	}
}
