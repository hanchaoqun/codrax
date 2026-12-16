package tool

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/outputdump"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestPreparedFramePairPublishesDeclaredWindowWaitSeparately(t *testing.T) {
	fixtures, err := filepath.Abs("testdata/frame_lock_work")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.ToSlash(filepath.Join(fixtures, "target.systrace"))
	baseline := filepath.ToSlash(filepath.Join(fixtures, "baseline.systrace"))
	request := fmt.Sprintf(`Compare the two frames and explain the target drop.
目标 Trace：%s
基线 Trace：%s
目标帧 Choreographer#doFrame 901：线程号 110，时间范围 [24000000000, 24044000000) ns。
基线帧 Choreographer#doFrame 901：线程号 100，时间范围 [12000000000, 12033000000) ns。`, target, baseline)
	scope, pair := bindInputTraceFramePair(request, fixtures)
	if scope == nil {
		t.Fatal("the fixture did not bind the frame pair")
	}
	wide := pair.Current
	wide.StartNS = 23_996_000_000
	lo, hi := wide.Seconds()
	scope.Comparison.Current.TimeStart = &lo
	pair.BaselineSpecified, pair.SelectionStatus = false, "reference_only"
	rm := types.RequestModel{RawRequest: request, RuntimeArtifactScopeProfile: scope,
		NativeFrameSelection:   &types.NativeFrameSelection{Scope: scope, Pair: &pair, AnalysisWindow: wide},
		RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: true}}
	ctx := &types.BusContext{Ctx: t.Context(), RepoRoot: fixtures, WorkDir: t.TempDir(), Language: "zh",
		Mutable: types.NewMutableState(request), Mode: types.ModeRead, PipelineStage: types.StageExplore, ActiveAgent: types.AgentExplorer,
		AnalysisIR: &types.AnalysisIR{RequestModel: rm}}
	ctx.Mutable.SetRequestModel(rm)

	prepared, ok := MeasurePreparedFramePair(ctx)
	if !ok {
		t.Fatalf("paired measurement failed: %s", prepared.Summary)
	}
	ctx.Mutable.AppendDispatchToolResult(prepared)
	params, _ := json.Marshal(map[string]any{"source": "path", "path": target, "view": "root_cause_rank", "pid": wide.TID,
		"time_start": lo, "time_end": hi})
	result, err := (&TraceQuery{}).Execute(ctx, params)
	if err != nil || !result.Success || result.TraceFrameWaitEvidence == nil || result.TraceFrameWaitEvidence.Dependency == nil {
		t.Fatalf("wide-window native wait measurement unavailable: %v %s", err, result.Summary)
	}
	ctx.Mutable.AppendDispatchToolResult(result)
	catalog := types.BuildRuntimeComparisonCatalog(ctx)
	evidence := catalog.VerifiedFrameComparison()
	if evidence == nil || evidence.Pair.Current.StartNS != pair.Current.StartNS {
		t.Fatalf("declared window changed the selected comparison: %+v", evidence)
	}
	var found bool
	for _, side := range evidence.WaitEvidence {
		if side.Window != nil && side.Window.Kind == types.TraceWaitDeclaredAnalysisWindow {
			found = side.Side == "current" && side.Window.StartTs == lo && side.Window.EndTs == hi &&
				side.Wait.TargetTID == wide.TID && side.Wait.Dependency == result.TraceFrameWaitEvidence.Dependency
		}
	}
	if !found {
		t.Fatalf("missing scoped wait in structured results: %+v", evidence.WaitEvidence)
	}
	amount := fmt.Sprintf("%.3f ms", result.TraceFrameWaitEvidence.Dependency.CoveredMs)
	prompt := renderRuntimeComparisonChoices(catalog)
	report := render.RenderAnswerDocumentSurfaces(&types.AnswerDocumentV2{VerifiedTraceComparison: evidence}, "zh")
	if !strings.Contains(prompt, "declared dropped-frame analysis window") || !strings.Contains(prompt, amount) ||
		!strings.Contains(report.Answer, "声明的丢帧宽窗") || !strings.Contains(report.Answer, amount) {
		t.Fatalf("wide window or its account vanished from prompt/report: %s / %s", prompt, report.Answer)
	}
}

func TestPreparedFramePairPublishesRepeatedLockHolderWork(t *testing.T) {
	fixtures, err := filepath.Abs("testdata/frame_lock_work")
	if err != nil {
		t.Fatal(err)
	}
	request := fmt.Sprintf(`对比目标帧和基线帧，分析目标帧额外耗时的原因。
目标 Trace：%s
基线 Trace：%s
目标帧 Choreographer#doFrame 901：线程号 110，时间范围 [24000000000, 24044000000) ns。
基线帧 Choreographer#doFrame 901：线程号 100，时间范围 [12000000000, 12033000000) ns。`,
		filepath.ToSlash(filepath.Join(fixtures, "target.systrace")), filepath.ToSlash(filepath.Join(fixtures, "baseline.systrace")))
	scope, pair := bindInputTraceFramePair(request, fixtures)
	if scope == nil || !pair.Baseline.HasWindow() || !pair.Current.HasWindow() {
		t.Fatalf("request did not bind the two frame windows: %s", request)
	}
	ctx := &types.BusContext{Ctx: t.Context(), RepoRoot: fixtures, WorkDir: t.TempDir(), Language: "zh",
		Mutable: types.NewMutableState(request), Mode: types.ModeRead, PipelineStage: types.StageExplore, ActiveAgent: types.AgentExplorer}
	ctx.Mutable.ResetTurnAArtifacts()
	rm := types.RequestModel{RawRequest: request, Language: "zh", RuntimeArtifactScopeProfile: scope,
		RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, FrameCausalityRequested: true}}
	ctx.AnalysisIR = &types.AnalysisIR{RequestModel: rm}
	ctx.Mutable.SetRequestModel(rm)
	result, ok := MeasurePreparedFramePair(ctx)
	if !ok || !strings.Contains(result.Summary, "持锁线程的重复工作对比") {
		t.Fatalf("default paired investigation missed the native lock work: %s", result.Summary)
	}
	// The pair wrapper may be absent from the finalizer's compact tool history.
	// Its retained native receipts must independently establish both sides.
	input := types.ObservationLedgerInputFromBusContext(ctx, 0)
	projected := input.WithFrameProjectionEvidence()
	if len(projected.ToolResults) != len(input.ToolResults)+2 || len(projected.WithFrameProjectionEvidence().ToolResults) != len(projected.ToolResults) {
		t.Errorf("frame display coverage before=%d after=%d bundles=%v", len(input.ToolResults), len(projected.ToolResults), result.RuntimeMeasurementPair.FrameBundleReplays())
	}
	rows := types.CompileObservationLedger(projected).Records
	if len(rows) == 0 {
		t.Fatal("missing window inventory")
	}
	for _, row := range rows {
		if row.TraceRankSubjects != nil || row.Predicate == "wakeup_chain_edge" || row.Predicate == "critical_blocking" {
			t.Fatalf("projection repeated a separate query family: %s", row.Predicate)
		}
	}
	retained := types.BuildRuntimeComparisonCatalog(ctx).VerifiedFrameComparison()
	if retained == nil || len(retained.LockWork) != 1 {
		t.Fatal("prepared comparison lost before dispatch history was populated")
	}
	handoff, err := completionNativeFactHandoffSelection(ctx, nil, "同一临界区的持锁工作已按顺序对齐。")
	if err != nil || handoff == nil || len(handoff.RuntimeMeasurements) != 2 {
		t.Fatalf("preflight must bind two independent frame receipts before dispatch: %+v %v", handoff, err)
	}
	ctx.Mutable.AppendDispatchToolResult(result)

	// The draft deliberately omits the measurements and any work selector.
	const opening = "对比两侧帧的额外耗时。"
	draft := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{ID: "summary", Kind: types.BlockSection, Text: opening}}}
	doc := types.AnswerRuntimeComparisonSnapshot(draft, ctx)
	surfaces := render.RenderAnswerDocumentSurfaces(doc, "zh")
	if surfaces.ComparisonReport == nil || surfaces.ComparisonReport.VerifiedEvidence == nil ||
		len(surfaces.ComparisonReport.VerifiedEvidence.LockWork) != 1 {
		t.Fatalf("native work missing from the common report: %s", surfaces.Answer)
	}
	work := surfaces.ComparisonReport.VerifiedEvidence.LockWork[0]
	if work.Baseline.HolderTID != 300 || work.Current.HolderTID != 730 ||
		work.Baseline.Observation == "" || work.Current.Observation == "" || len(work.Groups) != 1 {
		t.Fatalf("incorrect or unsourced holder comparison: %+v", work)
	}
	group := work.Groups[0]
	if group.Name != "process_batch_item" || !group.Paired || len(group.Baseline) != 3 || len(group.Current) != 3 {
		t.Fatalf("incorrect repeated work alignment: %+v", group)
	}
	for i, baseline := range group.Baseline {
		target := group.Current[i]
		if baseline.WeightedKHz == nil || target.WeightedKHz == nil ||
			math.Round(*baseline.WeightedKHz) != [3]float64{1125000, 1500000, 2000000}[i] ||
			math.Round(*target.WeightedKHz) != 1000000 ||
			math.Round(target.ElapsedMs-baseline.ElapsedMs) != [3]float64{0, 4, 7}[i] ||
			baseline.RunnableMs != 0 || target.RunnableMs != 0 ||
			len(baseline.CPUs) != 1 || baseline.CPUs[0] != 2 ||
			len(target.CPUs) != 1 || target.CPUs[0] != 2 {
			t.Fatalf("unexpected ordered measurement %d: %+v / %+v", i+1, baseline, target)
		}
	}
	for _, want := range []string{"29.900 ms", "40.900 ms", "基线侧耗时逐次缩短，运行时加权频率逐次上升", "目标侧各次耗时和运行时加权频率均持平"} {
		if !strings.Contains(surfaces.Answer, want) {
			t.Errorf("report does not contain %q", want)
		}
	}
	if strings.Contains(surfaces.Answer, "-0.000 ms") {
		t.Error("equal elapsed times must display a zero delta")
	}
	const lockLead = "**目标帧发生锁竞争，帧线程 TID 110 被持锁线程 TID 730 阻塞 40.900 ms。**"
	beforeLock, lockSection, foundLock := strings.Cut(strings.TrimSpace(surfaces.Answer), lockLead)
	lead, _, _ := strings.Cut(lockSection, "\n\n")
	if !foundLock || !strings.HasPrefix(beforeLock, "这两份 Trace 的主要差异是目标帧比基线帧长 11.000 ms，目标线程 110 等待线程 730 释放锁的时间增加 11.000 ms，等待期间持锁方执行 process_batch_item 的 CPU 时间增加 11.000 ms。\n\n"+opening+"\n\n") ||
		strings.Contains(beforeLock, "### 双侧锁等待与持锁侧证据") ||
		!strings.Contains(lead, "持锁线程的供给差异体现在频率上") ||
		!strings.Contains(lead, "各次运行时加权频率均为 1000 MHz、耗时均为 12.000 ms。基线也发生锁竞争") ||
		!strings.Contains(lead, "基线锁等待为 29.900 ms，比目标短 **11.000 ms**") {
		t.Fatalf("the verified lock-work conclusion must follow the authored opening and precede the lock evidence: %s", surfaces.Answer)
	}
	if dir := os.Getenv("CODRAX_LOCK_WORK_REPORT_DIR"); dir != "" {
		html, err := outputdump.BuildHTML("双帧持锁线程对比", surfaces.Answer)
		if err != nil {
			t.Fatal(err)
		}
		structured, err := json.MarshalIndent(surfaces.ComparisonReport, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		for name, content := range map[string][]byte{"normal-report.md": []byte(surfaces.Answer), "normal-report.html": []byte(html),
			"normal-comparison.json": structured, "normal-explorer-evidence.md": []byte(result.Summary)} {
			if err := os.WriteFile(filepath.Join(dir, name), content, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
