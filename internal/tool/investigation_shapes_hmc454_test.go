package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/loginput"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC454PublicRowBudget(t *testing.T) {
	emit := &EmitInvestigationComplete{}
	const advice = "Per unit: up to 8 distinct observation_id/view pairs. Combine compared groups in one row_indices array per pair (1–32 unique original zero-based indices). Split independent findings across units, never truncate support."
	if strings.Count(string(emit.Parameters()), advice) != 1 {
		t.Error("initial schema must explain both budgets and same-table groups once")
	}
	for _, mode := range []string{"standard", "compact", "implicit"} {
		t.Run(mode, func(t *testing.T) {
			ctx := nativeMeasurementHandoffContext(t)
			if mode != "standard" {
				var err error
				ctx.AttachedTraceMaterial, err = traceinput.Prepare(context.Background(), traceinput.Options{
					InputPath:     "../../eval/fixtures/hmosperf_io_request_latency_distribution/events.systrace",
					RuntimeAnchor: t.TempDir(), PreviewBytes: 1024,
				})
				if err != nil {
					t.Fatal(err)
				}
				const frame = `{"record_kind":"frame","side":"target","metric_kind":"jank","count":1,"thread_id":42,"start_ns":1000000000,"end_ns":14000000000,"observation_id":"o","source_id":"s","frame_metrics":{"duration_ns":13000000000}}`
				ctx.AttachedLogCatalog, err = loginput.Prepare(context.Background(), []loginput.Input{{Name: "frame", Data: []byte(frame)}}, loginput.Options{})
				if err != nil || !UsesCompactNativeFactHandoff(ctx) {
					t.Fatalf("missing compact capability: %v", err)
				}
			}
			choices := NativeFactHandoffChoices(ctx)
			if len(choices) == 0 {
				t.Fatal("public query did not produce a measurement")
			}
			ref := types.InvestigationNativeRowReference{ObservationID: choices[0].ObservationID, View: choices[0].View, RowIndices: []int{0}}
			submit := func(refs []types.InvestigationNativeRowReference) types.ToolResult {
				h := map[string]any{"interpretation_units": []types.InvestigationInterpretationUnit{
					{Text: "Scope boundary."}, {Text: "private explanation", NativeRefs: refs},
				}}
				switch mode {
				case "standard":
					h["runtime_measurements"] = choices[:1]
				case "compact":
					h["measurement_refs"] = []string{NativeFactMeasurementRef(choices[0])}
				}
				raw, _ := json.Marshal(map[string]any{"reason": "Complete.", "confidence": "high", "result_kind": "resolved", "native_fact_handoff": h})
				r, err := emit.Execute(ctx, raw)
				if err != nil {
					t.Fatal(err)
				}
				return r
			}
			over := ref
			over.RowIndices = make([]int, 35)
			for i := range over.RowIndices {
				over.RowIndices[i] = i
			}
			many := make([]types.InvestigationNativeRowReference, 9)
			for i := range many {
				many[i] = ref
			}
			for _, tc := range []struct {
				refs  []types.InvestigationNativeRowReference
				check string
				at    int
			}{
				{[]types.InvestigationNativeRowReference{over}, `"submitted_count":35,"max_indices":32`, 0},
				{many, `"submitted_count":9,"max_refs":8`, 8},
			} {
				r := submit(tc.refs)
				if r.Success || r.Repair == nil || !strings.Contains(r.Summary, "invalid_unit_shape") || ctx.Mutable.AcceptedInvestigationNativeFactHandoff() != nil {
					t.Fatal("invalid shape must remain rejected without acceptance")
				}
				report := r.Repair.Metadata["native_row_repairs"]
				var rows types.InvestigationNativeRowRepairs
				if json.Unmarshal([]byte(report), &rows) != nil || len(rows.Entries) != 1 || rows.Entries[0].UnitIndex != 1 ||
					rows.Entries[0].RefIndex != tc.at || !strings.Contains(report, tc.check) || strings.Count(r.Repair.Hint, advice) != 1 ||
					strings.Contains(r.Summary, ref.ObservationID) || strings.Contains(r.Summary, "private explanation") || !strings.Contains(r.Summary, report) {
					t.Errorf("missing or over-disclosed budget repair: %s", report)
				}
				if mode != "standard" && (strings.Contains(report, "row_count") || strings.Contains(report, "view") ||
					strings.Contains(r.Repair.Metadata["current_runtime_measurements"], ref.ObservationID) || r.Repair.Metadata["invalid_native_rows"] != "") {
					t.Fatal("structural repair cannot bind rows or start a single-row patch")
				}
			}
			for _, bad := range [][]int{{-1}, {0, 0}} {
				invalid := ref
				invalid.RowIndices = bad
				r := submit([]types.InvestigationNativeRowReference{invalid})
				var rows types.InvestigationNativeRowRepairs
				if r.Success || r.Repair == nil || json.Unmarshal([]byte(r.Repair.Metadata["native_row_repairs"]), &rows) != nil ||
					len(rows.Entries) != 1 || rows.Entries[0].RowPosition == nil || *rows.Entries[0].RowPosition != len(bad)-1 ||
					(rows.Entries[0].RowCount != nil) != (mode == "standard") {
					t.Error("bad index must retain its exact position without granting a table")
				}
			}
			if r := submit([]types.InvestigationNativeRowReference{ref, ref}); r.Success || !strings.Contains(r.Summary, "duplicate_view") || strings.Count(r.Summary, advice) != 1 {
				t.Error("duplicate view must still fail with actionable guidance")
			}
			if r := submit([]types.InvestigationNativeRowReference{ref}); !r.Success {
				t.Fatalf("legal retry rejected: %s", r.Summary)
			}
		})
	}
}
