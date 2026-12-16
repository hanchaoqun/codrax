package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFinalizerValidatesWholeJankFrameAndCallbackSeparately(t *testing.T) {
	whole, callback := int64(243856000), int64(4519000)
	frame := &types.WorkbenchFrameResult{Target: types.WorkbenchFrameSide{
		Frame:           &types.TraceFrameAnchor{ID: 4206, StartNS: 1000000000, EndNS: 1005178000},
		Window:          &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 750000000, EndNS: 1006140000}, Rule: types.WorkbenchJankMarkerWindowRule},
		Metrics:         map[string]types.WorkbenchFrameMetric{"main.running": {ValueNS: &whole, Coverage: "complete"}},
		ClosedRunningNS: &callback,
	}}
	for _, tc := range []struct {
		text  string
		valid bool
	}{
		{"目标整帧内运行 243.856 ms。闭帧内运行 4.519 ms。", true},
		{"目标整帧内运行 4.519 ms。", false},
		{"目标闭帧内运行 243.856 ms。", false},
	} {
		doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "lead", Text: tc.text}}}
		if err := checkWorkbenchFrameAnswer(doc, frame, nil); (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.text, err)
		}
	}

}

func TestWorkbenchSingleFrameEvidenceRetainsDraftForRepair(t *testing.T) {
	running := int64(109730000)
	frame := &types.WorkbenchFrameResult{Target: types.WorkbenchFrameSide{
		Frame:   &types.TraceFrameAnchor{ID: 4179, StartNS: 2500620287000, EndNS: 2500623095000},
		Window:  &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 2500490100000, EndNS: 2500627906000}, Rule: types.WorkbenchJankMarkerWindowRule},
		Metrics: map[string]types.WorkbenchFrameMetric{"main.running": {ValueNS: &running, Coverage: "complete"}},
	}}
	frame.Selection.Target.Verified = true
	ctx := &types.BusContext{Ctx: t.Context(), Mutable: types.NewMutableState("frame"), AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{NativeFrameSelection: &types.NativeFrameSelection{Workbench: frame}}}}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{
		{ID: "lead", Kind: types.BlockSummary, Text: "目标整帧内运行 2.228 ms。"},
		{ID: "limits", Kind: types.BlockSection, Text: "没有证据证明丢帧端点。"},
	}}
	err, repair := bindAnswerRuntimeComparisons(doc, ctx)
	if err == nil || repair == nil || repair.Code != "selected_frame_evidence" || !strings.Contains(repair.Hint, "109.730") {
		t.Fatalf("wrong repair: %v %+v", err, repair)
	}
	saved := ctx.Mutable.LastRejectedAnswerDocumentV2()
	if saved == nil || len(saved.Blocks) != 2 || saved.Blocks[1].Text != doc.Blocks[1].Text || ctx.Mutable.AnswerDocumentV2() != nil {
		t.Fatal("must retain the complete unaccepted draft")
	}
	saved.Blocks[0].Text = "目标整帧内运行 109.730 ms。"
	if err, _ := bindAnswerRuntimeComparisons(saved, ctx); err != nil {
		t.Fatal(err)
	}
}

func TestWorkbenchFinalizerKeepsRecordedJankAndExactRunning(t *testing.T) {
	running := int64(2301000)
	frame := types.WorkbenchFrameResult{Target: types.WorkbenchFrameSide{
		Frame:           &types.TraceFrameAnchor{ID: 4179, TID: 56888, StartNS: 2500620287000, EndNS: 2500623095000},
		JankEvent:       &types.WorkbenchFrameJankEvent{StartNS: 2500485512665, EndNS: 2500622886076, Frames: 8, Line: 655942},
		ClosedRunningNS: &running,
	}, Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}}}
	for _, tc := range []struct{ text, conflict string }{
		{"这一帧没有证据表明是丢帧。", "recorded jank_event_sync"},
		{"帧区间内运行 2.364 ms。", "exact doFrame running"},
		{"帧内主线程 2.228 ms 在跑 CPU、没有任何 D 态。", "exact doFrame running"},
		{"onVsync 至帧结束的运行量为 2.364 ms。闭帧内运行 2.30 ms。卡顿上游原因未证实。", ""},
	} {
		doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "lead", Text: tc.text}}}
		err := checkWorkbenchFrameAnswer(doc, &frame, nil)
		if tc.conflict == "" && err != nil || tc.conflict != "" && (err == nil || !strings.Contains(err.Error(), tc.conflict)) {
			t.Fatalf("%q expected %q, got %v", tc.text, tc.conflict, err)
		}
	}
}

func TestWorkbenchFinalizerChecksOnlyExplicitFrameContradictions(t *testing.T) {
	side := types.WorkbenchFrameSide{Frame: &types.TraceFrameAnchor{ID: 3, TID: 41, StartNS: 9000000, EndNS: 11600000},
		Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 0, EndNS: 15000000}}}
	side.SetMeasuredIOIntervalBreakdown(&types.WorkbenchIOWaitBreakdown{WorkbenchFrameRange: side.Window.WorkbenchFrameRange,
		TID: 41, Coverage: "complete", MarkedDNS: 510000, IRQSleepNS: 1900000, TotalNS: 2410000})
	frame := types.WorkbenchFrameResult{Target: side, Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}}}
	for _, tc := range []struct {
		name, text, conflict string
	}{
		{"wrong window", "闭区间内主线程运行 9.4 ms", "doFrame bound (2.600 ms)"},
		{"causal lead", "该帧的丢帧主因是**帧前的 I/O 类等待**", "frame dependency"},
		{"full occupancy", "I/O 类等待占满了判定窗口", "I/O occupancy"},
		{"D membership", "三条 D 态计 2.71 ms，与 I/O 分类里的 D 分量吻合", "different measured population"},
		{"different scopes", "23 ms 查询窗运行 9.4 ms。闭帧内运行未测。", ""},
		{"rounding", "闭帧内运行约 3 ms；宽窗合计 0.5 ms，与 I/O 分类里的 D 分量吻合。", ""},
		{"rounded display", "闭帧内运行 3 ms", ""},
		{"negated cause", "现有证据不能证明丢帧主因是帧前的 I/O 类等待。", ""},
		{"qualified occupancy", "无法认定 I/O 类等待占满了判定窗口。", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "answer", Kind: types.BlockSummary, Text: tc.text}}}
			err := checkWorkbenchFrameAnswer(doc, &frame, nil)
			if tc.conflict == "" && err != nil || tc.conflict != "" && (err == nil || !strings.Contains(err.Error(), tc.conflict)) {
				t.Fatalf("expected conflict %q, got %v", tc.conflict, err)
			}
		})
	}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "table", Kind: types.BlockTable, Columns: []string{"量", "目标帧", "基准帧"},
		Items: []types.AnswerBlockItem{{Label: "闭帧内运行", Cells: []string{"9.4 ms", "未测"}}}}}}
	if err := checkWorkbenchFrameAnswer(doc, &frame, nil); err == nil {
		t.Fatal("impossible closed-frame running in a table passed")
	}
	if err, _ := bindAnswerRuntimeComparisons(doc, &types.BusContext{}); err != nil {
		t.Fatalf("ordinary investigation was restricted: %v", err)
	}
}

func TestWorkbenchFinalizerScopesAndComparableBusinessSymbols(t *testing.T) {
	target := types.WorkbenchFrameSide{Path: "current.ftrace", Frame: &types.TraceFrameAnchor{ID: 4, TID: 7, StartNS: 1000000000, EndNS: 1002000000},
		Facts: map[string]json.RawMessage{"codrax_functions": json.RawMessage(`{"biz":{"breakdown":{"top_symbols":[{"name":"pkg/Render;","exclusive_running_ns":1100000},{"name":"pkg/Prepare;","exclusive_running_ns":500000}]}}}`)}}
	base := target
	base.Path = "baseline.ftrace"
	base.Facts = map[string]json.RawMessage{"codrax_functions": json.RawMessage(`{"biz":{"breakdown":{"top_symbols":[{"name":"pkg/Render;","exclusive_running_ns":1500000}]}}}`)}
	frame := &types.WorkbenchFrameResult{Target: target, Baseline: &base, Comparison: "descriptive", Selection: types.WorkbenchFrameReceipt{
		Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{Verified: true}},
		Deltas: map[string]types.WorkbenchFrameDelta{"function.biz": {Caliber: "exclusive_running", BaselineStatus: "measured"}}}
	records := []types.ObservationRecord{{Producer: "trace_query", Predicate: "target_cpu_running",
		SourceRef: types.ObservationSourceRef{Path: target.Path, QueryWindowKnown: true, QueryTargetPID: 7, QueryWindowStartTs: 0.995, QueryWindowEndTs: 1.002}}}
	input := WorkbenchFrameAnswerEvidence(frame, records)
	for _, want := range []string{"pkg/Render;: target 1.100 ms, baseline 1.500 ms, target minus baseline -0.400 ms", "separate interval", "(7.000 ms)", "closed invocation [1.000000, 1.002000) s = 2.000 ms", "in this ledger: false"} {
		if !strings.Contains(input, want) {
			t.Errorf("evidence omits %q: %s", want, input)
		}
	}
	if strings.Contains(input, "pkg/Prepare;") {
		t.Fatal("side-only top symbol acquired a spurious zero baseline")
	}
	records[0].SourceRef.QueryWindowStartTs = 1.0
	if got := WorkbenchFrameAnswerEvidence(frame, records); strings.Count(got, "in this ledger: true") != 1 {
		t.Fatalf("exact scope crossed captures: %s", got)
	}
}

func TestWorkbenchFinalizerResyncAndClosedFrameScope(t *testing.T) {
	frame := &types.WorkbenchFrameResult{Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}},
		Target: types.WorkbenchFrameSide{Frame: &types.TraceFrameAnchor{ID: 4179, TID: 56888, Marker: "doFrame 4179",
			StartNS: 2500620287000, EndNS: 2500623095000}}}
	const lead = "丢帧主因是这一拍整拍被跳过：doFrame 4179 只跑了约 0.323 ms（2500.620287→2500.620610）就打印 resync 到 4190，重同步间隔 31.7 ms 接近两个 vsync 周期，说明该帧没有执行完就交棒给下一拍，而不是帧内执行超时（2.808 ms 远低于一帧预算）。"
	const states = "线程整体不是被 IO 或调度拖住的：128.000 ms 分析窗口内主线程 running 102.456 ms、runnable 2.314 ms、sleep 21.174 ms、调度标记 io_wait 2.056 ms；闭环帧区间内 running 4.588 ms、sleep 0.486 ms、runnable 0.021 ms、io_wait 0。"
	const clarification = "第三，闭环区间 2.808 ms 里主线程 running 4.588 ms 属于更宽的 5.095 ms 窗口口径，而与闭环帧严格重叠的调度分解并未取得精确口径，因此不能拿窗口内 running 总量来论证 4179 内部被 CPU 长时间占用。"
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{
		{ID: "summary", Kind: types.BlockSummary, Text: lead + "\n" + states}, {ID: "details", Kind: types.BlockSection, Text: clarification},
	}}
	err := checkWorkbenchFrameAnswer(doc, frame, nil)
	if err == nil || !strings.Contains(err.Error(), "does not follow from a timing resync") || !strings.Contains(err.Error(), "4.588 ms") || strings.Contains(err.Error(), `block "details"`) {
		t.Fatalf("actual opening and its later clarification: %v", err)
	}
	for _, valid := range []string{clarification, "resync 说明改用了新的节拍，不能证明该回调提前中止；同一线程随后进入 draw 及 postAndWait。",
		"resync 未证明该帧被整体跳过。", "resync 标记之后，独立的同帧取消事件表明该回调提前中止。",
		"The resync event was observed. A separately linked drop event shows the frame was discarded."} {
		doc.Blocks = []types.AnswerBlock{{ID: "summary", Kind: types.BlockSummary, Text: valid}}
		if err := checkWorkbenchFrameAnswer(doc, frame, nil); err != nil {
			t.Errorf("%s: %v", valid, err)
		}
	}
	doc.Blocks[0].Text = "The resync marker proves that the callback never ran."
	if err := checkWorkbenchFrameAnswer(doc, frame, nil); err == nil {
		t.Fatal("English marker-only inference was accepted")
	}
	if input := WorkbenchFrameAnswerEvidence(frame, nil); !strings.Contains(input, "draw or postAndWait") || !strings.Contains(input, "linked presentation or drop endpoint") {
		t.Errorf("missing evidence boundary for doFrame marker: %s", input)
	}
}

func TestWorkbenchFinalizerChecksMeasuredIRQSleepTotal(t *testing.T) {
	makeSide := func(tid int, irqNS, markedDNS int64) types.WorkbenchFrameSide {
		scope := types.WorkbenchFrameRange{StartNS: 10000000, EndNS: 138000000}
		side := types.WorkbenchFrameSide{Frame: &types.TraceFrameAnchor{TID: tid, StartNS: 130000000, EndNS: 135000000},
			Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: scope}}
		side.SetMeasuredIOIntervalBreakdown(&types.WorkbenchIOWaitBreakdown{WorkbenchFrameRange: scope, TID: tid, Coverage: "complete",
			IRQSleepNS: irqNS, MarkedDNS: markedDNS, TotalNS: irqNS + markedDNS})
		return side
	}
	baseline := makeSide(64884, 3407000, 0)
	frame := &types.WorkbenchFrameResult{Target: makeSide(56888, 20096000, 470000), Baseline: &baseline,
		Selection: types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{Verified: true}}}
	for _, tc := range []struct {
		text     string
		conflict bool
	}{
		{"目标帧侧的 D 状态/IO 等待完整清单只有 3 段（1.586 ms、0.244 ms、0.226 ms，合计 2.056 ms），与上表调度标记 IO 等待 2.056 ms 一致；其余 18.510 ms 的 IO 分类时间来自被 IRQ 唤醒的 S 段。", true},
		{"目标侧 IRQ 唤醒 S 段总量 18.510 ms，其中 udk-irq-7 为主要唤醒者。", true},
		{"目标侧 IRQ 唤醒 S 段合计 3.407 ms。", true},
		{"其余 20.096 ms 的 I/O 分类时间来自被 IRQ 唤醒的 S 段。", false},
		{"基线侧 IRQ 唤醒 S 段合计 3.4 ms。", false},
		{"目标侧 udk-irq-7 的 IRQ 唤醒 S 段合计 18.406 ms。", false},
		{"目标侧唤醒者 kworker/2:1 的 IRQ 唤醒 S 段合计 1.459 ms。", false},
		{"子窗中 IRQ 唤醒 S 段合计 1.459 ms。", false},
		{"最长一段 IRQ 唤醒 S 段合计 0.231 ms。", false},
		{"未证明其余 18.510 ms 的 IO 分类时间来自被 IRQ 唤醒的 S 段。", false},
		{"其余 18.510 ms 的 IO 分类时间来自被 IRQ 唤醒的 S 段的说法尚未经证实。", false},
	} {
		doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "summary", Kind: types.BlockSummary, Text: tc.text}}}
		err := checkWorkbenchFrameAnswer(doc, frame, nil)
		if tc.conflict && (err == nil || !strings.Contains(err.Error(), "measured IRQ-woken S totals")) || !tc.conflict && err != nil {
			t.Errorf("%s: expected conflict %t, got %v", tc.text, tc.conflict, err)
		}
	}
	partial := *frame.Target.IOIntervalBreakdown()
	partial.Coverage = "incomplete"
	frame.Target.SetMeasuredIOIntervalBreakdown(&partial)
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "summary", Kind: types.BlockSummary, Text: "目标侧 IRQ 唤醒 S 段合计 3.407 ms。"}}}
	if err := checkWorkbenchFrameAnswer(doc, frame, nil); err != nil {
		t.Errorf("incomplete receipt treated as a measured total: %v", err)
	}
}

func TestWorkbenchFrameAnswerRequiresObservedSupplySubtype(t *testing.T) {
	raw := json.RawMessage(`{"window":{"start_ns":1000000000,"end_ns":1020000000},"participants":[{"thread_id":77,"frequency":{"limit_saved_ns":2500000,"limit_intervals":[{"cpu":7,"frequency":1800000,"frequency_cap":1800000,"start_ns":1001000000,"end_ns":1010000000,"limit_origin":"ipa","limit_source_line":18,"limit_origin_source_line":19}]}}]}`)
	frame := &types.WorkbenchFrameResult{Target: types.WorkbenchFrameSide{Frame: &types.TraceFrameAnchor{ID: 5, TID: 77, StartNS: 1000000000, EndNS: 1020000000}, Facts: map[string]json.RawMessage{"original_frame_supply": raw}}}
	frame.Selection.Target.Verified = true
	facts := WorkbenchFrameAnswerEvidence(frame, nil)
	for _, want := range []string{"IPA 限频", "L18", "L19", "2.500 ms", "CPU7"} {
		if !strings.Contains(facts, want) {
			t.Fatalf("missing %q in writing evidence", want)
		}
	}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "lead", Text: "主线程长时间运行，频率治理优先验证。"}}}
	if err := checkWorkbenchFrameAnswer(doc, frame, nil); err == nil {
		t.Fatal("accepted a generic direction despite a measured IPA cap")
	}
	doc.Blocks[0].Text = "主线程在 CPU7 执行时受到 IPA 限频，折算损失 2.5 ms。"
	if err := checkWorkbenchFrameAnswer(doc, frame, nil); err != nil {
		t.Fatal(err)
	}
	doc.Blocks[0].Text += "仍缺目标运行片段与策略的绑定证据。"
	if err := checkWorkbenchFrameAnswer(doc, frame, nil); err == nil {
		t.Fatal("accepted a denial of the observed target Running overlap")
	}
}

func TestFrameLeadUsesComparableCallbackAndPairedRunningOperands(t *testing.T) {
	frame := &types.WorkbenchFrameResult{
		Selection:    types.WorkbenchFrameReceipt{Target: types.WorkbenchFrameIdentity{Verified: true}, Baseline: &types.WorkbenchFrameIdentity{Verified: true}},
		Target:       types.WorkbenchFrameSide{Frame: &types.TraceFrameAnchor{StartNS: 1000000, EndNS: 6000000}},
		Baseline:     &types.WorkbenchFrameSide{Frame: &types.TraceFrameAnchor{StartNS: 8000000, EndNS: 11000000}},
		PairedTarget: &types.WorkbenchFrameSide{Window: &types.WorkbenchFrameWindow{Rule: "previous_do_frame_end_to_do_frame_end"}},
		Comparison:   "descriptive",
		Deltas:       map[string]types.WorkbenchFrameDelta{"main.running": {TargetNS: 22000000, BaselineNS: 8000000, BaselineStatus: "measured"}},
	}
	const lead = "doFrame 目标 5.000 ms、基线 3.000 ms，多 2.000 ms。"
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Text: "遍历工作增加。\n\n待核实具体请求。"}, {Text: "已核对的阶段明细。"}}}
	retainPairedFrameLead(doc, frame, true)
	enriched := doc.Blocks[0].Text
	retainPairedFrameLead(doc, frame, true)
	if doc.Blocks[0].Text != enriched || !strings.HasPrefix(enriched, "遍历工作增加。") || !strings.Contains(enriched, "+2.000 ms") || !strings.HasSuffix(enriched, "\n\n待核实具体请求。") || doc.Blocks[1].Text != "已核对的阶段明细。" {
		t.Fatalf("scoped lead projection changed authored evidence or repeated its measurement: %v", doc.Blocks)
	}
	for _, tc := range []struct {
		text  string
		valid bool
	}{
		{lead + "配对窗 Running 22.000 ms 对 8.000 ms，差 14.000 ms。", true},
		{lead + "原窗 Running 20.000 ms 对 8.000 ms，差 14.000 ms。", false},
		{"目标运行占比很高。\n\n" + lead, false},
	} {
		doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Kind: types.BlockSummary, Text: tc.text}}}
		if err := checkWorkbenchFrameAnswer(doc, frame, nil); (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.text, err)
		}
	}
	frame.Target.Window = &types.WorkbenchFrameWindow{Rule: "jank_marker_lookback_to_render_end", WorkbenchFrameRange: types.WorkbenchFrameRange{EndNS: 24000000}}
	frame.PairedTarget.Window.WorkbenchFrameRange = types.WorkbenchFrameRange{EndNS: 30000000}
	for _, tc := range []struct {
		duration string
		valid    bool
	}{{"24.000", false}, {"30.000", true}} {
		doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Text: lead}, {Text: "配对窗 " + tc.duration + " ms，Running 22.000 ms 对 8.000 ms，差 14.000 ms。"}}}
		if err := checkWorkbenchFrameAnswer(doc, frame, nil); (err == nil) != tc.valid {
			t.Errorf("paired window %s: %v", tc.duration, err)
		}
	}
}

func TestWorkbenchFrameLocalCostsKeepTheirMeasurementWindows(t *testing.T) {
	frame := &types.WorkbenchFrameResult{Target: types.WorkbenchFrameSide{Frame: &types.TraceFrameAnchor{ID: 8, TID: 3},
		Facts: map[string]json.RawMessage{"local_causes_by_window": json.RawMessage(`{"window":{"start_ns":1000000000,"end_ns":1100000000},"conclusions":[{"root_cause_id":"function_load","status":"supported","scheduler_state":"running","function":"measure","thread_id":3,"impact_duration_ns":14260000},{"root_cause_id":"sleep_dependency","status":"supported","scheduler_state":"sleep","thread_id":3,"impact_duration_ns":11500000,"saved_sleep_dependency":{"blocker_name":"worker","blocker_tid":4,"observed_wait_ns":12800000}}]}`)}}}
	frame.Selection.Target.Verified = true
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Text: "measure 墙钟 62 ms。"}}}
	if err := checkWorkbenchFrameAnswer(doc, frame, nil); err == nil {
		t.Fatal("wall duration substituted for measured CPU and observed wait")
	}
	doc.Blocks[0].Text = "在 1.0–1.1 s 窗口中，measure 运行 14.26 ms，另有与 worker 对应的 12.8 ms 等待。"
	if err := checkWorkbenchFrameAnswer(doc, frame, nil); err != nil {
		t.Fatal(err)
	}
}
