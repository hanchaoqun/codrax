package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/outputdump"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchFramePriorityPairedReportOutput(t *testing.T) {
	req := workbenchPriorityReportRequest(t)
	if err := tool.ValidateWorkbenchFrameRequest(req); err != nil {
		t.Fatal(err)
	}
	selected, err := tool.PrepareWorkbenchFrame(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	frame := selected.Workbench
	p := frame.PairedPriority
	if frame.Comparison != "attribution_allowed" || selected.Pair == nil || p == nil || frame.Primary != nil {
		t.Fatalf("expected separate matched-pair finding: %+v", frame)
	}
	if p.Mechanism != "priority_insufficiency" || p.Target.SelectedPriority != 128 || p.Baseline.SelectedPriority != 120 ||
		p.Target.SelectedNS != 6_000_000 || p.Baseline.SelectedNS != 3_000_000 || p.ImpactNS != 6_000_000 ||
		p.Target.RunnableNS != 9_000_000 || p.Baseline.RunnableNS != 3_000_000 || p.Target.TID != 7 || p.Baseline.TID != 77 ||
		p.Target.Semantics != "linux_sched_lower_number_is_higher" || p.Baseline.Semantics != p.Target.Semantics ||
		p.Target.Window.StartNS != 1_004_000_000 || p.Baseline.Window.StartNS != 2_004_000_000 || len(p.Target.Lines) != 1 || p.Target.Lines[0] != 6 {
		t.Fatalf("incorrect priority selection or paired Runnable difference: %+v", p)
	}
	if delta := frame.Deltas["main.runnable"]; delta.BaselineStatus != "measured" || delta.DeltaNS != p.ImpactNS {
		t.Fatalf("priority impact differs from the measured Runnable delta: %+v", delta)
	}
	if focus := tool.WorkbenchFramePairFocus(frame); !strings.Contains(focus, "priority_insufficiency") || !strings.Contains(focus, "+6.000 ms") {
		t.Fatalf("paired finalizer input is missing the finding: %s", focus)
	}
	ctx := blobEscapeObservationOnlyContext(t, types.NewMutableState("frame-priority"))
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = selected
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Kind: types.BlockSummary, Text: "已核对同一业务步骤的两个帧窗口。"}}}
	report := RenderAnswerDocumentWithLastMileSupplements(ctx, doc, nil, "zh")
	dir := t.TempDir()
	mdPath, htmlPath, jsonPath := filepath.Join(dir, "report.md"), filepath.Join(dir, "report.html"), filepath.Join(dir, "root-causes.json")
	outputdump.SetExplicitReport(outputdump.ExplicitReport{MarkdownPath: mdPath, HTMLPath: htmlPath, RootCauseJSONPath: jsonPath, WorkbenchFrame: frame, SuppressDefaultDir: true})
	t.Cleanup(func() { outputdump.SetExplicitReport(outputdump.ExplicitReport{}) })
	outputdump.WriteResult(outputdump.Args{Request: "对比目标与基线闭合帧", Answer: report, Language: "zh", HasTrace: true})
	for _, path := range []string{mdPath, htmlPath} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"成对帧优先级不足", "128（6.000 ms）和 120（3.000 ms）", "目标 9.000 ms、基线 3.000 ms，相差 +6.000 ms", "优先级调整能节省的时长需独立验证"} {
			if !strings.Contains(string(data), want) {
				t.Errorf("%s missing %q", path, want)
			}
		}
	}
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	var output outputdump.ExplicitRootCauseArtifact
	if err := json.Unmarshal(data, &output); err != nil || output.WorkbenchFrame == nil || output.WorkbenchFrame.PairedPriority == nil ||
		output.WorkbenchFrame.PairedPriority.ImpactNS != p.ImpactNS || output.WorkbenchFrame.PairedPriority.Mechanism != p.Mechanism {
		t.Fatalf("missing typed paired finding in published JSON: %v\n%s", err, data)
	}
}

func TestWorkbenchFramePriorityPairAdmission(t *testing.T) {
	for _, tc := range []struct {
		name               string
		targetPlatform     string
		baselinePlatform   string
		replaceTarget      []string
		replaceBaseline    []string
		noCorrespondence   bool
		wantPriority       int
		wantPriorityImpact int64
	}{
		{name: "same selected priority", replaceTarget: []string{"newprio=128", "newprio=120"}},
		{name: "no positive Runnable difference", replaceTarget: []string{"1.010000", "1.008500", "1.016000", "1.010500", "1.017000", "1.011000"}},
		{name: "unverified correspondence", noCorrespondence: true},
		{name: "unknown encoding", targetPlatform: "generic", baselinePlatform: "generic"},
		{name: "different encodings", baselinePlatform: "guest"},
		{name: "baseline has no selected Runnable priority", replaceBaseline: []string{"2.009000: sched_switch", "2.009000: print", "2.012000: sched_switch", "2.012000: print"}},
		{name: "equal coverage elects the smaller raw priority", replaceTarget: []string{"1.016000", "1.014500", "newprio=128", "newprio=110"}, wantPriority: 110, wantPriorityImpact: 6_000_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := workbenchPriorityReportRequest(t)
			if tc.targetPlatform != "" {
				req.Target.Platform = tc.targetPlatform
			}
			if tc.baselinePlatform != "" {
				req.Baseline.Platform = tc.baselinePlatform
			}
			if tc.noCorrespondence {
				req.Baseline.Step = nil
			}
			for _, edit := range []struct {
				side         *types.WorkbenchFrameSide
				replacements []string
			}{{&req.Target, tc.replaceTarget}, {req.Baseline, tc.replaceBaseline}} {
				if len(edit.replacements) == 0 {
					continue
				}
				source, err := os.ReadFile(edit.side.Path)
				if err != nil {
					t.Fatal(err)
				}
				edit.side.Path = filepath.Join(t.TempDir(), edit.side.SourceID+".ftrace")
				if err := os.WriteFile(edit.side.Path, []byte(strings.NewReplacer(edit.replacements...).Replace(string(source))), 0600); err != nil {
					t.Fatal(err)
				}
			}
			selected, err := tool.PrepareWorkbenchFrame(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.noCorrespondence && selected.Workbench.Comparison != "attribution_allowed" {
				t.Fatalf("admission test did not reach a valid pair: %+v", selected.Workbench.Selection)
			}
			p := selected.Workbench.PairedPriority
			if tc.wantPriorityImpact == 0 {
				if p != nil {
					t.Fatalf("ineligible pair yielded %+v", p)
				}
			} else if p == nil || p.Target.SelectedPriority != tc.wantPriority || p.ImpactNS != tc.wantPriorityImpact {
				t.Fatalf("incorrect selected priority for a tie: %+v", p)
			}
		})
	}
}

func workbenchPriorityReportRequest(t *testing.T) types.WorkbenchFrameRequest {
	t.Helper()
	side := func(role string, frameID uint64, tid int, offset int64) types.WorkbenchFrameSide {
		path, err := filepath.Abs(filepath.Join("testdata", "workbench_priority_"+role+".ftrace"))
		if err != nil {
			t.Fatal(err)
		}
		scope := types.WorkbenchFrameRange{StartNS: offset - 1_000_000, EndNS: offset + 28_000_000}
		return types.WorkbenchFrameSide{SourceID: role, SourceVersion: "1", Path: path, Platform: "aosp", Search: scope, Coverage: scope,
			Frame: &types.TraceFrameAnchor{ID: frameID, TID: tid, StartNS: offset + 6_000_000, EndNS: offset + 24_000_000},
			Step:  &types.WorkbenchFrameStep{Key: "recorded-operation", Matches: 1, EvidenceRef: path + "#operation"}}
	}
	baseline := side("baseline", 202, 77, 2_000_000_000)
	return types.WorkbenchFrameRequest{Schema: types.WorkbenchFrameSchema, InvestigationID: "paired-priority",
		RequiredMetrics: []string{"main.runnable"},
		Target:          side("target", 102, 7, 1_000_000_000), Baseline: &baseline}
}
