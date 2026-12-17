package render

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestRenderMechanismsJointReportKeepsDelegatedWaitContext(t *testing.T) {
	path := "../tracequery/testdata/render_mechanisms.ftrace"
	idx, err := tracequery.BuildIndex(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	q := tracequery.Query{View: "frame_root_cause_bundle", PID: 7, TimeStart: 1, TimeEnd: 1.010, TimeStartSet: true, TimeEndSet: true}
	frame := tracequery.MeasureFrameJointAnalysis(idx, q, tracequery.Run(idx, q), nil)
	if frame == nil || frame.DelegatedSleepNS != 3_000_000 || frame.EffectiveStatesNS["s_sleep"] != 0 {
		t.Fatalf("delegated wait was not deduplicated: %+v", frame)
	}
	answer := RenderFrameJointAnalysis(frame, "zh-CN")
	if !strings.Contains(answer, "UI 与渲染线程同步等待，实测 Sleep 3.000 ms") ||
		!strings.Contains(answer, "UI 与渲染线程状态同步执行` 2.500 ms") ||
		!strings.Contains(answer, "主线程与同帧渲染线程的累计工作量") {
		t.Fatalf("joint report lost the wait context or render stage: %s", answer)
	}
}
