package tool

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC455PlanArrayRoster(t *testing.T) {
	for name, emit := range map[string]func(*types.BusContext, json.RawMessage) (types.ToolResult, error){
		"full": (&EmitChangePlan{}).Execute, "skeleton": (&EmitPlanSkeleton{}).Execute,
	} {
		t.Run(name, func(t *testing.T) {
			bus := newTestBusCtx()
			const payload = `{"request":"test","summary":"check all references",
				"verification_probes":[{"changed_symbol_refs":{"item":"private-ref"},"contract_refs":{"item":"private-ref"}},
				{"changed_symbol_refs":["valid"],"placement_refs":{},"expected_stdout":["ok",42]}],
				"project_test_observations":[{"contract_refs":{"item":"private-ref"}}],
				"changes":[{},{"depends_on":[{"item":"private-ref"}]}]}`
			raw := json.RawMessage(payload)
			res, err := emit(bus, raw)
			pack := mustPlanRepairPack(t, res)
			if err == nil || res.Success || pack.ReasonCode != "strict_decode_failed" || string(raw) != payload ||
				bus.Mutable.ChangePlan() != nil || bus.Mutable.PartialChangePlan() != nil {
				t.Fatal("shape feedback must not convert or stage the rejected plan")
			}
			if !slices.Contains(pack.FailingFieldPaths, "$.verification_probes[].changed_symbol_refs") ||
				pack.Metadata["tool_repair_code"] != "plan_string_array_shape" {
				t.Fatalf("lost original array repair: %+v", pack)
			}
			for _, path := range []string{
				"$.verification_probes[0].changed_symbol_refs", "$.verification_probes[0].contract_refs",
				"$.verification_probes[1].placement_refs", "$.verification_probes[1].expected_stdout[1]",
				"$.project_test_observations[0].contract_refs", "$.changes[1].depends_on[0]",
			} {
				if !slices.Contains(pack.FailingFieldPaths, path) || !slices.Contains(res.Repair.Fields, path) ||
					!strings.Contains(err.Error(), path) || !strings.Contains(res.Summary, path) {
					t.Errorf("missing indexed path %s in rejection: %v, %v", path, pack.FailingFieldPaths, err)
				}
			}
			for _, text := range []string{err.Error(), res.Repair.Hint, pack.RetryInstruction} {
				if strings.Count(text, `["text"]`) != 1 || strings.Count(text, "no item wrapper") != 1 ||
					strings.Contains(text, "private-ref") || strings.Contains(text, "verification_probes[1].changed_symbol_refs") {
					t.Errorf("expected one syntax lesson and no rejected data: %s", text)
				}
			}
		})
	}
}

func TestHMC455PlanArrayBoundaries(t *testing.T) {
	const head = `{"request":"verify the proposed update","summary":"preserve all the submitted entries",`
	var rows []string
	for i := 0; i < 15; i++ {
		rows = append(rows, fmt.Sprintf(`{"changed_symbol_refs":{"item":%d}}`, i))
	}
	bus := newTestBusCtx()
	emit := (&EmitChangePlan{}).Execute
	res, err := emit(bus, json.RawMessage(head+`"changes":[{"verification_probes":[`+strings.Join(rows, ",")+`]}]}`))
	pack := mustPlanRepairPack(t, res)
	if err == nil || !slices.Contains(pack.FailingFieldPaths, "$.changes[0].verification_probes[11].changed_symbol_refs") ||
		strings.Contains(res.Summary, "verification_probes[12]") || !strings.Contains(err.Error(), "additional shape mismatches omitted=3") {
		t.Fatalf("expected bounded roster including local probes: %v", err)
	}
	res, err = emit(bus, json.RawMessage(head+`"verification_probes":[{"expected_stdout":[false],"contract_refs":{}}]}`))
	pack = mustPlanRepairPack(t, res)
	if err == nil || !slices.Contains(pack.FailingFieldPaths, "$.verification_probes[0].contract_refs") ||
		!strings.Contains(pack.RetryInstruction, "silent assertions") || !strings.Contains(pack.RetryInstruction, "array element") {
		t.Fatalf("lost specific stdout lesson or sibling: %+v", pack)
	}
	res, err = emit(bus, json.RawMessage(head+`"unknown":{},"verification_probes":[{"contract_refs":{}}]}`))
	pack = mustPlanRepairPack(t, res)
	if err == nil || pack.Metadata["tool_repair_code"] != "tool_param_unknown_field" || strings.Contains(err.Error(), "no item wrapper") {
		t.Fatalf("overwrote higher-priority repair: %+v", pack)
	}
}
