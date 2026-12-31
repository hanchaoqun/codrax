package tool

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hanchaoqun/codrax/internal/logging"
	"github.com/hanchaoqun/codrax/internal/types"
)

// EmitWriteAnalysis is the write_analyzer agent's structured exit
// channel. The LLM characterises the user's code-change request and
// emits a WriteAnalysisIR via this tool. The system validates the
// emit and stores it on Mutable.SetWriteAnalysisIR — downstream
// write agents (planner / coder / verifier / reflector) read from
// there.
//
// Mirror of EmitPerfTrace's shape: ReadOnly + NonEvidenceTool because
// the emission mutates BusContext but produces no citable repo fact.
// The tool is only registered for the write_analyzer agent's tool
// allowlist (BaseAgent.toolset) so a stray call from a read-mode
// agent is structurally impossible.
type EmitWriteAnalysis struct {
	ReadOnly
	NonEvidenceTool
}

type emitWriteAnalysisParams struct {
	RawRequest         string                          `json:"raw_request"`
	Task               emitWriteAnalysisTask           `json:"task"`
	Risk               emitWriteAnalysisRisk           `json:"risk"`
	ScopeAnchors       []string                        `json:"scope_anchors,omitempty"`
	Constraints        []emitWriteAnalysisConstraint   `json:"constraints,omitempty"`
	ExpectedOutcomes   []string                        `json:"expected_outcomes,omitempty"`
	BehaviorContracts  []types.WriteBehaviorContract   `json:"behavior_contracts,omitempty"`
	CommandInvocations json.RawMessage                 `json:"command_invocations,omitempty"`
	PhaseProposal      *emitWriteAnalysisPhaseProposal `json:"phase_proposal,omitempty"`
	ApplicablePitfalls []string                        `json:"applicable_pitfalls,omitempty"`
}

type emitWriteAnalysisTask struct {
	Kind    string `json:"kind"`
	Scope   string `json:"scope"`
	Summary string `json:"summary"`
}

type emitWriteAnalysisRisk struct {
	AffectsPublicAPI   bool   `json:"affects_public_api"`
	ChangesPersistence bool   `json:"changes_persistence"`
	ChangesBuildSystem bool   `json:"changes_build_system"`
	Overall            string `json:"overall"`
}

type emitWriteAnalysisConstraint struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	Note   string `json:"note,omitempty"`
}

type emitWriteAnalysisPhaseProposal struct {
	Split  string                       `json:"split"`
	Phases []emitWriteAnalysisPhaseSeed `json:"phases,omitempty"`
}

type emitWriteAnalysisPhaseSeed struct {
	Goal             string   `json:"goal"`
	RoughTargetPaths []string `json:"rough_target_paths,omitempty"`
}

// Name returns the tool's stable identifier.
func (t *EmitWriteAnalysis) Name() string { return "emit_write_analysis" }

// Description — one short sentence; strategy guidance lives in
// write-analysis-skill.
func (t *EmitWriteAnalysis) Description() string {
	return types.WriteAnalysisJSONShapeFirstTeaching + " " +
		"Emits the structured write-analysis record characterising the user's code-change request: task category, scope, risk, constraints, and expected outcomes. Call EXACTLY once per dispatch. " +
		"The system validates enum values + cross-field consistency before storing the IR — invalid emits are rejected with the schema reminder so the next attempt can correct."
}

// Parameters returns the strict JSON schema.
func (t *EmitWriteAnalysis) Parameters() json.RawMessage {
	emitWriteAnalysisSchemaOnce.Do(buildEmitWriteAnalysisSchemaBytes)
	return emitWriteAnalysisSchemaCache
}

var (
	emitWriteAnalysisSchemaOnce  sync.Once
	emitWriteAnalysisSchemaCache json.RawMessage
)

func buildEmitWriteAnalysisSchemaBytes() {
	schema := buildEmitWriteAnalysisSchema()
	raw, err := json.Marshal(schema)
	if err != nil {
		emitWriteAnalysisSchemaCache = json.RawMessage(fmt.Sprintf(
			`{"type":"object","description":"emit_write_analysis schema build failed: %s"}`, err))
		return
	}
	emitWriteAnalysisSchemaCache = raw
}

// Execute parses + validates + stores WriteAnalysisIR on MutableState.
func (t *EmitWriteAnalysis) Execute(ctx *types.BusContext, params json.RawMessage) (result types.ToolResult, err error) {
	// V2-3 fold-in (§40.44): ONE result-exit choke point — the overridden
	// raw_request echo is disclosed on whichever result this call returns.
	carriers := newOptionalCarrierLedger(t.Name())
	defer func() { result = carriers.finalize(result) }()
	if ctx == nil || ctx.Mutable == nil {
		return types.ToolResult{
			ToolName:  t.Name(),
			Success:   false,
			Summary:   "emit_write_analysis requires a writable context",
			Timestamp: time.Now(),
		}, nil
	}

	params = applyStructuredPayloadCompat(t.Name(), params, t.Parameters())

	var p emitWriteAnalysisParams
	dec := json.NewDecoder(strings.NewReader(string(params)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return failStrictDecodeWithError(t.Name(), time.Now(), err, nil, params)
	}

	// RawRequest is system-owned authority. Older providers may still echo the
	// field for wire compatibility, but the model must not be able to add an
	// invented expected value to its echo and thereby make that value look
	// request-grounded to downstream quality gates. Prefer the exact current
	// objective and use the payload only for legacy/direct callers that have no
	// objective. Task.Summary remains model-authored presentation metadata.
	currentObjective := strings.TrimSpace(types.StripConversationPrefix(ctx.Mutable.Objective()))
	rawRequest := currentObjective
	if rawRequest == "" {
		rawRequest = strings.TrimSpace(p.RawRequest)
	}
	if rawRequest == "" {
		return errResult(t.Name(), "emit_write_analysis rejected: raw_request is empty"), nil
	}
	// V2-3 (§40.19): the echo is an optional carrier; when the system's
	// current-request authority overrides it, the model is told on the
	// returned result rather than only in the log.
	if echoed := strings.TrimSpace(p.RawRequest); echoed != "" && echoed != rawRequest {
		carriers.ignored("raw_request",
			"ignored raw_request echo because the system's current-request authority differs; the analysis is bound to the current request as the system holds it")
	}
	if strings.TrimSpace(p.Task.Summary) == "" {
		return errResult(t.Name(), "emit_write_analysis rejected: task.summary is empty"), nil
	}

	// Enum validation with deterministic fall-back. Unknown values
	// fall back to the safest option rather than rejecting — keeps
	// the LLM moving forward when it is creative with labels.
	taskKind := types.WriteTaskKind(strings.ToLower(strings.TrimSpace(p.Task.Kind)))
	if !types.IsKnownWriteTaskKind(string(taskKind)) {
		taskKind = types.WriteTaskMisc
	}
	scope := types.WriteScope(strings.ToLower(strings.TrimSpace(p.Task.Scope)))
	if !types.IsKnownWriteScope(string(scope)) {
		scope = types.ScopeMicro
	}
	overall := types.WriteRiskBand(strings.ToLower(strings.TrimSpace(p.Risk.Overall)))
	if !types.IsKnownWriteRiskBand(string(overall)) {
		overall = types.RiskBandLow
	}

	// Phase proposal validation. A "sequential" split with fewer than
	// 2 phases collapses to "single" — a single-phase sequential
	// proposal is a contradiction and the planner should treat it as
	// a normal one-shot plan.
	phase := types.PhaseProposal{Split: "single"}
	if p.PhaseProposal != nil {
		split := strings.ToLower(strings.TrimSpace(p.PhaseProposal.Split))
		if !types.IsKnownPhaseSplit(split) {
			split = "single"
		}
		seeds := make([]types.PhaseSeed, 0, len(p.PhaseProposal.Phases))
		for _, s := range p.PhaseProposal.Phases {
			if strings.TrimSpace(s.Goal) == "" {
				continue
			}
			seeds = append(seeds, types.PhaseSeed{
				Goal:             strings.TrimSpace(s.Goal),
				RoughTargetPaths: dedupAndTrim(s.RoughTargetPaths),
			})
		}
		if (split == "sequential" || split == "parallel") && len(seeds) < 2 {
			split = "single"
			seeds = nil
		}
		// Hard-cap phase count at the operator-tunable resolved
		// maximum (default MaxPhasesPerGroup=5; yaml override
		// `pipeline_max_phases_per_run` clamped to
		// MaxPhasesPerGroupCeil=12). Real-world multi-phase
		// tasks are 2-3 phases; >5 almost always means the LLM
		// mis-classified what should be a single phase as
		// multiple. Truncate rather than reject so a near-cap
		// emit doesn't fail the entire dispatch.
		maxPhases := types.ResolvedMaxPhases()
		if len(seeds) > maxPhases {
			logging.Warning("[emit_write_analysis] phase proposal had %d phases; capping at %d",
				len(seeds), maxPhases)
			seeds = seeds[:maxPhases]
		}
		phase.Split = split
		phase.Phases = seeds
	}

	// Constraint normalisation. Drop entries with empty Kind — the
	// LLM occasionally emits placeholder rows when no real constraint
	// applies; let those go cleanly.
	constraints := make([]types.WriteConstraint, 0, len(p.Constraints))
	existingTests := 0
	for i, c := range p.Constraints {
		if strings.TrimSpace(c.Kind) == "" {
			continue
		}
		kind := strings.TrimSpace(c.Kind)
		target := strings.TrimSpace(c.Target)
		if kind == types.WriteConstraintRunExistingTest {
			existingTests++
			canonical, ok := protectedBaselineExactPath(target)
			if !ok || len(canonical) > 4096 || strings.ContainsAny(canonical, "*?[]{}") || !protectedBaselineObservedInCurrentRepository(ctx, canonical) || existingTests > types.MaxRequiredExistingTests {
				return errResult(t.Name(), fmt.Sprintf("emit_write_analysis rejected: constraints[%d] kind=run_existing_test requires one exact regular file successfully read in this dispatch from the current repository; at most %d execution requirements are supported. Read the requested test file and retain the requirement. A readable file without a supported native selector remains unverified, not an executable test by assumption.", i, types.MaxRequiredExistingTests)), nil
			}
			target = canonical
		}
		if kind == "preserve_regression_test" {
			canonical, ok := protectedBaselineExactPath(target)
			if !ok || protectedBaselineTargetIsDirectory(ctx, canonical) {
				return errResult(t.Name(), fmt.Sprintf(
					"emit_write_analysis rejected: constraints[%d] kind=preserve_regression_test requires target to be one exact repo-relative test file path (not a directory, glob, or symbol locator), got %q; keep symbol/input details in note instead",
					i, target)), nil
			}
			conventionalTestPath := !strings.ContainsAny(canonical, "*?[]{}") && types.LooksLikeTestFilePath(canonical)
			if !conventionalTestPath && !protectedBaselineObservedInCurrentRepository(ctx, canonical) {
				return errResult(t.Name(), fmt.Sprintf(
					"emit_write_analysis rejected: constraints[%d] kind=preserve_regression_test requires one exact repo-relative test file path or an explicitly protected baseline file successfully read in this dispatch from the current repository; %q has no matching current read. Read that exact existing file with read_file, then retain the same constraint; do not remove the protection or rename the path to fit a test naming convention. This protects baseline bytes, not test identity or execution proof.", i, target)), nil
			}
			target = canonical
		}
		constraints = append(constraints, types.WriteConstraint{
			Kind:   kind,
			Target: target,
			Note:   strings.TrimSpace(c.Note),
		})
	}

	expectedOutcomes := dedupAndTrim(p.ExpectedOutcomes)
	if msg := validateWriteBehaviorContractEnums(p.BehaviorContracts); msg != "" {
		return errResult(t.Name(), msg), nil
	}
	invocations, reports, err := decodeWriteRequestedInvocations(p.CommandInvocations)
	if err != nil {
		return errResult(t.Name(), "emit_write_analysis rejected: "+err.Error()), nil
	}
	if err := validateWriteInvocationSpecs(invocations, p.BehaviorContracts); err != nil {
		return errResult(t.Name(), "emit_write_analysis rejected: "+err.Error()), nil
	}
	citations := indexWriteCommandCitations(invocations, p.Constraints)
	if repair := writeInvocationOwnershipRepair(invocations, p.BehaviorContracts, p.Constraints); repair != nil {
		r, err := failEmitWithRepair(t.Name(), time.Now(), repair, "emit_write_analysis rejected: %s", repair.Hint)
		r.UnresolvedCommandMentions = unboundCommandMentions(currentObjective, invocations, citations)
		return r, err
	}
	p.BehaviorContracts = append(p.BehaviorContracts, reports...)
	if err := bindWriteRequestedInvocations(p.BehaviorContracts, invocations); err != nil {
		return errResult(t.Name(), "emit_write_analysis rejected: "+err.Error()), nil
	}
	// A later rejection (including a sibling declaration) invalidates the
	// whole proposal. Preserve only independently anchored mentions for
	// conservative accounting if the stage ultimately has to fall back.
	defer func() {
		if !result.Success {
			result.UnresolvedCommandMentions = unboundCommandMentions(currentObjective, invocations, citations)
		}
	}()
	if repair := bindWriteCommandOrigins(currentObjective, existingTests, invocations, citations, p.BehaviorContracts); repair != nil {
		return failEmitWithRepair(t.Name(), time.Now(), repair, "emit_write_analysis rejected: %s", repair.Hint)
	}
	pending, err := bindUnresolvedCommandRequests(currentObjective, constraints, p.BehaviorContracts)
	if err != nil {
		return errResult(t.Name(), "emit_write_analysis rejected: "+err.Error()), nil
	}
	for i := range p.BehaviorContracts {
		contract := &p.BehaviorContracts[i]
		if contract.IndependentFunctions != nil && !contract.ValidIndependentFunctions() {
			return errResult(t.Name(), fmt.Sprintf("emit_write_analysis rejected: behavior_contracts[%d].independent_functions: %s", i, types.WriteFunctionPairTeaching)), nil
		}
		// Source is a producer-owned authority, not an analyzer schema field.
		contract.Source = "write_analyzer"
		if !types.IsWriteBehaviorSourceOutline(*contract) {
			continue
		}
		if contract.Required {
			prefix := fmt.Sprintf("behavior_contracts[%d]", i)
			return failEmitWithRepair(t.Name(), time.Now(), &types.ToolRepair{
				Code: "write_behavior_source_outline_requires_assertion", Fields: []string{prefix + ".kind", prefix + ".operator", prefix + ".required"}, Hint: types.WriteBehaviorSourceOutlineTeaching,
			}, "%s is not an independently checkable requirement. %s Keep all other grounded obligations.", prefix, types.WriteBehaviorSourceOutlineTeaching)
		}
		contract.Source = types.WriteBehaviorContractSourcePlanningOnlyOutline
	}
	contracts := types.NormalizeWriteBehaviorContracts(p.BehaviorContracts, expectedOutcomes)
	// An explicit structural pair cannot be discarded by duplicate-ID
	// normalization or by the bounded contract roster.
	ids := writeInvocationContractIndex(p.BehaviorContracts)
	for _, c := range p.BehaviorContracts {
		if c.IndependentFunctions == nil {
			continue
		}
		id := strings.TrimSpace(c.ID)
		if len(ids[id]) != 1 || !slices.ContainsFunc(contracts, func(kept types.WriteBehaviorContract) bool { return kept.ID == id && kept.IndependentFunctions != nil }) {
			return errResult(t.Name(), fmt.Sprintf("emit_write_analysis rejected: independent_functions needs a unique ID retained within the %d contract budget", types.MaxWriteBehaviorContracts)), nil
		}
	}
	// Normalization bounds historical contract rosters. Do not accept a
	// partial invocation whose sibling channel would be silently discarded.
	if len(invocations) != 0 || pending {
		kept := map[string]bool{}
		for _, c := range contracts {
			if c.CommandObservation != nil {
				kept[c.ID] = true
			}
		}
		for _, c := range p.BehaviorContracts {
			if c.CommandObservation != nil && !kept[c.ID] {
				return errResult(t.Name(), "emit_write_analysis rejected: command_invocations must reference retained behavior_contracts within the contract budget"), nil
			}
		}
	}
	ir := &types.WriteAnalysisIR{
		Request: types.WriteRequestModel{
			RawRequest: rawRequest,
			Task: types.WriteTask{
				Kind:    taskKind,
				Scope:   scope,
				Summary: strings.TrimSpace(p.Task.Summary),
			},
			Risk: types.WriteRiskProfile{
				AffectsPublicAPI:   p.Risk.AffectsPublicAPI,
				ChangesPersistence: p.Risk.ChangesPersistence,
				ChangesBuildSystem: p.Risk.ChangesBuildSystem,
				Overall:            overall,
			},
			ScopeAnchors:      dedupAndTrim(p.ScopeAnchors),
			Constraints:       constraints,
			ExpectedOutcomes:  expectedOutcomes,
			BehaviorContracts: contracts,
		},
		PhaseProposal:   phase,
		PitfallsApplied: dedupAndTrim(p.ApplicablePitfalls),
	}

	// A legacy payload echo has no authority to request a new observation.
	if _, err := types.RequestedCallerObservations(types.WriteRequestModel{RawRequest: currentObjective, Constraints: constraints}); err != nil {
		return errResult(t.Name(), "emit_write_analysis rejected: "+err.Error()), nil
	}
	// §40.46: a NEW analyzer IR is the only lane that reinstates retired
	// behavior-contract ids — the request itself changed, so the run's
	// retirement ledger starts over.
	ctx.Mutable.ResetBehaviorContractTombstoneLedger()
	ctx.Mutable.SetWriteAnalysisIR(ir)

	logging.Debug("[emit_write_analysis] stored: kind=%s scope=%s overall=%s constraints=%d outcomes=%d contracts=%d phases=%s/%d",
		ir.Request.Task.Kind, ir.Request.Task.Scope, ir.Request.Risk.Overall,
		len(ir.Request.Constraints), len(ir.Request.ExpectedOutcomes), len(ir.Request.BehaviorContracts),
		ir.PhaseProposal.Split, len(ir.PhaseProposal.Phases))

	return types.ToolResult{
		ToolName: t.Name(),
		Success:  true,
		Summary: fmt.Sprintf("write analysis stored: kind=%s scope=%s risk=%s outcomes=%d contracts=%d",
			ir.Request.Task.Kind, ir.Request.Task.Scope, ir.Request.Risk.Overall,
			len(ir.Request.ExpectedOutcomes), len(ir.Request.BehaviorContracts)),
		Timestamp: time.Now(),
	}, nil
}

// dedupAndTrim returns a slice with each input string trimmed and
// duplicates removed (case-sensitive). Preserves first-occurrence
// order.
func dedupAndTrim(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		v := strings.TrimSpace(s)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func validateWriteBehaviorContractEnums(contracts []types.WriteBehaviorContract) string {
	for i, c := range contracts {
		kind := strings.ToLower(strings.TrimSpace(string(c.Kind)))
		if kind != "" && !types.IsKnownWriteBehaviorContractKind(kind) {
			return fmt.Sprintf("emit_write_analysis rejected: behavior_contracts[%d].kind=%q is unsupported; use one of %s", i, c.Kind, strings.Join(writeBehaviorContractKindEnum(), ", "))
		}
		operator := strings.ToLower(strings.TrimSpace(string(c.Operator)))
		if operator != "" && !types.IsKnownWriteBehaviorOperator(operator) {
			return fmt.Sprintf("emit_write_analysis rejected: behavior_contracts[%d].operator=%q is unsupported; use one of satisfies, equals, not_equals, contains, not_contains, exists, not_exists, raises, not_raises, returns", i, c.Operator)
		}
		if c.Comparator != nil {
			compOperator := strings.ToLower(strings.TrimSpace(string(c.Comparator.Operator)))
			if compOperator != "" && !types.IsKnownWriteBehaviorOperator(compOperator) {
				return fmt.Sprintf("emit_write_analysis rejected: behavior_contracts[%d].comparator.operator=%q is unsupported; use one of satisfies, equals, not_equals, contains, not_contains, exists, not_exists, raises, not_raises, returns", i, c.Comparator.Operator)
			}
			relation := strings.ToLower(strings.TrimSpace(string(c.Comparator.Relation)))
			if relation != "" && !types.IsKnownWriteBehaviorComparatorRelation(relation) {
				return fmt.Sprintf("emit_write_analysis rejected: behavior_contracts[%d].comparator.relation=%q is unsupported; use one of same_as, consistent_with, contrasts_with, regression_baseline", i, c.Comparator.Relation)
			}
		}
		if c.Placement != nil {
			surface := strings.ToLower(strings.TrimSpace(string(c.Placement.Surface)))
			if surface != "" && !types.IsKnownWriteRenderedTextSurface(surface) {
				return fmt.Sprintf("emit_write_analysis rejected: behavior_contracts[%d].placement.surface=%q is unsupported; use one of repr, stdout_line, cli_line, stringer, ui_text, snapshot_text", i, c.Placement.Surface)
			}
			relation := strings.ToLower(strings.TrimSpace(string(c.Placement.Relation)))
			if relation != "" && !types.IsKnownWriteRenderedTextRelation(relation) {
				return fmt.Sprintf("emit_write_analysis rejected: behavior_contracts[%d].placement.relation=%q is unsupported; use one of after_anchor, before_anchor, suffix_before_delimiter, prefix_after_delimiter, between_anchor_and_delimiter, same_line_contains, line_local_not_contains", i, c.Placement.Relation)
			}
		}
		if c.Transition != nil {
			for j, step := range c.Transition.Steps {
				phase := strings.ToLower(strings.TrimSpace(string(step.Phase)))
				if !types.IsKnownWriteBehaviorTransitionPhase(phase) {
					return fmt.Sprintf("emit_write_analysis rejected: behavior_contracts[%d].transition.steps[%d].phase=%q is unsupported; use one of setup, action, observation, postcondition", i, j, step.Phase)
				}
			}
		}
		polarity := strings.ToLower(strings.TrimSpace(string(c.Polarity)))
		if polarity != "" && !types.IsKnownWriteBehaviorPolarity(polarity) {
			return fmt.Sprintf("emit_write_analysis rejected: behavior_contracts[%d].polarity=%q is unsupported; use expected, forbidden, or observed", i, c.Polarity)
		}
	}
	return ""
}

func buildEmitWriteAnalysisSchema() map[string]any {
	return map[string]any{
		"type":     "object",
		"required": []string{"task", "risk"},
		"properties": map[string]any{
			"raw_request": map[string]any{
				"type":        "string",
				"description": "Optional legacy echo. The system preserves the exact current user request and ignores a differing model echo; omit this field in new calls.",
			},
			"task": map[string]any{
				"type":     "object",
				"required": []string{"kind", "scope", "summary"},
				"properties": map[string]any{
					"kind": map[string]any{
						"type":        "string",
						"enum":        []string{"feature", "bugfix", "refactor", "test", "docs", "config", "misc"},
						"description": "Which category of code change. feature = new functionality. bugfix = correct wrong behaviour. refactor = reshape without behaviour change. test = add/improve tests. docs = documentation/comments only. config = configuration/dependency manifest changes. misc = none of the above.",
					},
					"scope": map[string]any{
						"type":        "string",
						"enum":        []string{"micro", "package", "cross", "project"},
						"description": "How widely the change ripples. micro = one function in one file. package = one package's worth of files. cross = multiple unrelated components. project = repository-wide.",
					},
					"summary": map[string]any{
						"type":        "string",
						"description": "≤100 chars, your one-line restatement of what the user wants done. The planner uses this as a per-iteration title.",
					},
				},
			},
			"risk": map[string]any{
				"type":     "object",
				"required": []string{"affects_public_api", "changes_persistence", "changes_build_system", "overall"},
				"properties": map[string]any{
					"affects_public_api":   map[string]any{"type": "boolean"},
					"changes_persistence":  map[string]any{"type": "boolean"},
					"changes_build_system": map[string]any{"type": "boolean"},
					"overall": map[string]any{
						"type":        "string",
						"enum":        []string{"low", "medium", "high"},
						"description": "Roll-up risk band combining the booleans plus your judgement on blast radius.",
					},
				},
			},
			"scope_anchors": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Repo-relative paths or directory prefixes the change centres on. Up to ~10 entries.",
			},
			"constraints": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":     "object",
					"required": []string{"kind"},
					"properties": map[string]any{
						"kind":   map[string]any{"type": "string", "description": "Short label like preserve_api / no_external_deps / match_existing_style. Use preserve_regression_test when the user explicitly says an existing regression test, input, fixture, snapshot, or assertion is intentional or must be kept; this protects the existing baseline assertion/oracle rather than authorizing its expected output to be changed to match a new implementation. Pick the closest fit; free string is fine. " + types.WriteExistingTestIntentTeaching},
						"target": map[string]any{"type": "string", "description": "Command citations use a channel ID; other constraints use a path, symbol or '*' when global. " + types.WriteProtectedBaselineTargetTeaching},
						"note":   map[string]any{"type": "string", "description": "Short quote of the user's wording, when applicable."},
					},
				},
				"description": "User constraints and command citations. " + writeCommandOriginTeaching + " " + types.WriteCallerObservationTeaching,
			},
			"command_invocations": writeRequestedInvocationsSchema(),
			"expected_outcomes": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": types.WriteAnalysisIndependentOutcomeTeaching + " The reflector reads these to judge whether retries are moving toward the goal.",
			},
			"behavior_contracts": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id": map[string]any{
							"type":        "string",
							"description": "Stable unique ID. For ordinary checks use project_test_observations[].contract_refs or verification_probes[].contract_refs as applicable. Reference independent comparisons in command_invocations by string ID. Never redeclare a report_as ID here.",
						},
						"kind": map[string]any{
							"type": "string",
							"enum": writeBehaviorContractKindEnum(),
							// V5-1: the kind → witness matrix sentence is generated from the
							// types-level table the verifier consumes (R2' same source).
							"description": types.WriteBehaviorContractKindWitnessTeaching(),
						},
						"subject": map[string]any{
							"type":        "string",
							"description": "Path, symbol, command, endpoint, or runtime surface this contract describes. For a general Python function behavior use repo/path.py::name. Keep a particular call and its input separate.",
						},
						"operator": map[string]any{
							"type": "string",
							"enum": []string{"satisfies", "equals", "not_equals", "contains", "not_contains", "exists", "not_exists", "raises", "not_raises", "returns"},
						},
						"polarity": map[string]any{
							"type":        "string",
							"enum":        []string{"expected", "forbidden", "observed"},
							"description": "expected means the fixed code must satisfy this behavior; forbidden means the fixed code must avoid this behavior; observed means this is pre-fix evidence or a current failure, not a completion target. Do not mark observed facts as required.",
						},
						"expected": map[string]any{
							"type":        "string",
							"description": "For independent_functions use the empty string. For report-only channels use report_as in command_invocations instead of a behavior contract. A nonempty satisfies operand on a command remains unverified. For ordinary satisfies, describe the behavior. For comparisons supply the literal operand, not an explanation.",
						},
						"independent_functions": map[string]any{
							"type": "object", "additionalProperties": false, "required": []string{"first", "second"},
							"properties":  map[string]any{"first": map[string]any{"type": "string"}, "second": map[string]any{"type": "string"}},
							"description": "Optional structural pair. Supply distinct bare function names; see required.",
						},
						"transition": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"steps": map[string]any{
									"type":     "array",
									"maxItems": 8,
									"items": map[string]any{
										"type":     "object",
										"required": []string{"phase"},
										"properties": map[string]any{
											"phase": map[string]any{
												"type": "string",
												"enum": []string{"setup", "action", "observation", "postcondition"},
											},
											"operation": map[string]any{
												"type":        "string",
												"description": "Call, event, input, or state mutation performed at this ordered step.",
											},
											"expected": map[string]any{
												"type":        "string",
												"description": "Observable result or state after this step. Keep inferred state-machine expectations under operator=satisfies unless exact grounding exists.",
											},
											"evidence_ref": map[string]any{
												"type":        "string",
												"description": "Optional request, issue, test, or file:line evidence supporting this step.",
											},
										},
									},
								},
							},
							"description": "Optional ordered state/protocol witness. Use when repository evidence shows shared mutable state or a lifecycle where setup, action, observation, and postcondition order matters. This is a soft planning carrier, not proof by itself.",
						},
						"placement": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"surface": map[string]any{
									"type":        "string",
									"enum":        []string{"repr", "stdout_line", "cli_line", "stringer", "ui_text", "snapshot_text"},
									"description": "Rendered text surface for a line-local relation. Needed for a usable required placement target; observed or planning-only context does not become a required target merely by carrying placement{}.",
								},
								"anchor": map[string]any{
									"type":        "string",
									"description": "Line-local token that identifies the semantic row/label on the rendered surface. Needed for a usable required placement target; do not invent an anchor when it is not grounded.",
								},
								"expected": map[string]any{
									"type":        "string",
									"description": "Text whose presence or absence is specified by the relation/operator relative to the anchor/delimiter. Defaults to behavior_contract.expected when omitted. A usable required placement target needs non-empty expected text; line_local_not_contains expresses local absence, not global exclusion.",
								},
								"relation": map[string]any{
									"type":        "string",
									"enum":        []string{"after_anchor", "before_anchor", "suffix_before_delimiter", "prefix_after_delimiter", "between_anchor_and_delimiter", "same_line_contains", "line_local_not_contains"},
									"description": "Line-local relation needed for a usable required placement target. A global contains check is not sufficient to prove a local relation.",
								},
								"delimiter": map[string]any{
									"type":        "string",
									"description": "Boundary token needed for a usable required target with suffix_before_delimiter, prefix_after_delimiter, or between_anchor_and_delimiter; optional for other relations. Do not invent an unknown boundary.",
								},
								"evidence_ref": map[string]any{
									"type":        "string",
									"description": "Optional source such as issue example, file:line, or attached runtime artifact supporting the placement relation.",
								},
							},
							"description": "Typed rendered-output local relation; do not infer from keywords. A usable required placement target needs grounded surface, anchor, expected, relation, plus delimiter for boundary relations. Incomplete or ungrounded proposals retain their original local meaning as planning-only context; observed facts remain observations, not requested changes. " + types.WritePlacementRefsTeaching,
						},
						"comparator": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"subject": map[string]any{
									"type":        "string",
									"description": "Reference observable and its input or conditions, distinct from the main subject.",
								},
								"operator": map[string]any{
									"type": "string",
									"enum": []string{"satisfies", "equals", "not_equals", "contains", "not_contains", "exists", "not_exists", "raises", "not_raises", "returns"},
								},
								"expected": map[string]any{
									"type":        "string",
									"description": "For equals, give the reference result, not a constant used to calculate it. For satisfies, describe the rule.",
								},
								"relation": map[string]any{
									"type":        "string",
									"enum":        []string{"same_as", "consistent_with", "contrasts_with", "regression_baseline"},
									"description": "same_as requires evidence for equal observations under the stated conditions. The same rule can yield different results for different inputs. Use contrasts_with for intentional differences.",
								},
								"evidence_ref": map[string]any{
									"type":        "string",
									"description": "Cite the reference's own source here (e.g. file:line); keep the main subject's evidence_ref on the contract.",
								},
							},
							"description": "Optional comparison or baseline. State the grounded relation explicitly; omit comparator if no comparison is established.",
						},
						"evidence_ref": map[string]any{
							"type":        "string",
							"description": "For a literal source-line check, name the one source line whose text is compared to expected, not a supporting test or a list. For other observations, cite the supporting issue, log, or source location. For a new function cite relevant existing support, never guess its future lines or present a neighbor as its definition.",
						},
						"required": map[string]any{
							"type":        "boolean",
							"description": "True when this observable is required for task completion. " + types.WriteBehaviorSourceOutlineTeaching,
						},
					},
					"required": []string{"id", "kind", "expected"},
				},
				"description": "Optional typed observables: caller behavior, exception type, output path, repository layout, requested comparisons, rendered placement or other concrete invariants. Report-only command channels belong in command_invocations, not here. Separate observed pre-fix failures from expected fixed behavior with polarity=observed vs polarity=expected/forbidden. For bugs that should stop raising, use operator=not_raises with polarity=expected; use operator=raises only when the fixed behavior is supposed to raise. When evidence includes a known working or contrasting reference surface, attach it as comparator so probes can verify the relationship instead of only proving no-crash. When evidence includes relative placement inside rendered text, retain that local meaning in placement{}. " + types.WritePlacementRefsTeaching + " Do not infer from keywords; emit only facts grounded in the request or light repo inspection.",
			},
			"phase_proposal": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"split": map[string]any{
						"type": "string",
						"enum": []string{"single", "sequential", "parallel"},
					},
					"phases": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type":     "object",
							"required": []string{"goal"},
							"properties": map[string]any{
								"goal":               map[string]any{"type": "string"},
								"rough_target_paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							},
						},
					},
				},
				"description": "If the change splits naturally into stages each independently verifiable before the next, propose the stages. Otherwise omit or set split=single.",
			},
			"applicable_pitfalls": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "If known pitfalls (provided in the prompt) clearly apply, list their IDs here. Empty list when none apply or no pitfall list was provided.",
			},
		},
	}
}

// writeBehaviorContractKindEnum renders the closed kind set from its single
// types-level source (AllWriteBehaviorContractKinds) so the schema enum can
// never drift from the witness matrix.
func writeBehaviorContractKindEnum() []string {
	kinds := types.AllWriteBehaviorContractKinds()
	out := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		out = append(out, string(kind))
	}
	return out
}
