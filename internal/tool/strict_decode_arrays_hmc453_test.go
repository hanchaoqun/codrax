package tool

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC453PublicScalarArraySyntax(t *testing.T) {
	for _, tc := range []struct {
		name, raw, path, example string
		execute                  func(*types.BusContext, json.RawMessage) (types.ToolResult, error)
	}{
		{"analysis", `{"required_files":[{"requested_dimension_indices":{"item":73921}}]}`, "required_files[0].requested_dimension_indices", "[1]", (&EmitAnalysis{}).Execute},
		{"evidence", `{"items":[{},{"requested_dimension_indices":{"item":"73921"}}]}`, "items[1].requested_dimension_indices", "[1]", (&EmitEvidence{}).Execute},
		{"patch", `{"replace_blocks":[{"id":"s1","kind":"summary","requested_dimension_indices":{"item":"73921"}}]}`, "replace_blocks[0].requested_dimension_indices", "[1]", (&EmitAnswerDocumentPatch{}).Execute},
		{"answer", `{"blocks":[{"kind":"summary","requested_dimension_indices":{"value":73921}}]}`, "blocks[0].requested_dimension_indices", "[1]", (&EmitAnswerDocument{}).Execute},
		{"run", `{"verification_probe":{"changed_symbol_refs":{"item":"path:73921.py"}}}`, "verification_probe.changed_symbol_refs", `["text"]`, (&RunTests{}).Execute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := newPatchTestBusContext()
			before := ctx.Mutable.AnswerDocumentV2()
			raw := json.RawMessage(tc.raw)
			r, err := tc.execute(ctx, raw)
			if r.Success || r.Repair == nil || !slices.Contains(r.Repair.Fields, tc.path) || string(raw) != tc.raw ||
				!reflect.DeepEqual(before, ctx.Mutable.AnswerDocumentV2()) || len(ctx.Mutable.EmittedEvidence()) != 0 {
				t.Fatalf("expected indexed rejection without mutation: %v / %+v", err, r)
			}
			for _, text := range []string{r.Summary, r.Repair.Hint} {
				if !strings.Contains(text, tc.example) || !strings.Contains(text, "no item wrapper") || strings.Contains(text, "73921") {
					t.Errorf("missing shape-only native array example: %s", text)
				}
			}
		})
	}
}

func TestHMC453PlanProbeArraySyntax(t *testing.T) {
	for name, emit := range map[string]func(*types.BusContext, json.RawMessage) (types.ToolResult, error){
		"full": (&EmitChangePlan{}).Execute, "skeleton": (&EmitPlanSkeleton{}).Execute,
	} {
		for _, field := range []string{"changed_symbol_refs", "contract_refs"} {
			t.Run(name+"/"+field, func(t *testing.T) {
				ctx := newTestBusCtx()
				raw := json.RawMessage(`{"request":"test","summary":"preserve intended values","verification_probes":[{"` + field + `":{"item":"private-reference"}}]}`)
				r, err := emit(ctx, raw)
				pack, ok := types.PlanRepairPackFromToolResult(r)
				if err == nil || r.Success || !ok || pack.ReasonCode != "strict_decode_failed" ||
					!slices.Contains(pack.FailingFieldPaths, "$.verification_probes[]."+field) ||
					ctx.Mutable.ChangePlan() != nil || ctx.Mutable.PartialChangePlan() != nil {
					t.Fatalf("lost typed rejection: %v / %+v", err, pack)
				}
				for _, text := range []string{r.Summary, err.Error(), pack.RetryInstruction} {
					if !strings.Contains(text, `["text"]`) || !strings.Contains(text, "no item wrapper") || strings.Contains(text, "private-reference") {
						t.Errorf("missing shape-only string example: %s", text)
					}
				}
			})
		}
	}
}

func TestHMC453ArraySyntaxBoundaries(t *testing.T) {
	var dst struct {
		IDs     []int      `json:"ids"`
		More    []int      `json:"more"`
		Flags   []bool     `json:"flags"`
		Weights []float64  `json:"weights"`
		Rows    []struct{} `json:"rows"`
	}
	raw := json.RawMessage(`{"ids":{},"more":{},"flags":{},"weights":{}}`)
	_, r, err := decodeStrictNormalizedToolParams("example", raw, &dst, nil)
	if err == nil || r == nil || r.Repair == nil {
		t.Fatal("wrong native shapes must reject")
	}
	for _, want := range []string{"[1]", "[true]", "[1.5]", "no item wrapper"} {
		if strings.Count(r.Repair.Hint, want) != 1 {
			t.Errorf("expected one example per scalar kind: %s", r.Repair.Hint)
		}
	}
	for _, bad := range []string{`{"ids":[{}]}`, `{"ids":"wrong"}`, `{"rows":{}}`, `{"unknown":{}}`} {
		_, r, err := decodeStrictNormalizedToolParams("example", json.RawMessage(bad), &dst, nil)
		if err == nil || r == nil || strings.Contains(r.Summary, "no item wrapper") {
			t.Errorf("wrong rejection lane: %s / %+v", bad, r)
		}
	}
	_, r, err = decodeStrictNormalizedToolParams("example", json.RawMessage(`{"ids":[73921],"more":[1,2],"flags":[false],"weights":[0.25]}`), &dst, nil)
	if err != nil || r != nil || !slices.Equal(dst.IDs, []int{73921}) || !slices.Equal(dst.More, []int{1, 2}) {
		t.Fatalf("explicit native retry changed values: %v / %+v", err, dst)
	}
}
