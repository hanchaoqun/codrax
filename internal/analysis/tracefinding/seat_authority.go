package tracefinding

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// SeatFrameCausalityIndex is THE single seat-level frame-causality authority
// (SIDECAR-Q1, user ruling 2026-09-02, colleague_merge_audit §40.28 ②): it
// binds trace_query's result-level frame authority to the exact producer
// observation IDs that can enter the compiled ledger, so a conclusion
// qualifier depends on the evidence the elected seat actually consumed —
// never on an unrelated exploratory query elsewhere in the run (the
// session-wide ANY aggregate the T3-1 ruling §7.3 rejected for the crown
// face; it survives only as an advisory prompt hint).
//
// Both public consumers read this one map: the Markdown crown face
// (answer_document_mutation_runtime.go) and the trace-finding contract that
// feeds the .root-causes.json sidecar. It deliberately mirrors
// compileProducerToolResultObservations' eligibility, fallback-ID and
// first-ID-wins rules. No request text, tool summary, or model prose
// participates.
type SeatFrameCausalityIndex map[string]bool

// BuildSeatFrameCausalityIndex compiles the index from the ledger input's
// tool results (producer + system trace supplements).
//
// Frame-status resolution (batch-one adversarial review + eval witness
// trace_query_frame_semantic_span_optimization, 2026-09-02): only the frame
// views (frame_root_cause_bundle / frame_flow / frame_timeline) EVALUATE frame
// evidence — root_cause_rank / wakeup_chain results carry an EMPTY
// FrameEvidenceStatus ("not evaluated", never "present"). Reading that empty
// status as proven made the qualifier depend on which result happened to
// supply a seat's canonical evidence ID (the same VerifyClass seat was
// 「（帧因果未证）」 on the crown face and "proven" on the sidecar in one
// run, then the reverse in the next). The seat-level rule is therefore:
//   - an EVALUATING typed-row result speaks for its own seats
//     (absent/unavailable/flow-unproven ⇒ frame_unproven; present ⇒ proven);
//   - a NON-evaluating typed-row result inherits restrictions only from
//     evaluators of the same capture, target and query window. Presence
//     elsewhere cannot clear missing evidence here;
//   - a zero-row result (the T3-1 exploratory probe class) never taints and
//     never proves — it is not an evaluator.
//
// An artifact with NO frame evaluator keeps the historical shape (no
// qualifier): the qualifier speaks about frame causality only where the run
// examined it.
func BuildSeatFrameCausalityIndex(input types.ObservationLedgerInput) SeatFrameCausalityIndex {
	results := make([]types.ToolResult, 0, len(input.ToolResults)+len(input.SystemTraceSupplementResults))
	results = append(results, input.ToolResults...)
	results = append(results, input.SystemTraceSupplementResults...)
	isTraceResult := func(result types.ToolResult) (*types.TraceEvidenceAuthority, bool) {
		if !result.Success || !strings.EqualFold(strings.TrimSpace(result.ToolName), "trace_query") {
			return nil, false
		}
		authority := result.TraceEvidenceAuthority
		if authority == nil || authority.TypedCausalRowCount <= 0 {
			return nil, false
		}
		return authority, true
	}
	frameVerdict := func(authority *types.TraceEvidenceAuthority) (evaluated, unproven bool) {
		// A typed frame-flow conclusion of "unproven" is an evaluation in
		// its own right, whatever the status word says.
		if authority.FrameFlowCausalConclusion == tracequery.FrameFlowCausalityUnproven {
			return true, true
		}
		switch strings.TrimSpace(authority.FrameEvidenceStatus) {
		case "absent", "unavailable":
			return true, true
		case "":
			return false, false
		default: // "present" with no withholding flow conclusion — proven
			return true, false
		}
	}
	type frameScope struct {
		capture, clock, thread, target string
		pid                            int
		window                         bool
		start, end                     float64
		lineRange                      bool
		first, last                    int
	}
	scope := func(ref types.ObservationSourceRef) frameScope {
		return frameScope{
			capture: firstNonEmpty(ref.CaptureIdentityPath, ref.Path, ref.ArtifactID),
			clock:   ref.TimeDomain, thread: ref.QueryTargetThread, target: ref.QueryTargetScope, pid: ref.QueryTargetPID,
			window: ref.QueryWindowKnown, start: ref.QueryWindowStartTs, end: ref.QueryWindowEndTs,
			lineRange: ref.QueryLineRangeKnown, first: ref.QueryLineStart, last: ref.QueryLineEnd,
		}
	}
	withheld := map[frameScope]bool{}
	for _, result := range results {
		authority, ok := isTraceResult(result)
		if !ok {
			continue
		}
		if evaluated, unproven := frameVerdict(authority); evaluated {
			for _, record := range result.Observations {
				if key := scope(record.SourceRef); key.capture != "" {
					withheld[key] = withheld[key] || unproven
				}
			}
		}
	}
	seen := make(map[string]bool)
	out := make(SeatFrameCausalityIndex)
	for i, result := range results {
		authority, isTypedTrace := isTraceResult(result)
		var evaluated, unproven bool
		if isTypedTrace {
			evaluated, unproven = frameVerdict(authority)
		}
		if !result.Success {
			continue
		}
		for j, record := range result.Observations {
			if record.Origin == types.AnswerEvidenceOriginUnknown || !record.Origin.IsValid() ||
				record.Origin == types.AnswerEvidenceOriginCurrentSource {
				continue
			}
			id := strings.TrimSpace(record.ID)
			if id == "" {
				id = fmt.Sprintf("tool:%d#%s:typed:%d", i, strings.TrimSpace(result.ToolName), j)
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			if evaluated {
				out[id] = unproven
			} else if isTypedTrace {
				if restricted, checked := withheld[scope(record.SourceRef)]; checked {
					out[id] = restricted
				}
			}
		}
	}
	return out
}

// SeatFrameCausalityAuthority (QUALGATE-1, user ruling §40.30 V-QUAL-1 plan A,
// 2026-09-02) is THE provider both public faces call: the typed request gate
// (types.FrameCausalityQualifierApplicable — the analyzer's
// frame_causality_requested decision, nothing else) wrapped around the
// seat-level index. Gate closed ⇒ Applicable=false, empty index, and every
// seat's qualifier is not_applicable (NOT proven — the old "empty index ⇒
// proven" reading is exactly the over-claim the ruling retires); gate open ⇒
// the index decides proven vs frame_unproven per seat.
type SeatFrameCausalityAuthority struct {
	Applicable bool
	Paired     bool
	Targeted   bool
	Index      SeatFrameCausalityIndex
}

// BuildSeatFrameCausalityAuthority reads the gate from the ledger input's
// typed RequestModel (both adapters populate it from the same AnalysisIR) and
// builds the index only when the gate is open.
func BuildSeatFrameCausalityAuthority(input types.ObservationLedgerInput) SeatFrameCausalityAuthority {
	if !types.FrameCausalityQualifierApplicable(input.RequestModel) {
		return SeatFrameCausalityAuthority{}
	}
	paired := input.RequestModel.RuntimeArtifactScopeProfile != nil && input.RequestModel.RuntimeArtifactScopeProfile.Comparison.Valid()
	selection := input.RequestModel.NativeFrameSelection
	targeted := selection != nil && (selection.Pair != nil || selection.HasVerifiedWorkbenchFrame())
	return SeatFrameCausalityAuthority{Applicable: true, Paired: paired, Targeted: targeted, Index: BuildSeatFrameCausalityIndex(input)}
}

// NodeQualifier shares the same evidence boundary for the report headline and
// the sidecar. A paired measurement or a wakeup edge gives no frame mechanism.
// An ART phase's measured Running also needs a separate frame link, even when
// the same trace contains a verified frame.
func (a SeatFrameCausalityAuthority) NodeQualifier(node types.TraceCausalProjectionNode) string {
	ids := append([]string{node.EvidenceID}, node.MergedEvidenceIDs...)
	qualifier := a.SeatQualifier(ids...)
	if qualifier == types.TraceCausalQualifierProven &&
		((a.Paired || types.TraceMeasuredMarkerMechanism(node.TypeToken)) && !candidateCausalityExplicitlyProven(node.Causality) ||
			types.TracePriorityMechanismQualifier(node) != "") {
		return types.TraceCausalQualifierFrameUnproven
	}
	// A present frame is not a mechanism link. An absent key, unlike a
	// checked false verdict, means no evaluator spoke for this seat. Keep
	// its bare chain qualifier; compileCandidate separately requires explicit
	// causality for status=proven.
	if qualifier == types.TraceCausalQualifierProven && (node.Causality == "on_wakeup_chain" || node.Causality == "overlap_only") {
		if a.Targeted {
			return types.TraceCausalQualifierFrameUnproven
		}
		for _, id := range ids {
			if _, checked := a.Index[strings.TrimSpace(id)]; checked {
				return types.TraceCausalQualifierFrameUnproven
			}
		}
	}
	return qualifier
}

// SeatQualifier resolves one seat's closed-set qualifier from its evidence IDs.
func (a SeatFrameCausalityAuthority) SeatQualifier(evidenceIDs ...string) string {
	if !a.Applicable {
		return types.TraceCausalQualifierNotApplicable
	}
	if a.Index.SeatFrameUnproven(evidenceIDs...) {
		return types.TraceCausalQualifierFrameUnproven
	}
	return types.TraceCausalQualifierProven
}

// SeatFrameUnproven is the crown-face predicate: true only when the gate is
// open AND the seat's own evidence carries the frame-unproven authority.
func (a SeatFrameCausalityAuthority) SeatFrameUnproven(evidenceIDs ...string) bool {
	return a.Applicable && a.Index.SeatFrameUnproven(evidenceIDs...)
}

// SeatFrameUnproven reports whether any of the seat's evidence IDs carries the
// frame-unproven authority. Empty index ⇒ false (no authority, no qualifier).
func (idx SeatFrameCausalityIndex) SeatFrameUnproven(evidenceIDs ...string) bool {
	if len(idx) == 0 {
		return false
	}
	for _, id := range evidenceIDs {
		if idx[strings.TrimSpace(id)] {
			return true
		}
	}
	return false
}
