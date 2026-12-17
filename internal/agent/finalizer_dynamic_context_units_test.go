package agent

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

// The finalizer's dynamic context is built from registered units. A unit
// declares what the builder has to know about it; the builder reads that
// declaration and never the unit's name. The names themselves are diagnostic:
// the operator log and the dispatch clock's checkpoints print them, so they
// stay what they were.

var dynamicContextUnitNamesInBuildOrder = []string{
	"retry_state",
	"saved_frame_evidence",
	"semantic_view",
	"block_contract",
	"exclusion_policy",
	"candidate_roles",
	"mechanism_anchors",
	"call_chain_endpoint_boundary",
	"call_chain_target_discovery",
	"local_fact_order",
	"visible_anchor_whitelist",
	"error_granularity",
	"diagram_contract_resolve",
	"diagram_contract_prompt",
	"diagram_seeds",
	"diagram_first_pass_skeleton",
	"config_trace_role_coverage",
	"capability_surface",
	"facet_coverage",
	"exact_resolution",
	"answer_intent_contract",
	"requested_answer_dimensions",
	"requested_dimension_evidence_ownership",
	"current_run_stage_lane_authority",
	"current_source_explanation_profile",
	"claim_bindings",
	"runtime_trace_decision_handoff",
	"runtime_enumeration_authority",
	"observation_ledger",
	"command_measurement_evidence_path",
	"perf_threshold_provenance",
	"target_wait_occurrence_authority",
	"source_inventory_handoff",
	"accepted_closure",
	"typed_tool_handoff",
	"investigation_narrative_handoff",
	"aggregate_facts",
	"principal_member_set_contract",
	"typed_relation_source_roles",
	"relation_surface_handoff",
	"mechanism_relation_authority",
	"runtime_grounding_disposition",
	"referenced_artifact_lines",
	"runtime_trace_answer_guidance",
	"current_status_diagnostic",
	"inactive_scope_disclosure",
	"support_plan",
	"log_source_drift",
	"external_observation_seeds",
	"typed_exploration_enrichment",
	"principal_answer_boundary",
	"runtime_trace_principal_value_authority",
	"submission_checklist",
	"step_backbone",
	"enumeration_boundary",
	"scalar_lookup_discipline",
	"enumeration_slate",
	"source_header_contexts",
	"multi_topic_structure",
	"multi_topic_evidence_ownership",
	"diagram_structural_composition_handoff",
	"call_chain_final_evidence_boundary",
	"runtime_perf_sample_statistical_boundary",
	"runtime_target_cpu_identity_boundary",
	"runtime_trace_final_decision_boundary",
	"runtime_bounded_fact_final_reader_handoff",
	"runtime_log_peer_final_decision_boundary",
}

// The two units that are sized against everything the first pass rendered.
var dynamicContextSecondPassUnitNames = map[string]bool{
	"observation_ledger":              true,
	"investigation_narrative_handoff": true,
}

func TestDynamicContextUnitsKeepTheirNamesAndDeclareTheirPass(t *testing.T) {
	if len(answerDocDynamicContextUnits) != len(dynamicContextUnitNamesInBuildOrder) {
		t.Fatalf("registered units = %d, want %d", len(answerDocDynamicContextUnits), len(dynamicContextUnitNamesInBuildOrder))
	}
	seen := map[dynamicContextUnitID]bool{}
	for i, unit := range answerDocDynamicContextUnits {
		want := dynamicContextUnitNamesInBuildOrder[i]
		if string(unit.ID) != want {
			t.Errorf("unit %d is named %q, want %q", i, unit.ID, want)
		}
		if seen[unit.ID] {
			t.Errorf("unit %q is registered twice", unit.ID)
		}
		seen[unit.ID] = true
		if unit.SecondPass != dynamicContextSecondPassUnitNames[want] {
			t.Errorf("unit %q declares second pass = %v, want %v", unit.ID, unit.SecondPass, dynamicContextSecondPassUnitNames[want])
		}
	}
}

// dynamicContextRegistrationsInSource returns, in source order, the unit
// each registration call of the builder passes. A registration that passes
// anything but a declared unit is reported as "".
func dynamicContextRegistrationsInSource(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "answer_document_evaluator.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	unitArgument := map[string]int{"appendSection": 1, "appendEquivalentSection": 1, "runSection": 0}
	var units []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "buildInitialInstruction" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			method, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			receiver, ok := method.X.(*ast.Ident)
			index, registers := unitArgument[method.Sel.Name]
			if !ok || receiver.Name != "trace" || !registers {
				return true
			}
			name := ""
			if index < len(call.Args) {
				if unit, ok := call.Args[index].(*ast.Ident); ok {
					name = unit.Name
				}
			}
			units = append(units, name)
			return true
		})
	}
	return units
}

// dynamicContextUnitTableInSource returns the identifiers the unit table
// lists, in order.
func dynamicContextUnitTableInSource(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "finalizer_dynamic_context_units.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var units []string
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || spec.Names[0].Name != "answerDocDynamicContextUnits" || len(spec.Values) != 1 {
			return true
		}
		table, ok := spec.Values[0].(*ast.CompositeLit)
		if !ok {
			t.Fatal("the unit table is not a literal list")
		}
		for _, element := range table.Elts {
			unit, ok := element.(*ast.Ident)
			if !ok {
				t.Fatal("the unit table lists something that is not a declared unit")
			}
			units = append(units, unit.Name)
		}
		return false
	})
	return units
}

// The table is the builder's registration order: every registration in the
// builder passes one declared unit, each unit is registered once, and the
// table lists them as the builder reaches them.
func TestDynamicContextUnitTableIsTheBuildersRegistrationOrder(t *testing.T) {
	registered := dynamicContextRegistrationsInSource(t)
	table := dynamicContextUnitTableInSource(t)
	if len(registered) != len(dynamicContextUnitNamesInBuildOrder) {
		t.Fatalf("the builder registers %d units, want %d", len(registered), len(dynamicContextUnitNamesInBuildOrder))
	}
	if len(table) != len(registered) {
		t.Fatalf("the table lists %d units, the builder registers %d", len(table), len(registered))
	}
	for i := range registered {
		if registered[i] == "" {
			t.Fatalf("registration %d of the builder does not pass a declared unit", i)
		}
		if registered[i] != table[i] {
			t.Fatalf("registration %d of the builder passes %s, the table lists %s there", i, registered[i], table[i])
		}
	}
}

// A unit goes to the second pass because it declares so. A unit that carries
// the ledger's name without the declaration is rendered where it stands, and
// a unit of any other name that declares it waits.
func TestDynamicContextSecondPassIsDeclaredByTheUnitNotReadFromItsName(t *testing.T) {
	build := func(budget *finalizerPromptBudget, unit dynamicContextUnit) (afterFirstPass, finished string, renders int) {
		trace := newAnswerDocDynamicTrace(&types.AgentContext{})
		trace.promptBudget = budget
		var b strings.Builder
		b.WriteString("before\n")
		if !trace.appendSection(&b, unit, func() string { renders++; return "unit-text" }) {
			t.Fatal("the unit was not registered")
		}
		b.WriteString("after\n")
		afterFirstPass = b.String()
		return afterFirstPass, trace.finishBudgeted(afterFirstPass), renders
	}
	budget := func() *finalizerPromptBudget {
		return &finalizerPromptBudget{RequestAllocationBytes: 100000, DynamicAllocatedBytes: 100000}
	}

	first, finished, renders := build(budget(), dynamicContextUnit{ID: "any_other_name", SecondPass: true})
	if strings.Contains(first, "unit-text") {
		t.Fatalf("a unit that declares the second pass was rendered in the first: %q", first)
	}
	if renders != 1 || finished != "before\n\nunit-text\n\nafter\n" {
		t.Fatalf("a unit that declares the second pass must be rendered once at its position: renders=%d %q", renders, finished)
	}

	first, finished, renders = build(budget(), dynamicContextUnit{ID: "observation_ledger"})
	if renders != 1 || first != "before\n\nunit-textafter\n" || finished != first {
		t.Fatalf("a unit that does not declare the second pass must be rendered where it stands: renders=%d first=%q finished=%q", renders, first, finished)
	}

	// Without a byte allocation there is nothing to size against: the unit is
	// rendered in place whatever it declares.
	first, finished, renders = build(nil, dynamicContextUnit{ID: "observation_ledger", SecondPass: true})
	if renders != 1 || first != "before\n\nunit-textafter\n" || finished != first {
		t.Fatalf("without an allocation a second-pass unit must be rendered in place: renders=%d first=%q finished=%q", renders, first, finished)
	}
}

// Through the public entry: the checkpoints a dispatch reports name
// registered units, the first pass reaches them in table order, and the
// second pass reaches exactly the units that declare it, in table order.
func TestDynamicContextCheckpointsNameRegisteredUnitsInBuildOrder(t *testing.T) {
	position := map[string]int{}
	for i, unit := range answerDocDynamicContextUnits {
		position[string(unit.ID)] = i
	}
	var seen []DynamicContextCheckpoint
	dynamicContextClockRequest(t, func(at DynamicContextCheckpoint) time.Duration {
		seen = append(seen, at)
		return 0
	})
	if len(seen) == 0 {
		t.Fatal("the dispatch reported no checkpoint")
	}
	last := map[bool]int{false: -1, true: -1}
	var secondPass []string
	for _, at := range seen {
		index, registered := position[at.Unit]
		if !registered {
			t.Fatalf("checkpoint names %q, which is not a registered unit", at.Unit)
		}
		if index < last[at.Deferred] {
			t.Fatalf("checkpoint %q (second pass %v) came after a later unit of the table", at.Unit, at.Deferred)
		}
		last[at.Deferred] = index
		if at.Deferred {
			if !answerDocDynamicContextUnits[index].SecondPass {
				t.Fatalf("unit %q reached the second pass without declaring it", at.Unit)
			}
			secondPass = append(secondPass, at.Unit)
		}
	}
	if got, want := strings.Join(secondPass, ","), "observation_ledger,investigation_narrative_handoff"; got != want {
		t.Fatalf("second pass rendered %q, want %q", got, want)
	}
}
