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

func TestWorkbenchFrameCompetitorPairedReportOutput(t *testing.T) {
	req := workbenchPriorityReportRequest(t)
	raw, err := os.ReadFile(req.Target.Path)
	if err != nil {
		t.Fatal(err)
	}
	// Keep the same Runnable regression while both sides have the same
	// priority. The competitor branch must then compare worker Running.
	var trace strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.Contains(line, "sched_pi_setprio") {
			trace.WriteString(line + "\n")
		}
	}
	dir := t.TempDir()
	req.Target.Path = filepath.Join(dir, "target.ftrace")
	if err := os.WriteFile(req.Target.Path, []byte(trace.String()), 0600); err != nil {
		t.Fatal(err)
	}
	selected, err := tool.PrepareWorkbenchFrame(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	frame := selected.Workbench
	var found *types.WorkbenchFrameDifference
	for i := range frame.PairedDifferences {
		if frame.PairedDifferences[i].Mechanism == "cpu_scheduling_delay" {
			found = &frame.PairedDifferences[i]
			break
		}
	}
	if found == nil || frame.PairedPriority != nil || found.Target.Identity != "worker" || found.Target.AmountNS != 9_000_000 ||
		found.Baseline.AmountNS != 3_000_000 || found.ImpactNS != 6_000_000 || found.BaselineStatus != "measured" ||
		len(found.Target.Lines) == 0 || len(found.Baseline.Lines) == 0 {
		t.Fatalf("paired scheduler finding missing or incorrect: %+v, missing: %v", found, frame.Missing)
	}
	ctx := blobEscapeObservationOnlyContext(t, types.NewMutableState("frame-competitor"))
	ctx.AnalysisIR.RequestModel.NativeFrameSelection = selected
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Kind: types.BlockSummary, Text: "已核对同一业务步骤的两个帧窗口。"}}}
	report := RenderAnswerDocumentWithLastMileSupplements(ctx, doc, nil, "zh")
	mdPath, htmlPath, jsonPath := filepath.Join(dir, "report.md"), filepath.Join(dir, "report.html"), filepath.Join(dir, "root-causes.json")
	outputdump.SetExplicitReport(outputdump.ExplicitReport{MarkdownPath: mdPath, HTMLPath: htmlPath, RootCauseJSONPath: jsonPath, WorkbenchFrame: frame, SuppressDefaultDir: true})
	t.Cleanup(func() { outputdump.SetExplicitReport(outputdump.ExplicitReport{}) })
	outputdump.WriteResult(outputdump.Args{Request: "对比目标与基线闭合帧", Answer: report, Language: "zh", HasTrace: true})
	for _, path := range []string{mdPath, htmlPath} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"成对帧差异归因", "调度竞争", "worker", "9.000 ms", "3.000 ms", "+6.000 ms"} {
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
	if err := json.Unmarshal(data, &output); err != nil || output.WorkbenchFrame == nil ||
		len(output.WorkbenchFrame.PairedDifferences) == 0 || output.WorkbenchFrame.PairedDifferences[0].ImpactNS != 6_000_000 {
		t.Fatalf("published JSON missing paired measured impact: %v\n%s", err, data)
	}
}
