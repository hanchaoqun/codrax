package types

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/attachment"
	"github.com/hanchaoqun/codrax/internal/threadidentity"
)

// Trace thread CPU-load calibers live in the evidence layer so both the
// typed trace_query path and the legacy text fallback use one vocabulary.
const (
	TraceThreadCPULoadRunningScope  = "full_window_all_cpu"
	TraceThreadCPULoadRunnableScope = "full_window_off_cpu_wait"
	TraceThreadCPULoadCPUScope      = "dominant_state_slice_representative_not_exclusive"
	TraceThreadCPULoadValueScope    = "running_plus_runnable_state_time_not_cpu_occupancy"
	TraceThreadCPULoadValueObject   = "running_plus_runnable_state_time"
)

// ObservationSourceKind names the physical namespace of an observation's source
// reference. It is intentionally finer than AnswerEvidenceOrigin: an MCP
// resource and a connector response may both be external-resource evidence, but
// their address shapes and safety rules differ.
type ObservationSourceKind string

const (
	ObservationSourceUnknown            ObservationSourceKind = ""
	ObservationSourceCurrentSource      ObservationSourceKind = "current_source"
	ObservationSourceVCSMetadata        ObservationSourceKind = "vcs_metadata"
	ObservationSourceVCSDiff            ObservationSourceKind = "vcs_diff"
	ObservationSourceRuntimeArtifact    ObservationSourceKind = "runtime_artifact"
	ObservationSourceCommand            ObservationSourceKind = "command"
	ObservationSourceCrossRepoIndex     ObservationSourceKind = "cross_repo_index"
	ObservationSourceExternalDocument   ObservationSourceKind = "external_document"
	ObservationSourceWebPage            ObservationSourceKind = "web_page"
	ObservationSourceMCPResource        ObservationSourceKind = "mcp_resource"
	ObservationSourceConnector          ObservationSourceKind = "connector_resource"
	ObservationSourceRecoveryNavigation ObservationSourceKind = "recovery_navigation"
	// ObservationSourceModelClaim marks an unwitnessed claim on the
	// system_inference advisory lane. The legacy name also covers system
	// heuristic derivations: their Producer and boundary note distinguish them
	// from model-authored assertions. It is a
	// purely internal classification: no LLM-facing schema emits or receives
	// it (so no R2' six-spot sync), every kind switch in the tree has a
	// default arm, and the authority view counts only current_source /
	// runtime_artifact kinds. Prompt renderers print it verbatim
	// (kind=model_claim), which is the honest label for an unwitnessed claim.
	ObservationSourceModelClaim ObservationSourceKind = "model_claim"
)

// ObservationSourceRef is the origin-specific address of the thing that was
// observed. Only the fields that apply to SourceKind should be populated.
type ObservationSourceRef struct {
	TraceExcerptScope   *PerfObservationSourceScope `json:"trace_excerpt_scope,omitempty"`
	Kind                ObservationSourceKind       `json:"kind,omitempty"`
	Repo                string                      `json:"repo,omitempty"`
	Path                string                      `json:"path,omitempty"`
	Commit              string                      `json:"commit,omitempty"`
	Range               string                      `json:"range,omitempty"`
	Pathspec            string                      `json:"pathspec,omitempty"`
	Command             string                      `json:"command,omitempty"`
	ToolCallID          string                      `json:"tool_call_id,omitempty"`
	RawRef              string                      `json:"raw_ref,omitempty"`
	PayloadRef          string                      `json:"payload_ref,omitempty"`
	RowSetRef           string                      `json:"row_set_ref,omitempty"`
	PageRef             string                      `json:"page_ref,omitempty"`
	ArtifactID          string                      `json:"artifact_id,omitempty"`
	ArtifactKind        string                      `json:"artifact_kind,omitempty"`
	TimeDomain          string                      `json:"time_domain,omitempty"`
	CanonicalTimeDomain string                      `json:"canonical_time_domain,omitempty"`
	ClockAlignment      string                      `json:"clock_alignment,omitempty"`
	ClockCalibrated     bool                        `json:"clock_calibrated,omitempty"`
	ClockOffsetSec      *float64                    `json:"clock_offset_sec,omitempty"`
	ClockSlope          *float64                    `json:"clock_slope,omitempty"`
	URL                 string                      `json:"url,omitempty"`
	FetchedAt           string                      `json:"fetched_at,omitempty"`
	Server              string                      `json:"server,omitempty"`
	ResourceURI         string                      `json:"resource_uri,omitempty"`
	MIMEType            string                      `json:"mime_type,omitempty"`
	Connector           string                      `json:"connector,omitempty"`
	// CaptureIdentityPath is the canonical identity of the physical runtime
	// capture behind Path. Path remains the exact addressable carrier used by
	// the producer (and therefore owns its line coordinates); this field lets
	// an original attachment path and Codrax's reserved materialized blob be
	// grouped as one capture without rewriting either locator. It is minted
	// only from run-entry RuntimeArtifactPreflight provenance.
	CaptureIdentityPath string `json:"capture_identity_path,omitempty"`
	// QueryScopeID identifies a producer-owned logical result within a payload
	// (including query filters and auto-window children). It is not inferred
	// from observation IDs, display labels, or model prose.
	QueryScopeID string `json:"query_scope_id,omitempty"`
	// Parent query coordinates belong to the producer result, not an
	// individual recursive row's occurrence/selected window. These scalar
	// receipts let independently requested windows stay separate while each
	// result retains its native chain fragments. They do not prove coverage,
	// identity resolution, or causality, and never replace artifact provenance.
	QueryWindowKnown    bool    `json:"query_window_known,omitempty"`
	QueryWindowStartTs  float64 `json:"query_window_start_ts,omitempty"`
	QueryWindowEndTs    float64 `json:"query_window_end_ts,omitempty"`
	QueryTargetPID      int     `json:"query_target_pid,omitempty"`
	QueryTargetThread   string  `json:"query_target_thread,omitempty"`
	QueryTargetScope    string  `json:"query_target_scope,omitempty"`
	QueryLineRangeKnown bool    `json:"query_line_range_known,omitempty"`
	QueryLineStart      int     `json:"query_line_start,omitempty"`
	QueryLineEnd        int     `json:"query_line_end,omitempty"`
}

// ObservationSpan locates the observation inside SourceRef when that source has
// an addressable interior. It supports current source lines, artifact-local
// lines, VCS hunk coordinates, web/resource selectors, JSON pointers, table
// rows, and trace time ranges without overloading repo citations.
type ObservationSpan struct {
	LineStart   int     `json:"line_start,omitempty"`
	LineEnd     int     `json:"line_end,omitempty"`
	OldLine     int     `json:"old_line,omitempty"`
	NewLine     int     `json:"new_line,omitempty"`
	HunkHeader  string  `json:"hunk_header,omitempty"`
	Paragraph   int     `json:"paragraph,omitempty"`
	Selector    string  `json:"selector,omitempty"`
	JSONPointer string  `json:"json_pointer,omitempty"`
	Row         int     `json:"row,omitempty"`
	TextStart   int     `json:"text_start,omitempty"`
	TextEnd     int     `json:"text_end,omitempty"`
	StartTs     float64 `json:"start_ts,omitempty"`
	EndTs       float64 `json:"end_ts,omitempty"`
	StartTsMs   float64 `json:"start_ts_ms,omitempty"`
	EndTsMs     float64 `json:"end_ts_ms,omitempty"`
}

// ObservationProvenanceLane names how a non-current-source observation should
// be interpreted. It is intentionally a small typed enum: callers may use it to
// separate direct artifact facts from artifact-local coordinates and bounded
// upstream possibilities without inspecting user prose or model free text.
type ObservationProvenanceLane string

const (
	ObservationProvenanceUnknown             ObservationProvenanceLane = ""
	ObservationProvenanceObservedDirectCause ObservationProvenanceLane = "observed_direct_cause"
	// ObservationProvenanceObservedErrorOccurrence means the artifact
	// explicitly printed this error occurrence, but did not establish that it
	// caused another peer occurrence.  Keep this distinct from
	// ObservedDirectCause: two adjacent top-level errors may both be real while
	// their cross-error relationship remains unproven.
	ObservationProvenanceObservedErrorOccurrence     ObservationProvenanceLane = "observed_error_occurrence"
	ObservationProvenanceArtifactSpan                ObservationProvenanceLane = "artifact_span"
	ObservationProvenanceInferredUpstreamPossibility ObservationProvenanceLane = "inferred_upstream_possibility"
)

func (l ObservationProvenanceLane) IsValid() bool {
	switch l {
	case ObservationProvenanceObservedDirectCause,
		ObservationProvenanceObservedErrorOccurrence,
		ObservationProvenanceArtifactSpan,
		ObservationProvenanceInferredUpstreamPossibility:
		return true
	default:
		return false
	}
}

func NormalizeObservationProvenanceLane(raw string) ObservationProvenanceLane {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(ObservationProvenanceObservedDirectCause), "direct_cause", "direct_runtime_cause", "observed_failure":
		return ObservationProvenanceObservedDirectCause
	case string(ObservationProvenanceObservedErrorOccurrence), "error_occurrence", "observed_runtime_error":
		return ObservationProvenanceObservedErrorOccurrence
	case string(ObservationProvenanceArtifactSpan), "artifact_coordinate", "artifact_line", "artifact_measurement":
		return ObservationProvenanceArtifactSpan
	case string(ObservationProvenanceInferredUpstreamPossibility), "upstream_possibility", "possible_upstream_cause", "bounded_inference":
		return ObservationProvenanceInferredUpstreamPossibility
	default:
		return ObservationProvenanceUnknown
	}
}

// ObservationClaimAuthority states who owns the factual content of an
// ObservationRecord. It is compiled from typed producer/origin/grounding
// carriers only; user text, model prose, answer prose, and display labels are
// never inspected.
//
// Keep this separate from ProvenanceLane. ProvenanceLane describes what a
// runtime row means (error occurrence, artifact span, bounded upstream
// possibility), while ClaimAuthority describes whether the row is a
// producer-owned observation, retained model synthesis, or independently
// witnessed proof.
type ObservationClaimAuthority string

const (
	ObservationClaimAuthorityUnknown             ObservationClaimAuthority = ""
	ObservationClaimAuthorityDirectObservation   ObservationClaimAuthority = "direct_observation"
	ObservationClaimAuthorityModelInference      ObservationClaimAuthority = "model_inference"
	ObservationClaimAuthorityIndependentlyProven ObservationClaimAuthority = "independently_proven"
)

func (a ObservationClaimAuthority) IsValid() bool {
	switch a {
	case ObservationClaimAuthorityDirectObservation,
		ObservationClaimAuthorityModelInference,
		ObservationClaimAuthorityIndependentlyProven:
		return true
	default:
		return false
	}
}

// TraceObservationUnitCompositeScore is the typed caliber token an
// ObservationRecord.Unit carries when the record's Value is a COMPOSITE
// SCORE over mixed units, not wall-clock milliseconds (终判⑧ §29.96.2,
// ledger docs/design/real_trace_campaign_20260705.md, 2026-07-15; §29.89
// 残留收编). Producer gate: the trace_query typed lane consults the causal-
// token registry's caliber-side class (tracequery.CausalCaliberSideCompositeScore
// — single classification source; the token VALUES are pinned equal by
// TestObservationUnitCompositeScoreTokenMirrorsRegistry). Display layers
// render the non-wall-clock caliber word off this token instead of an ms
// suit; the wire FIELD name ("unit") is deliberately unchanged (不改名关账).
const TraceObservationUnitCompositeScore = "composite_score"

// ObservationRecord is the normalized, read-only fact surface compiled from
// accepted producer outputs. It is not a replacement for EvidenceItem; source
// evidence remains the only lane that may become repo citations. The ledger
// gives non-code facts an equally typed route to finalizer/reviewer consumers.
type ObservationRecord struct {
	// Native origin within a multi-view frame bundle. The display projection
	// can reuse this inventory without replaying the bundle's chain and rank.
	TraceBundleWindowStat bool `json:"-"`

	// TraceIntegrityCaveatForms rides only the in-process native observation:
	// the engine's typed forms of the integrity caveats this record itself
	// publishes (TraceIntegrityCaveatFormsPublishedBy; empty on every record
	// whose own caveat list holds none). Never serialized; it changes no
	// published caveat, stored result, tool output or reader note.
	TraceIntegrityCaveatForms   []TraceIntegrityCaveatForm   `json:"-"`
	TraceFrameJoint             *TraceFrameJointAnalysis     `json:"trace_frame_joint_analysis,omitempty"`
	TraceBlockingDiagnosis      *TraceBlockingDiagnosis      `json:"trace_blocking_diagnosis,omitempty"`
	TraceComparisonMeasurements []TraceComparisonMeasurement `json:"trace_comparison_measurements,omitempty"`

	runtimeRawMeasurementPublication *runtimeRawMeasurementWitness
	runtimeMeasurementFactIdentity   *runtimeMeasurementFactWitness
	// Minted only while the live tool holds both physical switch witnesses.
	// Not serialized; a legacy/foreign note cannot ask preflight to reissue it.
	traceWakeupDispatchMint string
	// §391 T1: the producer's typed window-table identity (in process only;
	// trace_window_table_identity.go). Never serialized.
	traceWindowTable *traceWindowTableWitness
	// §391 B2/N1: the 1-based position in RichNotes at which the producer
	// appended its call's capacity stamp (0: none). Typed provenance of the
	// call-level fact; in process only, never serialized.
	traceQueryCallCapacityStampAt int

	// aggregateKind is compiler-owned display provenance, not execution proof.
	// It cannot be supplied by tool/model JSON or origin/provenance strings.
	aggregateKind              AnswerAggregateKind
	runtimeSamplingPublication *runtimeSamplingPublicationWitness
	runtimeResourcePublication *runtimeResourcePublicationWitness
	ioRequestIdentity          *traceIORequestIdentity
	IORequestEndpoints         *TraceIORequestEndpoints          `json:"-"`
	TraceRankSubjects          *TraceRankSubjects                `json:"-"`
	TracePriorityOverlap       *TraceRunnablePriorityOverlap     `json:"-"`
	EventSearchInventory       *TraceEventSearchInventory        `json:"event_search_inventory,omitempty"`
	MeasurementSources         *TraceSchedulerMeasurementSources `json:"measurement_sources,omitempty"`
	StateAccounting            []TraceSchedulerStateAccounting   `json:"state_accounting,omitempty"`
	ID                         string                            `json:"id"`
	Origin                     AnswerEvidenceOrigin              `json:"origin"`
	Producer                   string                            `json:"producer,omitempty"`
	Role                       AnswerAggregateRole               `json:"role,omitempty"`
	GroundingPolicy            ClaimGroundingPolicy              `json:"grounding_policy,omitempty"`
	ProvenanceLane             ObservationProvenanceLane         `json:"provenance_lane,omitempty"`
	ClaimAuthority             ObservationClaimAuthority         `json:"claim_authority,omitempty"`
	SourceRef                  ObservationSourceRef              `json:"source_ref,omitempty"`
	Span                       ObservationSpan                   `json:"span,omitempty"`
	EvidenceKind               EvidenceKind                      `json:"evidence_kind,omitempty"`
	AnchorKind                 AnchorKind                        `json:"anchor_kind,omitempty"`
	EvidenceScope              EvidenceScope                     `json:"evidence_scope,omitempty"`
	GroundingStatus            GroundingStatus                   `json:"grounding_status,omitempty"`
	ClaimKey                   string                            `json:"claim_key,omitempty"`
	Subject                    string                            `json:"subject,omitempty"`
	Predicate                  string                            `json:"predicate,omitempty"`
	Object                     string                            `json:"object,omitempty"`
	Value                      string                            `json:"value,omitempty"`
	ValueContext               []ObservationValueContext         `json:"value_context,omitempty"`
	Unit                       string                            `json:"unit,omitempty"`
	Negative                   bool                              `json:"negative,omitempty"`
	ResultCount                *int                              `json:"result_count,omitempty"`
	Enumeration                *ToolEnumerationBoundary          `json:"enumeration,omitempty"`
	Summary                    string                            `json:"summary,omitempty"`
	RawExcerpt                 string                            `json:"raw_excerpt,omitempty"`
	RichNotes                  []string                          `json:"rich_notes,omitempty"`
	ModelNotes                 []ObservationModelNote            `json:"model_notes,omitempty"`
	SupportRefs                []string                          `json:"support_refs,omitempty"`
	SurfaceTerms               []string                          `json:"surface_terms,omitempty"`
	ObservedAt                 string                            `json:"observed_at,omitempty"`
	Scope                      string                            `json:"scope,omitempty"`
	Confidence                 float64                           `json:"confidence,omitempty"`
	// SystemSupplement marks a record compiled from the SUPP-CORE
	// post-explore deterministic trace_query supplement lane (typed audit
	// provenance — §29.21-legal deterministic tool witness, but system-
	// dispatched rather than model-dispatched). User-visible provenance is
	// the single answer-side disclosure caveat (R5: one total line, no
	// per-face labels); this flag keeps the ledger/audit surface honest.
	SystemSupplement bool `json:"system_supplement,omitempty"`

	// TraceOwnWorkAccount (HMC377 R-377-11 ③): the engine's own-work account
	// identity of a trace_query rank row or semantic record. It rides only the
	// in-process native observation (restore or model JSON cannot supply it).
	TraceOwnWorkAccount *TraceOwnWorkAccountRef `json:"-"`
}

// ObservationLedger is the deterministic, compiled fact ledger for a run. Later
// batches will populate it from the existing carriers and make finalizer/reviewer
// consume it first. Keeping the type in internal/types lets all producers depend
// on the same contract without importing tool or agent packages.
// AnchorUserEntity is one B1 anchor-election user-entity candidate carried on
// the ledger, with its typed provenance (§12.3 裁定3, 二轮复核 F2/F3).
// TypedLane=true = the value came from a TYPED carrier (runtime_targets
// user-source pid/thread, ExactTargets) and may use the noisy "-<digits>"
// tid-tail / bare-integer match arms; TypedLane=false = a PROSE carrier
// (AnalyzerHints.Entities free text like "2026-07-06") that may match only via
// "pid=N" / whole-canonical equality, never a mined tid handle.
type AnchorUserEntity struct {
	Value     string `json:"value,omitempty"`
	TypedLane bool   `json:"typed_lane,omitempty"`
}

type ObservationLedger struct {
	runtimeDisplayScopes *RuntimeObservationDisplayScopes
	traceRankUserFocus   *traceRankUserFocus
	Records              []ObservationRecord `json:"records,omitempty"`
	// RuntimeArtifactSources preserves producer-owned physical source receipts
	// before claim deduplication can merge their factual authority with model
	// aggregates. A present empty set is authoritative; nil is legacy only.
	RuntimeArtifactSources *RuntimeArtifactSourceIdentitySet `json:"runtime_artifact_sources,omitempty"`
	// RuntimeArtifactScopeProfile carries the analyzer's validated current-user
	// artifact scope into trace projection compilation. In particular, an
	// explicit time window remains distinct from model-selected drilldown
	// windows: projection anchors and wakeup-path elections may prefer the
	// requested window only when a deterministic trace_query record proves the
	// exact same endpoints. The profile is never reconstructed from raw request
	// or model prose.
	RuntimeArtifactScopeProfile *RuntimeArtifactScopeProfile `json:"runtime_artifact_scope_profile,omitempty"`
	// AnchorUserEntities is the typed user-entity context for the trace causal
	// projection's B1 anchor election (§10-B1 归因 + §12.3 裁定3, 2026-07-06;
	// 二轮复核 F1a/F2/F3), populated by CompileObservationLedger from the typed
	// request model in PRIORITY order via observationLedgerAnchorEntities:
	// RuntimeTargets user-source pid (integer handle first, §11-N7 tid-first)
	// and thread, then the R2 entity face (ExactTargets, then
	// AnalyzerHints.Entities). NEVER RawRequest, never model prose, and NEVER
	// the trace_query exploration-cursor RuntimeTargets (F1a). Each entity
	// carries its typed/prose provenance so the match arms honor F2/F3.
	// Consumed only by CompileTraceCausalProjectionSet /
	// CompileTraceCausalProjection to prefer a wakeup_chain path whose end
	// names the user's thread; empty = legacy publication-order anchor.
	AnchorUserEntities []AnchorUserEntity `json:"anchor_user_entities,omitempty"`
}

func (l ObservationLedger) Empty() bool {
	return len(l.Records) == 0
}

// HasDeterministicRuntimeQueryObservation reports whether the accepted ledger
// contains a deterministic runtime-artifact query producer such as trace_query.
// It is intentionally based on typed producer IDs already accepted into the
// ledger, not on user prose or model-authored answer text.
func (l ObservationLedger) HasDeterministicRuntimeQueryObservation() bool {
	return hasDeterministicRuntimeQueryObservation(l.Records)
}

// HasDirectRuntimeObservation reports whether a producer-owned runtime row is
// available independently of investigator aggregate/closure synthesis. The
// authority is compiled at the ledger choke point; callers do not inspect log
// text, trace labels, model prose, or answer prose.
func (l ObservationLedger) HasDirectRuntimeObservation() bool {
	for _, record := range l.Records {
		if record.Origin == AnswerEvidenceOriginRuntimeArtifact &&
			record.ClaimAuthority == ObservationClaimAuthorityDirectObservation {
			return true
		}
	}
	return false
}

// PrioritizeObservationRecords returns a stable, budgeted view of ledger records
// for prompt/reviewer consumers. It uses the typed request contract to avoid two
// bad extremes: source-code evidence should not be crowded out in mixed
// "external fact + current code" questions, and incidental source reads should
// not outrank VCS/log/trace observations in external-only questions.
func PrioritizeObservationRecords(records []ObservationRecord, rm *RequestModel, contract *AnswerContract, limit int) []ObservationRecord {
	if limit <= 0 || len(records) == 0 {
		return nil
	}
	// A rank row that yielded its board seat is a disclosure
	// (TraceObservationRankSeatYielded): the records listed without the
	// disclosures are chosen first, exactly as they would be without them,
	// and the disclosures only fill the slots left over.
	listed, disclosures := partitionTraceRankSeatYielded(records)
	out := prioritizeObservationRecords(listed, rm, contract, limit)
	if room := limit - len(out); room > 0 && len(disclosures) > 0 {
		out = append(out, prioritizeObservationRecords(disclosures, rm, contract, room)...)
	}
	return out
}

func prioritizeObservationRecords(records []ObservationRecord, rm *RequestModel, contract *AnswerContract, limit int) []ObservationRecord {
	if limit <= 0 || len(records) == 0 {
		return nil
	}
	out := append([]ObservationRecord(nil), records...)
	var intent *AnswerIntentContract
	if rm != nil {
		compiled := CompileAnswerIntentContract(*rm, contract)
		intent = &compiled
	}
	sort.SliceStable(out, func(i, j int) bool {
		return observationRecordRankForRequest(out[i], intent, rm) < observationRecordRankForRequest(out[j], intent, rm)
	})
	out = budgetSourceInventoryObservationRecords(out, intent, limit)
	if len(out) > limit {
		selected := budgetObservationRecordsByOrigin(out, intent, limit)
		out = rebalanceNativePresentationRecords(out, selected, intent, rm)
	}
	return out
}

// observationRecordRankForRequest adds one prompt-only relevance preference:
// deterministic runtime records whose subject exactly matches a typed
// user-source RuntimeTarget survive a small prompt budget ahead of unrelated
// background rows.  It does not alter ledger acceptance, fact truth, answer
// gates, or root-cause ordering.  Exploration-cursor targets are excluded by
// the same provenance rule as causal anchor election.
func observationRecordRankForRequest(record ObservationRecord, intent *AnswerIntentContract, rm *RequestModel) int {
	rank := observationRecordRank(record, intent)
	// A finite runtime request names the semantic cards it needs through the
	// typed RuntimeQuestionProfile.  Give those direct carriers a prompt-only
	// survival preference before generic rows from the same target.  Without
	// this, a complete per-CPU roster can consume a compact 10/32-row budget
	// before an exact IO pair, wait census, or pressure-caliber row appears.
	// This does not promote a record into causal rank or principal truth; it
	// merely orders already accepted typed observations.
	if rm != nil && RuntimeObservationRecordMatchesRequestedFactFamily(record, rm.RuntimeQuestionProfile) {
		rank -= 650
		// Keep a requested family's measurement status ahead of otherwise
		// equivalent leaves. A missing family cannot attach a row caveat.
		if record.Unit == "status" && record.Role == AnswerAggregateRoleSupportingCoverage && runtimeObservationProducerIsDeterministicQuery(record.Producer) {
			rank -= 10
		}
	}
	if observationRecordMatchesUserRuntimeTarget(record, rm) {
		rank -= 500
		// A typed ResultCount marks a compact target set/census authority.
		// Keep it ahead of the same target's individual leaf rows under a
		// tight prompt budget; otherwise early occurrences can crowd out the
		// completeness/count record needed to interpret them.
		if record.ResultCount != nil {
			rank -= 45
		}
	}
	return rank
}

func observationRecordMatchesUserRuntimeTarget(record ObservationRecord, rm *RequestModel) bool {
	if rm == nil || strings.TrimSpace(record.Subject) == "" {
		return false
	}
	for _, target := range rm.RuntimeTargets {
		if RuntimeTargetIsExplorationCursorSource(target.Source) {
			continue
		}
		if parsed := threadidentity.Parse(target.Thread); parsed.HasPID {
			pid, _, valid := threadidentity.Identity(target.Thread)
			if !valid || (target.PID > 0 && target.PID != pid) {
				continue
			}
		}
		if target.PID > 0 && target.PID <= RuntimeTargetMaxPID {
			if traceCausalProjectionAnchorLabelMatchesEntity(record.Subject, traceCausalProjectionAnchorEntity{
				value:     strconv.Itoa(target.PID),
				typedLane: true,
			}) {
				return true
			}
			continue // a matching comm cannot override a different known TID
		}
		if strings.TrimSpace(target.Thread) != "" &&
			traceCausalProjectionAnchorLabelMatchesEntity(record.Subject, traceCausalProjectionAnchorEntity{
				value:     target.Thread,
				typedLane: true,
			}) {
			return true
		}
	}
	return false
}

// ObservationRecordMatchesUserRuntimeTarget exposes the same typed
// user-target matcher to answer-authority consumers. It never reads RawRequest
// or model prose; exploration-cursor targets remain excluded.
func ObservationRecordMatchesUserRuntimeTarget(record ObservationRecord, rm *RequestModel) bool {
	return observationRecordMatchesUserRuntimeTarget(record, rm)
}

func budgetSourceInventoryObservationRecords(sorted []ObservationRecord, intent *AnswerIntentContract, limit int) []ObservationRecord {
	if limit <= 0 || len(sorted) <= limit {
		return sorted
	}
	// When the request demands per-member attribute columns, inventory rows are
	// principal answer content: the advisory crowding cap below would collapse
	// N members × k attrs to a handful of rows regardless of rank.
	// budgetObservationRecordsByOrigin stays the overall limiter with its
	// per-requested-origin survival floor.
	if intent != nil && intent.SourceInventoryAttributeDemand {
		return sorted
	}
	sourceInventoryTotal := 0
	nonSourceInventoryTotal := 0
	for _, record := range sorted {
		if observationRecordIsSourceInventory(record) {
			sourceInventoryTotal++
		} else {
			nonSourceInventoryTotal++
		}
	}
	if sourceInventoryTotal == 0 || nonSourceInventoryTotal == 0 {
		return sorted
	}
	budget := sourceInventoryObservationPromptBudget(limit)
	if sourceInventoryTotal <= budget {
		return sorted
	}
	out := make([]ObservationRecord, 0, len(sorted)-sourceInventoryTotal+budget)
	keptSourceInventory := 0
	for _, record := range sorted {
		if !observationRecordIsSourceInventory(record) {
			out = append(out, record)
			continue
		}
		if keptSourceInventory >= budget {
			continue
		}
		keptSourceInventory++
		out = append(out, record)
	}
	return out
}

func sourceInventoryObservationPromptBudget(limit int) int {
	switch {
	case limit <= 4:
		return 1
	case limit <= 8:
		return 2
	case limit <= 14:
		return 4
	default:
		return 6
	}
}

func budgetObservationRecordsByOrigin(sorted []ObservationRecord, intent *AnswerIntentContract, limit int) []ObservationRecord {
	if limit <= 0 || len(sorted) <= limit {
		return sorted
	}
	selected := make([]bool, len(sorted))
	out := make([]ObservationRecord, 0, limit)
	if intent != nil {
		for _, origin := range intent.Origins {
			if len(out) >= limit {
				break
			}
			idx := firstObservationRecordIndexForOrigin(sorted, selected, origin)
			if idx < 0 {
				continue
			}
			selected[idx] = true
			out = append(out, sorted[idx])
		}
	}
	// Producer-owned protocol facts are few, exact, and can arbitrate later
	// model interpretations of the same artifact line. Keep a bounded number
	// visible even when dozens of exact current-source anchors rank ahead of
	// runtime rows. The cap prevents protocol-heavy logs from crowding out the
	// source lane in mixed questions.
	protocolBudget := systemOperationalProtocolPromptBudget(limit)
	protocolSelected := 0
	for i, record := range sorted {
		if selected[i] && observationRecordIsSystemOperationalProtocol(record) {
			protocolSelected++
		}
	}
	for i, record := range sorted {
		if len(out) >= limit || protocolSelected >= protocolBudget {
			break
		}
		if selected[i] || !observationRecordIsSystemOperationalProtocol(record) {
			continue
		}
		selected[i] = true
		out = append(out, record)
		protocolSelected++
	}
	for i, record := range sorted {
		if len(out) >= limit {
			break
		}
		if selected[i] {
			continue
		}
		selected[i] = true
		out = append(out, record)
	}
	return out
}

func systemOperationalProtocolPromptBudget(limit int) int {
	switch {
	case limit <= 0:
		return 0
	case limit <= 4:
		return 1
	case limit <= 8:
		return 2
	default:
		return 4
	}
}

func firstObservationRecordIndexForOrigin(records []ObservationRecord, selected []bool, origin AnswerEvidenceOrigin) int {
	if origin == AnswerEvidenceOriginUnknown {
		return -1
	}
	for i, record := range records {
		if selected[i] || record.Origin != origin {
			continue
		}
		return i
	}
	return -1
}

// ObservationLedgerInput carries existing accepted producer outputs into the
// ledger compiler. The compiler is intentionally side-effect free and must not
// inspect raw user prose or model free text to classify facts.
type ObservationLedgerInput struct {
	recoveryNavigationConsumer *MutableState
	// Current consumer epoch, not the producer fork's retained MutableState.
	// Private pair receipts cannot grant authority after a receiving run resets.
	runtimeMeasurementPairConsumer *MutableState
	// Existing private preparation handles, not JSON-restorable permissions.
	// Used only after current catalog membership and original-source validation.
	runtimeMeasurementInputPreparer    TraceInputPreparer
	runtimeMeasurementAttachedMaterial *attachment.TraceMaterial
	// Full, ephemeral aggregate qualification context captured before the
	// display evidence limit. It never adds direct records to the ledger.
	aggregateSourceClaims      *aggregateSourceClaimContext
	EvidenceItems              []EvidenceItem
	AggregateFacts             []AnswerAggregateFact
	SourceInventoryObservation SourceInventoryObservation
	ToolResults                []ToolResult
	// RuntimeArtifactPreflight and RepoRoot carry the run-entry typed artifact
	// identities into the single ledger minting throat. They let the compiler
	// preserve origin when an attached log/trace happens to live under the
	// repository and is later revisited through read_file/grep. Classification
	// is exact path identity only; neither user/model prose nor file-extension
	// guessing participates.
	RuntimeArtifactPreflight RuntimeArtifactPreflightProfile
	RepoRoot                 string
	// SystemTraceSupplementResults is the SUPP-CORE dedicated lane: the
	// post-explore deterministic trace_query supplement's tool results.
	// Kept OUTSIDE ToolResults so (a) provenance is structural — every
	// record compiled from this lane is stamped SystemSupplement=true —
	// and (b) the explore-stage prompt feed can exclude the lane with a
	// single field clear (dispatch-probability zero displacement).
	SystemTraceSupplementResults []ToolResult
	LogBundle                    *LogBundle
	PerfBundle                   *PerfBundle
	MCPResponses                 []MCPResponse
	RequestModel                 *RequestModel
	AnswerContract               *AnswerContract
	RowSetWriter                 ObservationRowSetWriter
}

// ObservationRowSetWriter stores a large, already-structured row set and
// returns a page-able reference. It is optional: nil keeps ledger compilation
// pure and side-effect-free. Callers with a WorkDir can wire this to the blob
// subsystem without making the types package depend on tool storage.
type ObservationRowSetWriter func(name, content string) string

// CompileObservationLedger projects accepted producer outputs into one read-only
// ledger. It deliberately consumes structured fields and system-authored tool
// origin banners only; raw user prose and model free text must not classify
// records. Private material-purpose receipts revalidate physical generations;
// this is qualification of existing evidence, not new content acquisition.
func CompileObservationLedger(input ObservationLedgerInput) ObservationLedger {
	// CSR #64 ruling 2 (2026-07-05): under the typed explicit-user-exclusion
	// boundary ("不分析代码"), a negative repo search is still a source-code
	// operation — its RESULT stays in the ledger as an advisory observation,
	// but it must not be requalified into the current-source proof lane
	// (ObservationSourceKindForOrigin maps repo_negative_search →
	// current_source, which set CurrentSourceSatisfied in excluded-lane runs;
	// same veto class as CSP #63). This is the single compile throat every
	// producer path funnels through, so aggregate facts, evidence items, and
	// tool results are requalified uniformly. Non-exclude runs keep the
	// historical current_source kind byte-stable: a negative search is the
	// legitimate satisfaction valve for "asked about a symbol that does not
	// exist" questions there.
	excludesCurrentSource := input.RequestModel != nil &&
		input.RequestModel.ExternalObservationPolicy.ExcludesCurrentSource()
	runtimeArtifactSources := compileRuntimeArtifactPreflightSourceIndex(
		input.RuntimeArtifactPreflight,
		input.RepoRoot,
	)
	currentSourceSupport := input.currentSourceSupportWitnesses()
	var out []ObservationRecord
	add := func(record ObservationRecord) {
		if record.Origin == AnswerEvidenceOriginUnknown || !record.Origin.IsValid() {
			return
		}
		record = runtimeArtifactSources.requalify(record)
		record = input.qualifyRecoveryNavigation(record)
		if record.ID == "" {
			record.ID = fmt.Sprintf("obs:%03d", len(out)+1)
		}
		if record.SourceRef.Kind == ObservationSourceUnknown {
			record.SourceRef.Kind = ObservationSourceKindForOrigin(record.Origin)
		}
		if excludesCurrentSource &&
			record.Origin == AnswerEvidenceOriginRepoNegativeSearch &&
			record.SourceRef.Kind == ObservationSourceCurrentSource {
			record.SourceRef.Kind = ObservationSourceCommand
		}
		if record.GroundingPolicy == ClaimGroundingUnknown {
			record.GroundingPolicy = AnswerClaimBindingGroundingPolicy(record.Origin, record.Role)
		}
		if record.Origin == AnswerEvidenceOriginCurrentSource &&
			record.GroundingPolicy == ClaimGroundingHard &&
			!ObservationRecordHasCurrentSourceLineSpan(record) {
			record.GroundingPolicy = ClaimGroundingRepairable
		}
		if !record.ClaimAuthority.IsValid() {
			record.ClaimAuthority = inferObservationClaimAuthority(record)
		}
		record.ModelNotes = cloneObservationModelNotes(record.ModelNotes)
		record.ValueContext = CloneObservationValueContexts(record.ValueContext)
		record.MeasurementSources = CloneTraceSchedulerMeasurementSources(record.MeasurementSources)
		record.StateAccounting = CloneTraceSchedulerStateAccounts(record.StateAccounting)
		record.EventSearchInventory = CloneTraceEventSearchInventory(record.EventSearchInventory)
		if record.TraceComparisonMeasurements != nil {
			record.TraceComparisonMeasurements = *cloneTraceComparisonJSON(&record.TraceComparisonMeasurements)
		}
		record.TracePriorityOverlap = record.TracePriorityOverlap.Clone()
		if record.IORequestEndpoints != nil {
			endpoints := *record.IORequestEndpoints
			record.IORequestEndpoints = &endpoints
		}
		if record.TraceRankSubjects != nil {
			subjects := *record.TraceRankSubjects
			record.TraceRankSubjects = &subjects
		}
		record.TraceIntegrityCaveatForms = cloneTraceIntegrityCaveatForms(record.TraceIntegrityCaveatForms)
		if record.TraceOwnWorkAccount != nil {
			account := *record.TraceOwnWorkAccount
			record.TraceOwnWorkAccount = &account
		}
		out = append(out, record)
	}
	compileEvidenceItemObservations(input.EvidenceItems, add)
	if input.RequestModel != nil {
		if selection := input.RequestModel.NativeFrameSelection; selection != nil && selection.Workbench != nil {
			for _, record := range selection.Workbench.Observations() {
				add(record)
			}
		}
	}
	answerAggregateFacts := ProjectLogPeerRelationAnswerAuthority(input.AggregateFacts, input.LogBundle)
	compileAggregateFactObservations(answerAggregateFacts, input.RequestModel, input.RowSetWriter, currentSourceSupport, input, add)
	compileSourceInventoryObservationObservations(input.SourceInventoryObservation, input.RowSetWriter, add)
	// SUPP-CORE: supplement results compile through the SAME tool-result
	// path (single value source — identical record shapes to model-
	// dispatched trace_query calls), appended AFTER the model results so
	// index-anchored fallback IDs stay collision-free. Records from the
	// supplement segment are stamped SystemSupplement=true (audit lane).
	toolResults := input.ToolResults
	supplementFrom := len(toolResults)
	if len(input.SystemTraceSupplementResults) > 0 {
		combined := make([]ToolResult, 0, supplementFrom+len(input.SystemTraceSupplementResults))
		combined = append(combined, toolResults...)
		combined = append(combined, input.SystemTraceSupplementResults...)
		toolResults = combined
	}
	compileToolResultObservations(toolResults, supplementFrom, input.RepoRoot, input.RowSetWriter, add)
	compileLogBundleObservations(input.LogBundle, add)
	compilePerfBundleObservations(input.PerfBundle, add)
	compileMCPResponseObservations(input.MCPResponses, add)
	out = reconcileRuntimeObservationProducerPrecedence(out)
	runtimeArtifactSourcesSnapshot := compileRuntimeArtifactSourceIdentities(out)
	out = dedupeObservationRecords(out)
	for i := range out {
		// Reconciliation can demote a pre-triage row after the central add
		// throat. Recompute only when that typed demotion makes the previous
		// direct default stale; producer-stamped explicit authorities survive.
		if out[i].ProvenanceLane == ObservationProvenanceInferredUpstreamPossibility {
			out[i].ClaimAuthority = ObservationClaimAuthorityModelInference
		} else if !out[i].ClaimAuthority.IsValid() {
			out[i].ClaimAuthority = inferObservationClaimAuthority(out[i])
		}
	}
	return ObservationLedger{
		runtimeDisplayScopes:        BuildRuntimeObservationDisplayScopes(input),
		traceRankUserFocus:          traceRankUserFocusFromRequest(input.RequestModel),
		Records:                     out,
		RuntimeArtifactSources:      runtimeArtifactSourcesSnapshot,
		RuntimeArtifactScopeProfile: observationLedgerRuntimeArtifactScopeProfile(input.RequestModel),
		AnchorUserEntities:          observationLedgerAnchorEntities(input.RequestModel),
	}
}

func inferObservationClaimAuthority(record ObservationRecord) ObservationClaimAuthority {
	if record.ProvenanceLane == ObservationProvenanceInferredUpstreamPossibility ||
		record.Origin == AnswerEvidenceOriginSystemInference ||
		strings.EqualFold(strings.TrimSpace(record.Producer), "aggregate_facts") {
		return ObservationClaimAuthorityModelInference
	}
	if record.Origin == AnswerEvidenceOriginCurrentSource &&
		(record.GroundingStatus == GroundingGrounded || record.GroundingStatus == GroundingRecovered ||
			ObservationRecordHasCurrentSourceLineSpan(record)) {
		return ObservationClaimAuthorityIndependentlyProven
	}
	return ObservationClaimAuthorityDirectObservation
}

func observationLedgerRuntimeArtifactScopeProfile(rm *RequestModel) *RuntimeArtifactScopeProfile {
	if rm == nil || rm.RuntimeArtifactScopeProfile == nil {
		return nil
	}
	return CloneRuntimeArtifactScopeProfile(rm.RuntimeArtifactScopeProfile)
}

// observationLedgerAnchorEntities projects the typed request-model target
// context into the B1 anchor-election entity list (§12.3 裁定3; 二轮复核
// F1a/F2/F3/F4), in priority order with per-entity typed/prose provenance:
//
//  1. RuntimeTargets — TYPED lane, but ONLY user-source targets. The
//     trace_query exploration cursor (Source=trace_query_explicit_tool_call)
//     is EXCLUDED (F1a): it tracks where the model is looking, not what the
//     user asked, and letting the cursor self-match its own drilled path would
//     hijack the anchor + short-circuit the 免责横幅 with a FALSE
//     ‹用户关注线程›. The pid (integer handle first, §11-N7 tid-first) is
//     bounded by RuntimeTargetMaxPID (F4); the thread label follows.
//  2. ExactTargets — TYPED lane (the analyzer's exact user shortlist).
//  3. AnalyzerHints.Entities — PROSE lane: free text the analyzer lifted from
//     the request, so the tid-tail / bare-int mining arms are OFF (F2/F3); a
//     prose entity matches only via "pid=N" / whole-canonical equality.
//
// Raw user prose is NEVER parsed here. The R2 entity face (ExactTargets +
// Entities) mirrors the tool-side runtimeTraceProjUserFocusFromBusContext so
// the anchor election and the 🎯 root label comparison read the same user
// entities; the RuntimeTargets lane is the ADDITIONAL typed handle the tool
// side gets separately through the pinned-focus channel.
// Present RuntimeTargetProfile declarations supersede these legacy fallbacks:
// only the shared resolver's authorized typed targets may elect a user root.
func observationLedgerAnchorEntities(rm *RequestModel) []AnchorUserEntity {
	if rm == nil {
		return nil
	}
	if entities, present := RuntimeUserTargetAnchorEntities(rm); present {
		return entities
	}
	var out []AnchorUserEntity
	seen := map[string]bool{}
	add := func(value string, typedLane bool) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		key := strconv.FormatBool(typedLane) + "\x00" + value
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, AnchorUserEntity{Value: value, TypedLane: typedLane})
	}
	for _, target := range rm.RuntimeTargets {
		if RuntimeTargetIsExplorationCursorSource(target.Source) {
			continue // F1a: the model's exploration cursor is not a user entity.
		}
		if target.PID > 0 && target.PID <= RuntimeTargetMaxPID {
			add(strconv.Itoa(target.PID), true)
		}
		add(target.Thread, true)
	}
	for _, entity := range rm.AnalyzerHints.ExactTargets {
		add(entity, true)
	}
	for _, entity := range rm.AnalyzerHints.Entities {
		add(entity, false)
	}
	return out
}

func reconcileRuntimeObservationProducerPrecedence(records []ObservationRecord) []ObservationRecord {
	if len(records) == 0 || !hasDeterministicRuntimeQueryObservation(records) {
		return records
	}
	out := append([]ObservationRecord(nil), records...)
	for i := range out {
		record := out[i]
		if record.Origin != AnswerEvidenceOriginRuntimeArtifact || !runtimeObservationProducerIsPreTriage(record.Producer) {
			continue
		}
		// PerfObservation is a mixed-authority carrier. Its compile path stamps
		// model/legacy navigation rows explicitly; a validator-owned row uses
		// the same producer family but must not be demoted merely because a
		// later trace_query exists.
		if strings.HasPrefix(record.ID, "perf:observation:") &&
			!observationRecordHasRichNote(record, TraceNoteMarkerNavigationOnly) {
			continue
		}
		if NormalizeAnswerAggregateRole(record.Role).IsPrincipal() {
			record.Role = AnswerAggregateRoleSupportingCoverage
		}
		record.GroundingPolicy = ClaimGroundingSoft
		record.ProvenanceLane = ObservationProvenanceInferredUpstreamPossibility
		record.RichNotes = appendUniqueObservationString(record.RichNotes, TraceNoteMarkerAdvisoryPretriage)
		out[i] = record
	}
	return out
}

func hasDeterministicRuntimeQueryObservation(records []ObservationRecord) bool {
	for _, record := range records {
		if record.Origin != AnswerEvidenceOriginRuntimeArtifact {
			continue
		}
		if runtimeObservationProducerIsDeterministicQuery(record.Producer) {
			return true
		}
	}
	return false
}

func runtimeObservationProducerIsDeterministicQuery(producer string) bool {
	switch runtimeObservationProducerBase(producer) {
	case "trace_query":
		return true
	default:
		return false
	}
}

// RuntimeObservationProducerIsDeterministicQuery is the exported chokepoint for
// classifying a runtime-artifact producer id (e.g. trace_query, trace_query:run2)
// as a deterministic query producer. All cross-package consumers MUST route
// through this instead of an inline exact-match on Producer == "trace_query",
// which silently misses run-suffixed ids like "trace_query:run2".
func RuntimeObservationProducerIsDeterministicQuery(producer string) bool {
	return runtimeObservationProducerIsDeterministicQuery(producer)
}

func runtimeObservationProducerIsPreTriage(producer string) bool {
	switch runtimeObservationProducerBase(producer) {
	case "perf_trace", "emit_perf_trace":
		return true
	default:
		return false
	}
}

func runtimeObservationProducerBase(producer string) string {
	producer = strings.ToLower(strings.TrimSpace(producer))
	if producer == "" {
		return ""
	}
	if before, _, ok := strings.Cut(producer, ":"); ok {
		producer = before
	}
	return strings.TrimSpace(producer)
}

type observationRecordMergeKey struct {
	UnverifiedNegativeClaim bool
	Origin                  AnswerEvidenceOrigin
	SourceRef               ObservationSourceRef
	Span                    ObservationSpan
	EvidenceKind            EvidenceKind
	AnchorKind              AnchorKind
	EvidenceScope           EvidenceScope
	ClaimKey                string
	Subject                 string
	Predicate               string
	Object                  string
	Value                   string
	Negative                bool
	ResultCount             string
	Scope                   string
	GroundingStatus         GroundingStatus
	// OwnWorkAccountFact (HMC377 R-377-11 ③): the typed own-work account
	// part a record belongs to. Two records of different parts of one
	// account can share subject, value and span (a one-member family whose
	// member is the whole window: the wait record of the span and the
	// own-work family record both publish its wall); they are two facts.
	OwnWorkAccountFact string
}

func dedupeObservationRecords(in []ObservationRecord) []ObservationRecord {
	if len(in) < 2 {
		return in
	}
	out := make([]ObservationRecord, 0, len(in))
	seen := map[observationRecordMergeKey]int{}
	for _, record := range in {
		key, ok := observationRecordMergeKeyFor(record)
		if !ok {
			out = append(out, record)
			continue
		}
		if idx, exists := seen[key]; exists {
			out[idx] = mergeObservationRecord(out[idx], record)
			continue
		}
		seen[key] = len(out)
		out = append(out, record)
	}
	return out
}

func observationRecordMergeKeyFor(record ObservationRecord) (observationRecordMergeKey, bool) {
	if !observationRecordHasMergeAnchor(record) {
		return observationRecordMergeKey{}, false
	}
	resultCount := ""
	if record.ResultCount != nil {
		resultCount = strconv.Itoa(*record.ResultCount)
	}
	return observationRecordMergeKey{
		UnverifiedNegativeClaim: record.aggregateKind == AnswerAggregateNegativeObservation,
		Origin:                  record.Origin,
		SourceRef:               record.SourceRef,
		Span:                    record.Span,
		EvidenceKind:            record.EvidenceKind,
		AnchorKind:              record.AnchorKind,
		EvidenceScope:           record.EvidenceScope,
		ClaimKey:                strings.TrimSpace(record.ClaimKey),
		Subject:                 strings.TrimSpace(record.Subject),
		Predicate:               strings.TrimSpace(record.Predicate),
		Object:                  strings.TrimSpace(record.Object),
		Value:                   strings.TrimSpace(record.Value),
		Negative:                record.Negative,
		ResultCount:             resultCount,
		Scope:                   strings.TrimSpace(record.Scope),
		GroundingStatus:         record.GroundingStatus,
		OwnWorkAccountFact:      record.TraceOwnWorkAccount.Fact(),
	}, true
}

func observationRecordHasMergeAnchor(record ObservationRecord) bool {
	if ObservationRecordHasCurrentSourceLineSpan(record) {
		return true
	}
	ref := record.SourceRef
	if strings.TrimSpace(ref.PayloadRef) != "" ||
		strings.TrimSpace(ref.RowSetRef) != "" ||
		strings.TrimSpace(ref.PageRef) != "" ||
		strings.TrimSpace(ref.RawRef) != "" ||
		strings.TrimSpace(ref.ArtifactID) != "" ||
		strings.TrimSpace(ref.URL) != "" ||
		strings.TrimSpace(ref.ResourceURI) != "" ||
		strings.TrimSpace(ref.Commit) != "" ||
		strings.TrimSpace(ref.Command) != "" ||
		strings.TrimSpace(ref.Path) != "" {
		return true
	}
	if strings.TrimSpace(record.ClaimKey) == "" {
		return false
	}
	return strings.TrimSpace(record.Value) != "" || record.ResultCount != nil || record.Negative
}

func mergeObservationRecord(dst, src ObservationRecord) ObservationRecord {
	// The merge key includes the full source receipt, scope, value and span.
	// Only native typed metadata can fill a legacy missing display account.
	if len(dst.StateAccounting) == 0 && RuntimeObservationProducerIsDeterministicQuery(src.Producer) {
		dst.StateAccounting = CloneTraceSchedulerStateAccounts(src.StateAccounting)
	}
	if AnswerAggregateRolePriority(src.Role) > AnswerAggregateRolePriority(dst.Role) {
		dst.Role = src.Role
	}
	if observationGroundingPolicyPriority(src.GroundingPolicy) > observationGroundingPolicyPriority(dst.GroundingPolicy) {
		dst.GroundingPolicy = src.GroundingPolicy
	}
	if observationProvenanceLanePriority(src.ProvenanceLane) > observationProvenanceLanePriority(dst.ProvenanceLane) {
		dst.ProvenanceLane = src.ProvenanceLane
	}
	if observationClaimAuthorityPriority(src.ClaimAuthority) > observationClaimAuthorityPriority(dst.ClaimAuthority) {
		dst.ClaimAuthority = src.ClaimAuthority
	}
	if dst.Summary == "" {
		dst.Summary = strings.TrimSpace(src.Summary)
	}
	dst.RichNotes = mergeObservationRecordRichNotes(dst, src)
	dst.ModelNotes = mergeObservationModelNotes(dst.ModelNotes, src.ModelNotes)
	dst.ValueContext = mergeObservationValueContexts(dst.ValueContext, src.ValueContext)
	dst.SupportRefs = appendUniqueObservationStrings(dst.SupportRefs, src.SupportRefs...)
	if dst.RawExcerpt == "" {
		dst.RawExcerpt = strings.TrimSpace(src.RawExcerpt)
	}
	if dst.ObservedAt == "" {
		dst.ObservedAt = strings.TrimSpace(src.ObservedAt)
	}
	if dst.ResultCount == nil && src.ResultCount != nil {
		n := *src.ResultCount
		dst.ResultCount = &n
	}
	if src.Confidence > dst.Confidence {
		dst.Confidence = src.Confidence
	}
	return dst
}

func observationClaimAuthorityPriority(authority ObservationClaimAuthority) int {
	switch authority {
	case ObservationClaimAuthorityIndependentlyProven:
		return 3
	case ObservationClaimAuthorityDirectObservation:
		return 2
	case ObservationClaimAuthorityModelInference:
		return 1
	default:
		return 0
	}
}

func mergeObservationRecordRichNotes(dst, src ObservationRecord) []string {
	var out []string
	out = appendUniqueObservationString(out, dst.Summary)
	out = appendUniqueObservationStrings(out, dst.RichNotes...)
	if strings.TrimSpace(src.Summary) != strings.TrimSpace(dst.Summary) {
		out = appendUniqueObservationString(out, src.Summary)
	}
	out = appendUniqueObservationStrings(out, src.RichNotes...)
	return out
}

func observationProvenanceLanePriority(lane ObservationProvenanceLane) int {
	switch lane {
	case ObservationProvenanceObservedDirectCause:
		return 4
	case ObservationProvenanceObservedErrorOccurrence:
		return 3
	case ObservationProvenanceInferredUpstreamPossibility:
		return 2
	case ObservationProvenanceArtifactSpan:
		return 1
	default:
		return 0
	}
}

func observationGroundingPolicyPriority(policy ClaimGroundingPolicy) int {
	switch policy {
	case ClaimGroundingHard:
		return 3
	case ClaimGroundingRepairable:
		return 2
	case ClaimGroundingSoft:
		return 1
	default:
		return 0
	}
}

func appendUniqueObservationStrings(dst []string, values ...string) []string {
	for _, value := range values {
		dst = appendUniqueObservationString(dst, value)
	}
	return dst
}

func appendUniqueObservationString(dst []string, value string) []string {
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	if value == "" {
		return dst
	}
	for _, existing := range dst {
		if strings.Join(strings.Fields(strings.TrimSpace(existing)), " ") == value {
			return dst
		}
	}
	return append(dst, value)
}

func ObservationSourceKindForOrigin(origin AnswerEvidenceOrigin) ObservationSourceKind {
	switch origin {
	case AnswerEvidenceOriginCurrentSource:
		return ObservationSourceCurrentSource
	case AnswerEvidenceOriginVCSMetadata:
		return ObservationSourceVCSMetadata
	case AnswerEvidenceOriginVCSDiff:
		return ObservationSourceVCSDiff
	case AnswerEvidenceOriginRuntimeArtifact:
		return ObservationSourceRuntimeArtifact
	case AnswerEvidenceOriginCommandMeasurement:
		return ObservationSourceCommand
	case AnswerEvidenceOriginRepoNegativeSearch:
		return ObservationSourceCurrentSource
	case AnswerEvidenceOriginCrossRepoIndex:
		return ObservationSourceCrossRepoIndex
	case AnswerEvidenceOriginExternalDocument:
		return ObservationSourceExternalDocument
	case AnswerEvidenceOriginWebPage:
		return ObservationSourceWebPage
	case AnswerEvidenceOriginMCPResource:
		return ObservationSourceMCPResource
	case AnswerEvidenceOriginConnectorResource:
		return ObservationSourceConnector
	case AnswerEvidenceOriginSystemInference:
		return ObservationSourceModelClaim
	default:
		return ObservationSourceUnknown
	}
}

// ObservationRecordHasCurrentSourceLineSpan reports whether a ledger record has
// an exact current-checkout file span. This is the shared predicate for
// source-line citation eligibility; external artifact lines, VCS hunks, command
// output rows, and ungrounded current-source leads deliberately return false.
func ObservationRecordHasCurrentSourceLineSpan(record ObservationRecord) bool {
	if record.Origin != AnswerEvidenceOriginCurrentSource {
		return false
	}
	if record.SourceRef.Kind != ObservationSourceCurrentSource && record.SourceRef.Kind != ObservationSourceUnknown {
		return false
	}
	if strings.TrimSpace(record.SourceRef.Path) == "" || record.Span.LineStart <= 0 {
		return false
	}
	if record.GroundingStatus == GroundingUngrounded {
		return false
	}
	switch record.EvidenceScope {
	case ScopeLine, ScopeLineRange, ScopeSection, ScopeFile, "":
		return true
	default:
		return false
	}
}

// ObservationRecordHasStrongCurrentSourceAnchor is the prompt-budget priority
// predicate for current-source records whose anchor shape is specific enough to
// explain current behavior. It is stricter than "has a line span" but still
// supports mechanisms, config/literal facts, and definitions across languages.
func ObservationRecordHasStrongCurrentSourceAnchor(record ObservationRecord) bool {
	if !ObservationRecordHasCurrentSourceLineSpan(record) {
		return false
	}
	switch record.AnchorKind {
	case AnchorDefinition,
		AnchorCall,
		AnchorCondition,
		AnchorReturn,
		AnchorAssignment,
		AnchorInitializer,
		AnchorImport,
		AnchorStringLiteral:
		return true
	default:
		return false
	}
}

func observationRecordRank(record ObservationRecord, intent *AnswerIntentContract) int {
	rank := 1000
	requestedOrigin := intent == nil || intent.HasOrigin(record.Origin)
	if requestedOrigin {
		rank -= 300
	} else {
		rank += 120
	}
	if record.Origin == AnswerEvidenceOriginCurrentSource && requestedOrigin {
		rank -= 120
		if ObservationRecordHasStrongCurrentSourceAnchor(record) {
			rank -= 160
		}
	}
	if NormalizeAnswerAggregateRole(record.Role).IsPrincipal() {
		rank -= 90
	}
	if observationRecordIsPrincipalAggregate(record) {
		rank -= 120
	}
	// System-decoded operational protocol rows own the exact meaning and unit
	// of their producer fields. Reserve bounded prompt priority for them ahead
	// of later model-authored aggregates so a compact ledger cannot hide the
	// source of truth it is supposed to arbitrate. This is display ranking over
	// typed records only; it does not inspect or gate user/model prose.
	if observationRecordIsSystemOperationalProtocol(record) {
		rank -= 180
	}
	switch record.Origin {
	case AnswerEvidenceOriginCurrentSource:
		rank -= 40
	case AnswerEvidenceOriginVCSMetadata, AnswerEvidenceOriginVCSDiff:
		rank -= 35
	case AnswerEvidenceOriginRuntimeArtifact, AnswerEvidenceOriginCommandMeasurement:
		rank -= 30
	case AnswerEvidenceOriginRepoNegativeSearch:
		rank -= 25
	}
	if record.Origin == AnswerEvidenceOriginRuntimeArtifact && runtimeObservationProducerIsDeterministicQuery(record.Producer) {
		rank -= 70
	}
	if !runtimeObservationProducerIsDeterministicQuery(record.Producer) && IsNativeRuntimeFactPresentationRecord(record) {
		// Display the native receipt before model-authored triage coordinates.
		// This does not widen causal, clock or query-window authority.
		rank -= 170
	}
	if record.Origin == AnswerEvidenceOriginRuntimeArtifact && runtimeObservationProducerIsPreTriage(record.Producer) {
		rank += 60
		if observationRecordHasRichNote(record, TraceNoteMarkerAdvisoryPretriage) {
			rank += 140
		}
	}
	switch record.ProvenanceLane {
	case ObservationProvenanceObservedDirectCause:
		rank -= 25
	case ObservationProvenanceObservedErrorOccurrence:
		rank -= 15
	case ObservationProvenanceInferredUpstreamPossibility:
		rank += 60
	}
	if record.Negative {
		rank -= 20
	}
	if strings.TrimSpace(record.Summary) != "" {
		rank -= 15
	}
	if strings.TrimSpace(record.RawExcerpt) != "" || len(record.RichNotes) > 0 {
		rank -= 5
	}
	if observationRecordIsSourceInventorySet(record) {
		rank -= 180
	} else if observationRecordIsSourceInventoryAttribute(record) &&
		(intent == nil || !intent.SourceInventoryAttributeDemand) {
		// Attribute rows are advisory context unless the compiled contract says
		// the request demands per-member attribute columns. The demand lane is
		// neutral, not a boost: equal rank preserves the compile-order
		// member→attr interleave under sort.SliceStable, while any negative
		// adjustment would rank attrs above their own member rows and, under
		// budget pressure, keep orphan columns whose row anchors were dropped.
		rank += 30
	}
	return rank
}

func observationRecordIsSystemOperationalProtocol(record ObservationRecord) bool {
	return strings.TrimSpace(record.Producer) == "log_protocol_decoder" &&
		strings.HasPrefix(strings.TrimSpace(record.ID), "log:protocol:") &&
		NormalizeAnswerAggregateRole(record.Role).IsPrincipal()
}

func observationRecordHasRichNote(record ObservationRecord, note string) bool {
	for _, got := range record.RichNotes {
		if strings.TrimSpace(got) == note {
			return true
		}
	}
	return false
}

func observationRecordIsPrincipalAggregate(record ObservationRecord) bool {
	return strings.HasPrefix(strings.TrimSpace(record.ID), "aggregate:") &&
		NormalizeAnswerAggregateRole(record.Role).IsPrincipal()
}

func observationRecordIsSourceInventory(record ObservationRecord) bool {
	return strings.HasPrefix(strings.TrimSpace(record.ID), "source_inventory:") ||
		strings.Contains(strings.ToLower(strings.TrimSpace(record.Producer)), "source_inventory")
}

func observationRecordIsSourceInventorySet(record ObservationRecord) bool {
	id := strings.TrimSpace(record.ID)
	return strings.HasPrefix(id, "source_inventory:set:")
}

func observationRecordIsSourceInventoryAttribute(record ObservationRecord) bool {
	id := strings.TrimSpace(record.ID)
	return strings.HasPrefix(id, "source_inventory:") && strings.Contains(id, ":attr:")
}

func compileEvidenceItemObservations(items []EvidenceItem, add func(ObservationRecord)) {
	for i, ev := range items {
		if strings.TrimSpace(ev.Source) == "" && strings.TrimSpace(ev.Summary) == "" {
			continue
		}
		role := AnswerAggregateRoleSupportingCoverage
		if ev.Salience == SalienceLoadBearing || ev.Salience == SalienceExhaustListed {
			role = AnswerAggregateRolePrincipalAnswer
		}
		id := strings.TrimSpace(ev.ID)
		if id == "" {
			id = fmt.Sprintf("evidence:%d", i)
		} else {
			id = "evidence:" + id
		}
		origin := evidenceItemObservationOrigin(ev)
		// CSP-RM F-2 (§29.21 review, 2026-07-10): the third bypass. An
		// evidence item whose grounding pass VERIFIED FAILURE
		// (GroundingUngrounded — the model-emitted file:line did not match
		// the checkout) must not mint a current-source proof record: it fed
		// CurrentSourceRecordCount → CurrentSourceSatisfied exactly like the
		// aggregate-fact fallbacks (the donghu pseudo-citation shape). It is
		// requalified onto the same advisory lane (system_inference /
		// kind=model_claim), lossless — path/span/summary retained for
		// display faces, which already exclude Ungrounded from every
		// citation-eligible surface (ObservationRecordHasCurrentSourceLineSpan,
		// answer_surface_plan, enumeration display). Deliberately narrow:
		//   - GroundingGrounded stays current_source (tool-verified);
		//   - GroundingRecovered stays current_source (deterministic
		//     index/symbol-table recovery — the CSR #64 P4 supply lane and
		//     the tier1 current-repo-evidence pin depend on it);
		//   - empty status stays current_source (legacy deterministic scans;
		//     the grounding pass not running is NOT a verified failure —
		//     absence never guesses).
		if origin == AnswerEvidenceOriginCurrentSource && ev.GroundingStatus == GroundingUngrounded {
			origin = AnswerEvidenceOriginSystemInference
		}
		var notes []string
		claimAuthority := ObservationClaimAuthorityUnknown
		if EvidenceIsDerivationCandidate(ev) {
			// Keep the source coordinates and expression for inspection, but do
			// not let the derived claim or a later aggregate borrowing its line
			// become independently proven merely because that line exists.
			origin = AnswerEvidenceOriginSystemInference
			role = AnswerAggregateRoleSupportingCoverage
			claimAuthority = ObservationClaimAuthorityModelInference
			notes = []string{EvidenceDerivationBoundary(ev)}
		}
		add(ObservationRecord{
			ID:              id,
			Origin:          origin,
			Producer:        firstNonEmptyString(ev.Producer, "evidence_item"),
			Role:            role,
			GroundingPolicy: AnswerClaimBindingGroundingPolicy(origin, role),
			ClaimAuthority:  claimAuthority,
			SourceRef:       sourceRefForEvidenceItem(ev, origin),
			Span: ObservationSpan{
				LineStart: ev.LineStart,
				LineEnd:   ev.LineEnd,
			},
			ClaimKey:        firstNonEmptyString(ev.AnchorSymbol, ev.Subject, ev.ID),
			EvidenceKind:    ev.Kind,
			AnchorKind:      ev.AnchorKind,
			EvidenceScope:   ev.Scope,
			GroundingStatus: ev.GroundingStatus,
			Subject:         strings.TrimSpace(ev.Subject),
			Predicate:       strings.TrimSpace(ev.Predicate),
			Object:          strings.TrimSpace(ev.Object),
			Summary:         strings.TrimSpace(ev.Summary),
			RawExcerpt:      strings.TrimSpace(ev.Snippet),
			RichNotes:       notes,
			SupportRefs:     cloneStringSlice(ev.SurfaceTerms),
			SurfaceTerms:    cloneStringSlice(ev.SurfaceTerms),
			Confidence:      ev.Confidence,
		})
	}
}

func evidenceItemObservationOrigin(ev EvidenceItem) AnswerEvidenceOrigin {
	switch ev.Origin {
	case ClaimOriginLog, ClaimOriginPerf:
		return AnswerEvidenceOriginRuntimeArtifact
	default:
		if RuntimeArtifactPathKind(ev.Source) != "" {
			return AnswerEvidenceOriginRuntimeArtifact
		}
		return AnswerEvidenceOriginCurrentSource
	}
}

func sourceRefForEvidenceItem(ev EvidenceItem, origin AnswerEvidenceOrigin) ObservationSourceRef {
	path := strings.TrimSpace(ev.Source)
	if origin == AnswerEvidenceOriginSystemInference {
		// F-2: ungrounded model-claimed evidence — advisory kind, path kept
		// lossless (the authority counts neither this Origin nor this Kind).
		return ObservationSourceRef{
			Kind: ObservationSourceModelClaim,
			Path: path,
		}
	}
	if origin != AnswerEvidenceOriginRuntimeArtifact {
		return ObservationSourceRef{
			Kind: ObservationSourceCurrentSource,
			Path: path,
		}
	}
	artifactKind := runtimeArtifactKindForEvidenceItem(ev)
	artifactID := path
	if artifactID == "" {
		artifactID = "runtime_artifact"
	}
	return ObservationSourceRef{
		Kind:         ObservationSourceRuntimeArtifact,
		Path:         path,
		ArtifactID:   artifactID,
		ArtifactKind: artifactKind,
	}
}

func runtimeArtifactKindForEvidenceItem(ev EvidenceItem) string {
	switch ev.Origin {
	case ClaimOriginLog:
		return "log"
	case ClaimOriginPerf:
		return "trace"
	}
	if kind := RuntimeArtifactPathKind(ev.Source); kind != "" {
		return kind
	}
	return "runtime_artifact"
}

func compileAggregateFactObservations(facts []AnswerAggregateFact, rm *RequestModel, rowSetWriter ObservationRowSetWriter, currentSourceSupport currentSourceSupportWitnessIndex, source ObservationLedgerInput, add func(ObservationRecord)) {
	sourceClaims := compileAggregateSourceClaimContext(source)
	for i, fact := range facts {
		role := AnswerAggregateFactRoleForRequest(fact, rm)
		claimAuthority := ObservationClaimAuthorityModelInference
		if aggregateFactHasIndependentTypedAuthorityInContext(fact, rm, sourceClaims) {
			claimAuthority = ObservationClaimAuthorityIndependentlyProven
		}
		origins := AnswerAggregateFactEvidenceOrigins(fact, rm)
		if len(origins) == 0 {
			// CSP-RM (§29.21): the ledger-side re-stamp is the second copy of
			// the terminal model-claim fallback and must mint the same ADVISORY
			// origin. Before the fix it re-stamped current_source ABOVE the
			// zero-emission chokepoint inside AnswerAggregateFactEvidenceOrigins,
			// so a typed-exclude run ("不分析代码") with a non-runtime-carryable
			// fact kind (e.g. AnswerAggregateExcluded) still compiled a
			// current_source record and set CurrentSourceSatisfied (probe
			// 2026-07-10: exclude + Excluded-kind fact → satisfied=true) — the
			// CSP #63 pollution class through the back door. system_inference
			// keeps the record lossless and advisory in every run shape.
			origins = []AnswerEvidenceOrigin{AnswerEvidenceOriginSystemInference}
		}
		dims := aggregateDimensionMap(fact.Dimensions)
		compiledOrigins := map[AnswerEvidenceOrigin]bool{}
		for _, origin := range origins {
			// CSP-RM A1 (§29.23): an aggregate fact is model-authored, so an
			// explicit origin=current_source token remains useful to the emit-time
			// support validator but is not itself a deterministic witness. Requalify
			// it at the ledger minting choke point. The one retained proof lane is
			// A2: current source was required AND every source-shaped SupportRef
			// is bound to an already Grounded/Recovered deterministic evidence/tool
			// coordinate. A bare model file:line is syntax, not a witness.
			var currentSourceBinding currentSourceSupportBinding
			if origin == AnswerEvidenceOriginCurrentSource {
				binding, grounded := currentSourceSupport.bindFact(fact)
				if rm == nil || !rm.CurrentSourceLaneDecision().RequiresCurrentSource() || !grounded {
					origin = AnswerEvidenceOriginSystemInference
				} else {
					currentSourceBinding = binding
				}
			}
			if compiledOrigins[origin] {
				continue
			}
			compiledOrigins[origin] = true
			resultCount := aggregateFactResultCount(fact, dims)
			sourceRef := sourceRefForAggregateFact(origin, dims)
			span := observationSpanForAggregateFact(dims)
			groundingStatus := GroundingStatus("")
			if origin == AnswerEvidenceOriginCurrentSource {
				// Publish the canonical witnessed coordinate, not conflicting model
				// dimensions, so every proof-lane aggregate record is auditable.
				sourceRef.Path = currentSourceBinding.path
				span.LineStart = currentSourceBinding.lineStart
				span.LineEnd = currentSourceBinding.lineEnd
				groundingStatus = currentSourceBinding.status
			}
			if sourceRef.RowSetRef == "" {
				sourceRef.RowSetRef = observationRowSetRefForAggregateFact(rowSetWriter, i, origin, fact)
			}
			add(ObservationRecord{
				aggregateKind:   fact.Kind,
				ID:              fmt.Sprintf("aggregate:%d#%s", i, origin),
				Origin:          origin,
				Producer:        firstNonEmptyString(fact.Provenance, "aggregate_facts"),
				Role:            role,
				GroundingPolicy: aggregateBindingGroundingPolicy(fact, origin, role),
				ProvenanceLane:  observationProvenanceLaneForAggregateFact(dims),
				ClaimAuthority:  claimAuthority,
				SourceRef:       sourceRef,
				Span:            span,
				ClaimKey:        firstNonEmptyString(dims["target"], dims["query"], dims["pattern"], dims["predicate"], fact.Label),
				Subject:         firstNonEmptyString(dims["target"], dims["query"], dims["pattern"], fact.Label),
				Predicate:       dims["predicate"],
				Value:           strings.TrimSpace(fact.Value),
				Unit:            strings.TrimSpace(fact.Unit),
				Negative:        fact.Kind == AnswerAggregateNegativeSearch || fact.Kind == AnswerAggregateNegativeObservation,
				ResultCount:     resultCount,
				Summary:         strings.TrimSpace(fact.Label),
				RichNotes:       aggregateFactObservationRichNotes(fact),
				ModelNotes:      aggregateFactObservationModelNotes(fact),
				SupportRefs:     cloneStringSlice(fact.SupportRefs),
				ObservedAt:      dims["searched_at"],
				Scope:           dims["scope"],
				GroundingStatus: groundingStatus,
			})
		}
	}
}

func observationProvenanceLaneForAggregateFact(dims map[string]string) ObservationProvenanceLane {
	if len(dims) == 0 {
		return ObservationProvenanceUnknown
	}
	return NormalizeObservationProvenanceLane(firstNonEmptyString(
		dims["observation_lane"],
		dims["runtime_lane"],
		dims["provenance_lane"],
	))
}

const observationRowSetMinRows = 24

type observationRowSetLine struct {
	Index        int                   `json:"index"`
	Member       string                `json:"member,omitempty"`
	SupportRef   string                `json:"support_ref,omitempty"`
	Note         string                `json:"note,omitempty"`
	ModelNote    *ObservationModelNote `json:"model_note,omitempty"`
	SurfaceTerms []string              `json:"surface_terms,omitempty"`
	Label        string                `json:"label,omitempty"`
	Kind         string                `json:"kind,omitempty"`
	Role         string                `json:"role,omitempty"`
}

func observationRowSetRefForAggregateFact(writer ObservationRowSetWriter, factIndex int, origin AnswerEvidenceOrigin, fact AnswerAggregateFact) string {
	if writer == nil || observationRowSetStructuredRowCount(fact) < observationRowSetMinRows {
		return ""
	}
	content := observationRowSetJSONLForAggregateFact(fact)
	if strings.TrimSpace(content) == "" {
		return ""
	}
	name := fmt.Sprintf("aggregate-%03d-%s-row-set.jsonl", factIndex, origin)
	return strings.TrimSpace(writer(name, content))
}

func observationRowSetJSONLForAggregateFact(fact AnswerAggregateFact) string {
	rows := observationRowSetMembersForAggregateFact(fact)
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	for i, member := range rows {
		line := observationRowSetLine{
			Index:  i,
			Member: strings.TrimSpace(member),
			Label:  strings.TrimSpace(fact.Label),
			Kind:   string(fact.Kind),
			Role:   string(NormalizeAnswerAggregateRole(fact.Role)),
		}
		line.SupportRef = observationRowSetSupportRefAt(fact, i, member)
		line.ModelNote = aggregateFactObservationModelNoteAt(fact, i)
		if line.Member == "" && line.SupportRef == "" && line.ModelNote == nil {
			continue
		}
		raw, err := json.Marshal(line)
		if err != nil {
			continue
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	return b.String()
}

func observationRowSetStructuredRowCount(fact AnswerAggregateFact) int {
	if AnswerAggregateFactCarriesCompleteMemberSet(fact) {
		return len(fact.Members)
	}
	if observationRowSetCarriesCompleteExcludedSet(fact) {
		return len(fact.Excluded)
	}
	return 0
}

func observationRowSetMembersForAggregateFact(fact AnswerAggregateFact) []string {
	if observationRowSetCarriesCompleteExcludedSet(fact) {
		return cloneStringSlice(fact.Excluded)
	}
	if AnswerAggregateFactCarriesCompleteMemberSet(fact) {
		return cloneStringSlice(fact.Members)
	}
	return nil
}

func observationRowSetCarriesCompleteExcludedSet(fact AnswerAggregateFact) bool {
	if fact.Kind != AnswerAggregateExcluded || len(fact.Excluded) == 0 {
		return false
	}
	want, ok, err := parseAggregateCountValue(fact)
	return err == nil && ok && want == len(fact.Excluded)
}

func observationRowSetSupportRefAt(fact AnswerAggregateFact, idx int, member string) string {
	if idx < 0 || len(fact.SupportRefs) == 0 {
		return ""
	}
	rowCount := observationRowSetStructuredRowCount(fact)
	if len(fact.SupportRefs) == rowCount && idx < len(fact.SupportRefs) {
		return strings.TrimSpace(fact.SupportRefs[idx])
	}
	memberKey := AnswerAggregateMemberSurfaceKey(member)
	if memberKey == "" {
		return ""
	}
	for _, ref := range fact.SupportRefs {
		label, _, ok := strings.Cut(ref, ":")
		if !ok {
			continue
		}
		if AnswerAggregateMemberSurfaceKey(label) == memberKey {
			return strings.TrimSpace(ref)
		}
	}
	return ""
}

const (
	sourceInventoryObservationLedgerMemberLimit     = 128
	sourceInventoryObservationLedgerAttributeLimit  = 128
	sourceInventoryObservationSetSupportRefMaxItems = 32
)

func compileSourceInventoryObservationObservations(observation SourceInventoryObservation, rowSetWriter ObservationRowSetWriter, add func(ObservationRecord)) {
	if !observation.IsActive() {
		return
	}
	for setIdx, set := range observation.Sets {
		if len(set.Members) == 0 {
			continue
		}
		count := len(set.Members)
		memberLimit := minInt(count, sourceInventoryObservationLedgerMemberLimit)
		attrRemaining := sourceInventoryObservationLedgerAttributeLimit
		richNotes := sourceInventoryObservationLedgerProjectionNotes(count, memberLimit, set)
		sourceRef := ObservationSourceRef{
			Kind:      ObservationSourceCurrentSource,
			Path:      firstNonEmptyString(firstSourceInventoryObservationScope(observation), firstSourceInventoryObservationMemberPath(set.Members)),
			RowSetRef: observationRowSetRefForSourceInventoryObservation(rowSetWriter, setIdx, set),
		}
		add(ObservationRecord{
			ID:              fmt.Sprintf("source_inventory:set:%d", setIdx),
			Origin:          AnswerEvidenceOriginCurrentSource,
			Producer:        firstNonEmptyString(strings.Join(observation.Provenance, ","), "source_inventory_observation"),
			Role:            AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: ClaimGroundingRepairable,
			SourceRef:       sourceRef,
			EvidenceKind:    EvidenceDirect,
			AnchorKind:      AnchorTextReference,
			EvidenceScope:   ScopeFile,
			GroundingStatus: GroundingRecovered,
			ClaimKey:        "source_inventory:" + string(set.Role),
			Subject:         string(set.Role),
			Predicate:       "source_inventory_count",
			ResultCount:     &count,
			Summary:         fmt.Sprintf("source-inventory %s count=%d complete=%t", SourceInventoryAdvisoryRoleLabel(set.Role), count, set.Complete),
			RichNotes:       richNotes,
			SupportRefs:     sourceInventoryObservationSupportRefs(set.Members, sourceInventoryObservationSetSupportRefMaxItems),
			Scope:           strings.Join(observation.Scopes, ","),
			Confidence:      0.9,
		})
		for memberIdx, member := range set.Members[:memberLimit] {
			if strings.TrimSpace(member.Name) == "" {
				continue
			}
			record := sourceInventoryObservationMemberRecord(setIdx, memberIdx, member)
			add(record)
			for attrIdx, attr := range member.Attributes {
				if attrRemaining <= 0 {
					break
				}
				if strings.TrimSpace(attr.Name) == "" {
					continue
				}
				add(sourceInventoryObservationAttributeRecord(setIdx, memberIdx, attrIdx, member, attr))
				attrRemaining--
			}
		}
	}
}

func sourceInventoryObservationLedgerProjectionNotes(count, memberLimit int, set SourceInventoryObservationSet) []string {
	var notes []string
	if count > memberLimit {
		notes = append(notes, fmt.Sprintf("member_projection_truncated=%d/%d; use row_set_ref or a narrower source_inventory scope for the full set", memberLimit, count))
	}
	if sourceInventoryObservationAttributeCount(set.Members[:memberLimit]) > sourceInventoryObservationLedgerAttributeLimit {
		notes = append(notes, fmt.Sprintf("attribute_projection_truncated=%d; use a narrower source_inventory scope for row-local attributes", sourceInventoryObservationLedgerAttributeLimit))
	}
	return notes
}

func sourceInventoryObservationAttributeCount(members []SourceInventoryObservationMember) int {
	total := 0
	for _, member := range members {
		total += len(member.Attributes)
	}
	return total
}

func sourceInventoryObservationMemberRecord(setIdx, memberIdx int, member SourceInventoryObservationMember) ObservationRecord {
	scope := ScopeFile
	anchor := AnchorTextReference
	span := ObservationSpan{}
	if member.Line > 0 {
		scope = ScopeLine
		anchor = sourceInventoryObservationAnchorForRole(member.Role)
		span.LineStart = member.Line
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("source_inventory:%d:%d", setIdx, memberIdx),
		Origin:          AnswerEvidenceOriginCurrentSource,
		Producer:        "source_inventory_observation",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingRepairable,
		SourceRef: ObservationSourceRef{
			Kind: ObservationSourceCurrentSource,
			Path: strings.TrimSpace(member.File),
		},
		Span:            span,
		EvidenceKind:    EvidenceDirect,
		AnchorKind:      anchor,
		EvidenceScope:   scope,
		GroundingStatus: sourceInventoryObservationGrounding(member.CoverageState),
		ClaimKey:        firstNonEmptyString(member.Key, member.Name),
		Subject:         strings.TrimSpace(member.Name),
		Predicate:       "source_inventory_member",
		Summary:         strings.TrimSpace(member.Note),
		SupportRefs:     sourceInventoryObservationSingleSupportRef(member.SupportRef),
		SurfaceTerms:    cloneStringSlice(member.SurfaceTerms),
		Scope:           strings.TrimSpace(member.File),
		Confidence:      0.9,
	}
}

func sourceInventoryObservationAttributeRecord(setIdx, memberIdx, attrIdx int, member SourceInventoryObservationMember, attr SourceInventoryObservationAttribute) ObservationRecord {
	scope := ScopeFile
	anchor := AnchorTextReference
	span := ObservationSpan{}
	if attr.Line > 0 {
		scope = ScopeLine
		anchor = sourceInventoryObservationAnchorForRole(attr.Role)
		span.LineStart = attr.Line
	}
	notes := []string{}
	if strings.TrimSpace(attr.Ambiguity) != "" {
		notes = append(notes, "ambiguity="+strings.TrimSpace(attr.Ambiguity))
	}
	if strings.TrimSpace(attr.Reason) != "" {
		notes = append(notes, strings.TrimSpace(attr.Reason))
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("source_inventory:%d:%d:attr:%d", setIdx, memberIdx, attrIdx),
		Origin:          AnswerEvidenceOriginCurrentSource,
		Producer:        "source_inventory_observation",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingRepairable,
		SourceRef: ObservationSourceRef{
			Kind: ObservationSourceCurrentSource,
			Path: strings.TrimSpace(attr.File),
		},
		Span:            span,
		EvidenceKind:    EvidenceDirect,
		AnchorKind:      anchor,
		EvidenceScope:   scope,
		GroundingStatus: sourceInventoryObservationGrounding(attr.CoverageState),
		ClaimKey:        firstNonEmptyString(attr.Key, attr.Name),
		Subject:         strings.TrimSpace(member.Name),
		Predicate:       "source_inventory_attribute",
		Object:          strings.TrimSpace(attr.Name),
		Summary:         strings.TrimSpace(attr.Note),
		RichNotes:       notes,
		SupportRefs:     sourceInventoryObservationSingleSupportRef(attr.SupportRef),
		SurfaceTerms:    cloneStringSlice(attr.SurfaceTerms),
		Scope:           strings.TrimSpace(member.File),
		Confidence:      0.85,
	}
}

func sourceInventoryObservationSingleSupportRef(ref string) []string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	return []string{ref}
}

func sourceInventoryObservationGrounding(state SourceInventoryCoverageState) GroundingStatus {
	switch state {
	case SourceInventoryCoverageObserved, SourceInventoryCoverageAmbiguous:
		return GroundingRecovered
	default:
		return GroundingUngrounded
	}
}

func sourceInventoryObservationAnchorForRole(role AnswerCandidateRole) AnchorKind {
	switch role {
	case AnswerCandidateRoleFunction,
		AnswerCandidateRoleMethod,
		AnswerCandidateRoleType,
		AnswerCandidateRoleConstant,
		AnswerCandidateRoleVariable,
		AnswerCandidateRoleField,
		AnswerCandidateRolePackage,
		AnswerCandidateRoleConfigKey,
		AnswerCandidateRoleRoute,
		AnswerCandidateRoleImportPath,
		AnswerCandidateRoleLiteralValue:
		return AnchorDefinition
	default:
		return AnchorTextReference
	}
}

func firstSourceInventoryObservationScope(observation SourceInventoryObservation) string {
	for _, scope := range observation.Scopes {
		if strings.TrimSpace(scope) != "" {
			return strings.TrimSpace(scope)
		}
	}
	return ""
}

func firstSourceInventoryObservationMemberPath(members []SourceInventoryObservationMember) string {
	for _, member := range members {
		if strings.TrimSpace(member.File) != "" {
			return strings.TrimSpace(member.File)
		}
	}
	return ""
}

func sourceInventoryObservationSupportRefs(members []SourceInventoryObservationMember, limit int) []string {
	if limit <= 0 {
		return nil
	}
	out := make([]string, 0, minInt(len(members), limit))
	seen := make(map[string]bool, minInt(len(members), limit))
	for _, member := range members {
		if ref := strings.TrimSpace(member.SupportRef); ref != "" {
			if seen[ref] {
				continue
			}
			seen[ref] = true
			out = append(out, ref)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func observationRowSetRefForSourceInventoryObservation(writer ObservationRowSetWriter, setIndex int, set SourceInventoryObservationSet) string {
	if writer == nil || len(set.Members) < observationRowSetMinRows {
		return ""
	}
	content := observationRowSetJSONLForSourceInventoryObservation(set)
	if strings.TrimSpace(content) == "" {
		return ""
	}
	name := fmt.Sprintf("source-inventory-%03d-%s-row-set.jsonl", setIndex, set.Role)
	return strings.TrimSpace(writer(name, content))
}

func observationRowSetJSONLForSourceInventoryObservation(set SourceInventoryObservationSet) string {
	var b strings.Builder
	for i, member := range set.Members {
		line := observationRowSetLine{
			Index:        i,
			Member:       strings.TrimSpace(member.Name),
			SupportRef:   strings.TrimSpace(member.SupportRef),
			Note:         strings.Join(strings.Fields(strings.TrimSpace(member.Note)), " "),
			SurfaceTerms: cloneStringSlice(member.SurfaceTerms),
			Role:         string(set.Role),
		}
		if line.Member == "" && line.SupportRef == "" && line.Note == "" && len(line.SurfaceTerms) == 0 {
			continue
		}
		raw, err := json.Marshal(line)
		if err != nil {
			continue
		}
		b.Write(raw)
		b.WriteByte('\n')
	}
	return b.String()
}

// compileToolResultObservations compiles tool results into observation
// records. supplementFrom is the SUPP-CORE boundary index: results at
// index >= supplementFrom came from the system trace supplement lane and
// every record they mint is stamped SystemSupplement=true (structural
// provenance — the callback wrapper is the single stamping point for the
// typed, carrier, AND legacy summary-reparse lanes alike).
func compileToolResultObservations(results []ToolResult, supplementFrom int, repoRoot string, rowSetWriter ObservationRowSetWriter, add func(ObservationRecord)) {
	typedSeen := map[string]bool{}
	carrierSeen := map[string]bool{}
	baseAdd := add
	for i, result := range results {
		if !result.Success {
			continue
		}
		add := baseAdd
		if i >= supplementFrom {
			add = func(record ObservationRecord) {
				record.SystemSupplement = true
				baseAdd(record)
			}
		}
		// Producer-published typed rows win over the summary re-parse:
		// the re-parse only sees the capped/clipped prose preview, so a
		// result that carries typed rows or typed tool carriers compiles
		// those directly and the line-by-line fallback is skipped for
		// that result. Results without typed surfaces keep the historical
		// re-parse path until D1-F10g.113c removes it from answer-grade
		// consumers.
		typedCovered := compileProducerToolResultObservations(i, result, typedSeen, add)
		if result.frameWindowStatsOnly {
			continue // No fallback to the full bundle summary or other carriers.
		}
		carrierCovered := compileToolResultCarrierObservationsForRepo(i, result, repoRoot, rowSetWriter, carrierSeen, add)
		if typedCovered || carrierCovered {
			continue
		}
		banners := toolResultBanners(result.Summary)
		command := toolResultCommandLine(result.Summary)
		origins := toolResultEvidenceOrigins(result)
		if !typedCovered && strings.EqualFold(strings.TrimSpace(result.ToolName), "trace_query") {
			compileTraceQueryToolResultObservations(i, result, banners, func(record ObservationRecord) {
				add(legacySummaryToolObservationRecord(record))
			})
		}
		for _, origin := range origins {
			add(legacySummaryToolObservationRecord(ObservationRecord{
				ID:              fmt.Sprintf("tool:%d#%s", i, origin),
				Origin:          origin,
				Producer:        strings.TrimSpace(result.ToolName),
				Role:            AnswerAggregateRoleAuditLedger,
				GroundingPolicy: ClaimGroundingDisplayOnly,
				SourceRef:       sourceRefForToolResult(origin, result, i, banners, command),
				Span:            spanForToolResult(banners),
				ClaimKey:        toolResultClaimKey(result, banners),
				ResultCount:     toolResultResultCount(result.Summary, banners),
				Summary:         firstNonBannerLine(result.Summary),
				RawExcerpt:      clippedObservationExcerpt(result.Summary),
				RichNotes:       toolResultRichNotes(result.Summary),
				ObservedAt:      result.Timestamp.Format("2006-01-02T15:04:05Z07:00"),
			}))
		}
	}
}

// compileProducerToolResultObservations consumes typed observation rows that a
// tool attached to its own ToolResult (ToolResult.Observations). It reports
// whether the result carried any usable typed row so the caller can keep the
// summary re-parse path as a fallback for results without typed rows.
//
// Dedup is ID-level and precise: producer rows carry stable producer-assigned
// IDs (anchored on the stored payload reference), and a row whose exact ID was
// already compiled from an earlier copy of the same result is skipped. No
// similarity matching is performed.
//
// Rows declaring a current-source origin are rejected: tool-published rows
// describe tool-observed artifacts (runtime traces, VCS payloads, external
// resources) and must never enter the current-source citation lane — source
// evidence remains the only lane that may become repo citations.
func compileProducerToolResultObservations(index int, result ToolResult, seen map[string]bool, add func(ObservationRecord)) bool {
	if len(result.Observations) == 0 {
		return false
	}
	observedAt := result.Timestamp.Format("2006-01-02T15:04:05Z07:00")
	covered := false
	for j, record := range result.Observations {
		if result.frameWindowStatsOnly && !record.TraceBundleWindowStat {
			continue
		}
		if record.Origin == AnswerEvidenceOriginUnknown || !record.Origin.IsValid() {
			continue
		}
		if record.Origin == AnswerEvidenceOriginCurrentSource {
			continue
		}
		covered = true
		id := strings.TrimSpace(record.ID)
		if id == "" {
			id = fmt.Sprintf("tool:%d#%s:typed:%d", index, strings.TrimSpace(result.ToolName), j)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		record.ID = id
		if record.Producer == "" {
			record.Producer = strings.TrimSpace(result.ToolName)
		}
		if record.SourceRef.Kind == ObservationSourceUnknown {
			record.SourceRef.Kind = ObservationSourceKindForOrigin(record.Origin)
		}
		// CSP-RM F-5 (§29.21 review): kind-side twin of the origin guard
		// above. A producer row must not smuggle current-source proof through
		// an explicit Kind badge its own origin cannot mint (the authority
		// counts SourceRef.Kind as a second arm): a mismatched
		// current_source Kind is requalified to the origin's canonical kind,
		// row content lossless. Origins whose canonical kind IS
		// current_source (repo_negative_search — the satisfaction valve)
		// pass unchanged.
		if record.SourceRef.Kind == ObservationSourceCurrentSource &&
			ObservationSourceKindForOrigin(record.Origin) != ObservationSourceCurrentSource {
			record.SourceRef.Kind = ObservationSourceKindForOrigin(record.Origin)
		}
		if record.SourceRef.ToolCallID == "" {
			record.SourceRef.ToolCallID = fmt.Sprintf("%s[%d]", strings.TrimSpace(result.ToolName), index)
		}
		if record.SourceRef.RawRef == "" {
			record.SourceRef.RawRef = strings.TrimSpace(result.RawRef)
		}
		if record.SourceRef.PayloadRef == "" {
			record.SourceRef.PayloadRef = strings.TrimSpace(result.RawRef)
		}
		if record.ObservedAt == "" {
			record.ObservedAt = observedAt
		}
		add(record)
	}
	return covered
}

func compileToolResultCarrierObservations(index int, result ToolResult, rowSetWriter ObservationRowSetWriter, seen map[string]bool, add func(ObservationRecord)) bool {
	return compileToolResultCarrierObservationsForRepo(index, result, "", rowSetWriter, seen, add)
}

func compileToolResultCarrierObservationsForRepo(index int, result ToolResult, repoRoot string, rowSetWriter ObservationRowSetWriter, seen map[string]bool, add func(ObservationRecord)) bool {
	observedAt := result.Timestamp.Format("2006-01-02T15:04:05Z07:00")
	covered := false
	if result.CommandMeasurement != nil {
		covered = true
		if record, ok := observationRecordForCommandMeasurement(index, result, *result.CommandMeasurement, observedAt); ok {
			if !seen[record.ID] {
				seen[record.ID] = true
				add(record)
			}
		}
	}
	if result.VCSHistory != nil {
		covered = true
		if record, ok := observationRecordForVCSHistory(index, result, *result.VCSHistory, observedAt); ok {
			if !seen[record.ID] {
				seen[record.ID] = true
				add(record)
			}
		}
		for setIndex, changed := range result.VCSHistory.ChangedPathSets {
			if record, ok := observationRecordForVCSChangedPaths(index, setIndex, result, *result.VCSHistory, changed, observedAt); ok {
				if !seen[record.ID] {
					seen[record.ID] = true
					add(record)
				}
			}
		}
	}
	if result.PathDiscovery != nil {
		covered = true
		if record, ok := observationRecordForPathDiscovery(index, result, *result.PathDiscovery, observedAt); ok {
			if !seen[record.ID] {
				seen[record.ID] = true
				add(record)
			}
		}
	}
	if result.ReadCoverage != nil {
		covered = true
		if record, ok := observationRecordForReadCoverage(index, result, *result.ReadCoverage, repoRoot, observedAt); ok {
			if !seen[record.ID] {
				seen[record.ID] = true
				add(record)
			}
		}
	}
	if result.RuntimeArtifactRead != nil {
		covered = true
		if record, ok := observationRecordForRuntimeArtifactRead(index, result, *result.RuntimeArtifactRead, observedAt); ok {
			if !seen[record.ID] {
				seen[record.ID] = true
				add(record)
			}
		}
	}
	if result.SourceInventory != nil {
		covered = true
		compileToolResultSourceInventoryObservations(index, result, *result.SourceInventory, rowSetWriter, seen, add)
	}
	return covered
}

func observationRecordForRuntimeArtifactRead(index int, result ToolResult, read ToolRuntimeArtifactRead, observedAt string) (ObservationRecord, bool) {
	path := strings.TrimSpace(read.RequestedPath)
	if path == "" {
		return ObservationRecord{}, false
	}
	visiblePath := path
	rawRef := firstNonEmptyString(strings.TrimSpace(read.RawRef), strings.TrimSpace(result.RawRef))
	if read.TraceQueryBlob {
		// A trace_query blob path is a private paging implementation detail.
		// Its typed presence/range may prove that runtime bytes were observed,
		// but neither its session path nor blob ref belongs in model-facing
		// answer context.
		visiblePath = ""
		rawRef = ""
	}
	lineStart := read.LineStart
	lineEnd := read.LineEnd
	if lineStart < 0 {
		lineStart = 0
	}
	if lineEnd < lineStart {
		lineEnd = lineStart
	}
	scope := ScopeLineRange
	if read.TotalLines > 0 && lineStart == 1 && lineEnd >= read.TotalLines {
		scope = ScopeFile
	} else if lineStart > 0 && lineStart == lineEnd {
		scope = ScopeLine
	}
	count := lineEnd - lineStart + 1
	if lineStart == 0 || count < 0 {
		count = 0
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#runtime_artifact_read", index),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        strings.TrimSpace(result.ToolName),
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingDisplayOnly,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		ClaimAuthority:  ObservationClaimAuthorityDirectObservation,
		SourceRef: ObservationSourceRef{
			Kind:         ObservationSourceRuntimeArtifact,
			Path:         visiblePath,
			RawRef:       rawRef,
			ArtifactKind: strings.TrimSpace(read.Kind),
		},
		Span: ObservationSpan{
			LineStart: lineStart,
			LineEnd:   lineEnd,
		},
		EvidenceKind:    EvidenceDirect,
		EvidenceScope:   scope,
		GroundingStatus: GroundingGrounded,
		ClaimKey:        firstNonEmptyString(visiblePath, "runtime_artifact_page"),
		ResultCount:     &count,
		Summary:         "read_file observed runtime artifact bytes",
		ObservedAt:      observedAt,
		Confidence:      1,
	}, true
}

func observationRecordForCommandMeasurement(index int, result ToolResult, measurement ToolCommandMeasurement, observedAt string) (ObservationRecord, bool) {
	if strings.TrimSpace(measurement.Kind) == "" {
		return ObservationRecord{}, false
	}
	origin := measurement.Origin
	if origin == AnswerEvidenceOriginUnknown || !origin.IsValid() {
		origin = AnswerEvidenceOriginCommandMeasurement
	}
	role := AnswerAggregateRoleSupportingCoverage
	count := measurement.Value
	summaryParts := []string{"command_measurement kind=" + strings.TrimSpace(measurement.Kind)}
	if measurement.ProofSource != "" {
		summaryParts = append(summaryParts, "proof_source="+strings.TrimSpace(measurement.ProofSource))
	}
	if measurement.History {
		summaryParts = append(summaryParts, "history=true")
	}
	record := ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#command_measurement", index),
		Origin:          origin,
		Producer:        strings.TrimSpace(result.ToolName),
		Role:            role,
		GroundingPolicy: AnswerClaimBindingGroundingPolicy(origin, role),
		SourceRef: ObservationSourceRef{
			Kind:       ObservationSourceCommand,
			Command:    strings.TrimSpace(measurement.Command),
			ToolCallID: fmt.Sprintf("%s[%d]", strings.TrimSpace(result.ToolName), index),
			RawRef:     strings.TrimSpace(result.RawRef),
			PayloadRef: strings.TrimSpace(result.RawRef),
		},
		ClaimKey:    firstNonEmptyString(strings.TrimSpace(measurement.Command), strings.TrimSpace(measurement.ProofSource), strings.TrimSpace(measurement.Kind), strings.TrimSpace(result.ToolName)),
		Subject:     firstNonEmptyString(strings.TrimSpace(measurement.Command), strings.TrimSpace(result.ToolName)),
		Predicate:   strings.TrimSpace(measurement.Kind),
		Value:       strconv.Itoa(measurement.Value),
		Unit:        strings.TrimSpace(measurement.Kind),
		ResultCount: &count,
		Summary:     strings.Join(summaryParts, " "),
		ObservedAt:  observedAt,
	}
	return record, true
}

func observationRecordForVCSHistory(index int, result ToolResult, history ToolVCSHistory, observedAt string) (ObservationRecord, bool) {
	if strings.TrimSpace(history.Kind) == "" && len(history.Commits) == 0 && strings.TrimSpace(history.Ref) == "" && strings.TrimSpace(history.Pathspec) == "" {
		return ObservationRecord{}, false
	}
	role := AnswerAggregateRoleSupportingCoverage
	count := len(history.Commits)
	ref := strings.TrimSpace(history.Ref)
	pathspec := strings.TrimSpace(history.Pathspec)
	record := ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#%s", index, AnswerEvidenceOriginVCSMetadata),
		Origin:          AnswerEvidenceOriginVCSMetadata,
		Producer:        strings.TrimSpace(result.ToolName),
		Role:            role,
		GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginVCSMetadata, role),
		SourceRef: ObservationSourceRef{
			Kind:       ObservationSourceVCSMetadata,
			Range:      typedVCSHistoryRange(history),
			Pathspec:   pathspec,
			ToolCallID: fmt.Sprintf("%s[%d]", strings.TrimSpace(result.ToolName), index),
			RawRef:     strings.TrimSpace(result.RawRef),
			PayloadRef: strings.TrimSpace(result.RawRef),
		},
		ClaimKey:     firstNonEmptyString(pathspec, ref, strings.TrimSpace(history.Kind), strings.TrimSpace(result.ToolName)),
		Subject:      firstNonEmptyString(pathspec, ref, strings.TrimSpace(result.ToolName)),
		Predicate:    firstNonEmptyString(strings.TrimSpace(history.Kind), ToolVCSHistoryKindGitLog),
		ResultCount:  &count,
		Summary:      typedVCSHistorySummary(history),
		SurfaceTerms: compactVCSHistorySurfaceTerms(history.Commits, 4),
		RichNotes:    typedVCSHistoryQueryNotes(history),
		ObservedAt:   observedAt,
	}
	if len(history.Commits) > 0 {
		record.Value = strings.TrimSpace(history.Commits[0])
	}
	return record, true
}

func observationRecordForVCSChangedPaths(index, setIndex int, result ToolResult, history ToolVCSHistory, changed ToolVCSChangedPathSet, observedAt string) (ObservationRecord, bool) {
	commit := strings.TrimSpace(changed.Commit)
	if commit == "" && len(changed.Paths) == 0 && strings.TrimSpace(changed.UnavailableReason) == "" {
		return ObservationRecord{}, false
	}
	emitted := len(changed.Paths)
	total := changed.Total
	totalKnown := strings.TrimSpace(changed.UnavailableReason) == ""
	if totalKnown && total < emitted {
		total = emitted
	}
	reason := "complete"
	if !totalKnown {
		reason = "unavailable"
	} else if !changed.Complete || emitted < total {
		reason = "path_cap"
	}
	boundary := &ToolEnumerationBoundary{
		Scope:      commit,
		Dimension:  "vcs_changed_paths",
		Emitted:    emitted,
		Total:      total,
		TotalKnown: totalKnown,
		Reason:     reason,
	}
	summary := fmt.Sprintf("vcs_changed_paths commit=%s emitted=%d", commit, emitted)
	if totalKnown {
		summary += fmt.Sprintf(" total=%d complete=%t", total, changed.Complete && emitted == total)
	} else {
		summary += " total=unknown complete=false"
	}
	var notes []string
	if unavailable := strings.TrimSpace(changed.UnavailableReason); unavailable != "" {
		notes = append(notes, "unavailable_reason="+unavailable)
	}
	var resultCount *int
	if totalKnown {
		value := total
		resultCount = &value
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#%s:changed_paths:%d", index, AnswerEvidenceOriginVCSDiff, setIndex),
		Origin:          AnswerEvidenceOriginVCSDiff,
		Producer:        strings.TrimSpace(result.ToolName),
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginVCSDiff, AnswerAggregateRoleSupportingCoverage),
		SourceRef: ObservationSourceRef{
			Kind:       ObservationSourceVCSDiff,
			Commit:     commit,
			Range:      typedVCSHistoryRange(history),
			Pathspec:   strings.TrimSpace(history.Pathspec),
			ToolCallID: fmt.Sprintf("%s[%d]", strings.TrimSpace(result.ToolName), index),
			RawRef:     strings.TrimSpace(result.RawRef),
			PayloadRef: strings.TrimSpace(result.RawRef),
		},
		ClaimKey:     "vcs_changed_paths:" + commit,
		Subject:      commit,
		Predicate:    "changed_paths",
		ResultCount:  resultCount,
		Enumeration:  boundary,
		Summary:      summary,
		RichNotes:    notes,
		SurfaceTerms: append([]string(nil), changed.Paths...),
		ObservedAt:   observedAt,
	}, true
}

func observationRecordForPathDiscovery(index int, result ToolResult, discovery ToolPathDiscovery, observedAt string) (ObservationRecord, bool) {
	kind := strings.TrimSpace(discovery.Kind)
	if kind == "" {
		return ObservationRecord{}, false
	}
	origin := AnswerEvidenceOriginCurrentSource
	if discovery.NoMatches {
		origin = AnswerEvidenceOriginRepoNegativeSearch
	}
	switch discovery.InputOrigin {
	case AnswerEvidenceOriginUnknown, AnswerEvidenceOriginCurrentSource:
		// Existing repository/directory discovery remains byte-compatible.
	case AnswerEvidenceOriginRuntimeArtifact:
		// Zero matches in a result page/log are not a negative repo search.
		// Nor does a search prove a contiguous page read or native facts.
		origin = AnswerEvidenceOriginRuntimeArtifact
	default:
		return ObservationRecord{}, false
	}
	role := AnswerAggregateRoleSupportingCoverage
	policy := AnswerClaimBindingGroundingPolicy(origin, role)
	if origin == AnswerEvidenceOriginRuntimeArtifact {
		policy = ClaimGroundingDisplayOnly
	}
	count := discovery.ResultCount
	record := ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#path_discovery", index),
		Origin:          origin,
		Producer:        strings.TrimSpace(result.ToolName),
		Role:            role,
		GroundingPolicy: policy,
		SourceRef: ObservationSourceRef{
			Kind:       ObservationSourceKindForOrigin(origin),
			Path:       strings.TrimSpace(discovery.Path),
			ToolCallID: fmt.Sprintf("%s[%d]", strings.TrimSpace(result.ToolName), index),
			RawRef:     strings.TrimSpace(result.RawRef),
			PayloadRef: strings.TrimSpace(result.RawRef),
		},
		EvidenceKind:  pathDiscoveryEvidenceKind(discovery),
		EvidenceScope: ScopeCrossfile,
		ClaimKey:      pathDiscoveryClaimKey(discovery),
		Subject:       firstNonEmptyString(strings.TrimSpace(discovery.Path), strings.TrimSpace(discovery.Include), strings.TrimSpace(discovery.FileType), kind),
		Predicate:     "path_discovery",
		Object:        kind,
		Negative:      discovery.NoMatches,
		ResultCount:   &count,
		Summary:       pathDiscoveryObservationSummary(discovery),
		RichNotes:     pathDiscoveryObservationNotes(discovery),
		SurfaceTerms:  compactObservationStringTerms(discovery.CandidateFiles, 8),
		Scope:         strings.TrimSpace(discovery.Path),
		Confidence:    0.75,
		ObservedAt:    observedAt,
	}
	return record, true
}

func observationRecordForReadCoverage(index int, result ToolResult, coverage ToolReadCoverage, repoRoot, observedAt string) (ObservationRecord, bool) {
	path := strings.TrimSpace(coverage.Path)
	if path == "" {
		return ObservationRecord{}, false
	}
	lineStart := coverage.LineStart
	lineEnd := coverage.LineEnd
	lineCount := lineEnd - lineStart + 1
	evidenceScope := ScopeLineRange
	if ReadFileHasKnownEmptyLines(result, repoRoot) {
		// A complete empty-file receipt proves file coverage, not a line 1.
		lineCount = 0
		evidenceScope = ScopeFile
	} else if lineStart <= 0 || lineEnd < lineStart {
		// Readable bytes and an addressable raw artifact do not prove that any
		// source line reached the caller's visible preview.
		return ObservationRecord{}, false
	}
	rawRef := firstNonEmptyString(coverage.RawRef, result.RawRef)
	role := AnswerAggregateRoleSupportingCoverage
	record := ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#read_coverage", index),
		Origin:          AnswerEvidenceOriginCurrentSource,
		Producer:        strings.TrimSpace(result.ToolName),
		Role:            role,
		GroundingPolicy: ClaimGroundingRepairable,
		SourceRef: ObservationSourceRef{
			Kind:       ObservationSourceCurrentSource,
			Path:       path,
			ToolCallID: fmt.Sprintf("%s[%d]", strings.TrimSpace(result.ToolName), index),
			RawRef:     strings.TrimSpace(rawRef),
			PayloadRef: strings.TrimSpace(rawRef),
		},
		Span: ObservationSpan{
			LineStart: lineStart,
			LineEnd:   lineEnd,
		},
		EvidenceKind:    EvidenceDirect,
		AnchorKind:      AnchorTextReference,
		EvidenceScope:   evidenceScope,
		GroundingStatus: GroundingRecovered,
		ClaimKey:        "read_coverage:" + path,
		Subject:         path,
		Predicate:       "read_file_coverage",
		Value:           fmt.Sprintf("%d-%d", lineStart, lineEnd),
		Unit:            "lines",
		ResultCount:     &lineCount,
		Summary:         readCoverageObservationSummary(coverage),
		Scope:           path,
		Confidence:      0.75,
		ObservedAt:      observedAt,
	}
	return record, true
}

func compileToolResultSourceInventoryObservations(index int, result ToolResult, observation SourceInventoryObservation, rowSetWriter ObservationRowSetWriter, seen map[string]bool, add func(ObservationRecord)) {
	if !observation.IsActive() {
		return
	}
	var rows []ObservationRecord
	compileSourceInventoryObservationObservations(observation, rowSetWriter, func(record ObservationRecord) {
		rows = append(rows, record)
	})
	for _, record := range rows {
		record.ID = fmt.Sprintf("tool:%d#%s", index, strings.TrimSpace(record.ID))
		if record.Producer == "" || record.Producer == "source_inventory_observation" {
			record.Producer = strings.TrimSpace(result.ToolName)
		}
		if record.SourceRef.ToolCallID == "" {
			record.SourceRef.ToolCallID = fmt.Sprintf("%s[%d]", strings.TrimSpace(result.ToolName), index)
		}
		if record.SourceRef.RawRef == "" {
			record.SourceRef.RawRef = strings.TrimSpace(result.RawRef)
		}
		if record.SourceRef.PayloadRef == "" {
			record.SourceRef.PayloadRef = strings.TrimSpace(result.RawRef)
		}
		if !seen[record.ID] {
			seen[record.ID] = true
			add(record)
		}
	}
}

func typedVCSHistoryRange(history ToolVCSHistory) string {
	ref := strings.TrimSpace(history.Ref)
	count := len(history.Commits)
	switch {
	case ref != "" && count > 0:
		return fmt.Sprintf("ref=%s count=%d", ref, count)
	case ref != "":
		return "ref=" + ref
	case count > 0:
		return fmt.Sprintf("count=%d", count)
	default:
		return ""
	}
}

func pathDiscoveryEvidenceKind(discovery ToolPathDiscovery) EvidenceKind {
	if discovery.NoMatches {
		return EvidenceAbsent
	}
	return EvidenceDirect
}

func pathDiscoveryClaimKey(discovery ToolPathDiscovery) string {
	parts := []string{"path_discovery", strings.TrimSpace(discovery.Kind)}
	for _, part := range []string{discovery.Path, discovery.Include, discovery.FileType} {
		if strings.TrimSpace(part) != "" {
			parts = append(parts, strings.TrimSpace(part))
		}
	}
	return strings.Join(parts, ":")
}

func pathDiscoveryObservationSummary(discovery ToolPathDiscovery) string {
	parts := []string{
		"path-discovery",
		"kind=" + strings.TrimSpace(discovery.Kind),
		fmt.Sprintf("count=%d", discovery.ResultCount),
	}
	if discovery.NoMatches {
		parts = append(parts, "no_matches=true")
	}
	if mode := strings.TrimSpace(discovery.MatchMode); mode != "" {
		parts = append(parts, "match_mode="+mode)
	}
	if discovery.LiteralRegexSyntaxHint {
		parts = append(parts, "literal_regex_syntax_hint=true")
	}
	if discovery.CandidateFilesTruncated {
		parts = append(parts, "candidate_files_truncated=true")
	}
	return strings.Join(parts, " ")
}

func pathDiscoveryObservationNotes(discovery ToolPathDiscovery) []string {
	var notes []string
	if discovery.Recursive {
		notes = append(notes, "recursive=true")
	}
	if discovery.FilesOnly {
		notes = append(notes, "files_only=true")
	}
	if discovery.IncludeAuxiliary {
		notes = append(notes, "include_auxiliary=true")
	}
	if mode := strings.TrimSpace(discovery.MatchMode); mode != "" {
		notes = append(notes, "match_mode="+mode)
	}
	if discovery.LiteralRegexSyntaxHint {
		notes = append(notes, "literal_regex_syntax_hint=true; exact-literal zero-match is not a regex-alternative absence proof")
	}
	if include := strings.TrimSpace(discovery.Include); include != "" {
		notes = append(notes, "include="+include)
	}
	if fileType := strings.TrimSpace(discovery.FileType); fileType != "" {
		notes = append(notes, "file_type="+fileType)
	}
	if discovery.CandidateFilesTruncated {
		notes = append(notes, "candidate_files_truncated=true; narrow path/include/type before using this as inventory guidance")
	}
	return notes
}

func readCoverageObservationSummary(coverage ToolReadCoverage) string {
	parts := []string{
		"read_file coverage",
		"path=" + strings.TrimSpace(coverage.Path),
		fmt.Sprintf("lines=%d-%d", coverage.LineStart, coverage.LineEnd),
	}
	if coverage.TotalLines > 0 {
		parts = append(parts, fmt.Sprintf("total_lines=%d", coverage.TotalLines))
	}
	return strings.Join(parts, " ")
}

func typedVCSHistorySummary(history ToolVCSHistory) string {
	var parts []string
	kind := firstNonEmptyString(strings.TrimSpace(history.Kind), ToolVCSHistoryKindGitLog)
	parts = append(parts, "vcs_history kind="+kind)
	if ref := strings.TrimSpace(history.Ref); ref != "" {
		parts = append(parts, "ref="+ref)
	}
	parts = append(parts, fmt.Sprintf("commits=%d", len(history.Commits)))
	if pathspec := strings.TrimSpace(history.Pathspec); pathspec != "" {
		parts = append(parts, "pathspec="+pathspec)
	}
	if order := strings.TrimSpace(history.QueryOrder); order != "" {
		parts = append(parts, "query_order="+order)
	}
	if history.QueryLimit > 0 {
		parts = append(parts, fmt.Sprintf("query_limit=%d", history.QueryLimit))
	}
	if len(history.ChangedPathSets) > 0 || history.ChangedPathCommitsOmitted > 0 {
		parts = append(parts, fmt.Sprintf("changed_path_sets=%d", len(history.ChangedPathSets)))
		parts = append(parts, fmt.Sprintf("changed_path_commits_omitted=%d", history.ChangedPathCommitsOmitted))
	}
	return strings.Join(parts, " ")
}

func typedVCSHistoryQueryNotes(history ToolVCSHistory) []string {
	var notes []string
	if order := strings.TrimSpace(history.QueryOrder); order != "" {
		notes = append(notes, "query_order="+order)
	}
	if history.QueryLimit > 0 {
		notes = append(notes, fmt.Sprintf("query_limit=%d", history.QueryLimit))
	}
	if history.MergesOnly {
		notes = append(notes, "merges_only=true")
	}
	if history.NoMerges {
		notes = append(notes, "no_merges=true")
	}
	if history.FirstParent {
		notes = append(notes, "first_parent=true")
	}
	return notes
}

func compactVCSHistorySurfaceTerms(commits []string, max int) []string {
	return compactObservationStringTerms(commits, max)
}

func compactObservationStringTerms(values []string, max int) []string {
	if max <= 0 || len(values) == 0 {
		return nil
	}
	out := make([]string, 0, min(len(values), max))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		out = append(out, value)
		if len(out) >= max {
			break
		}
	}
	return out
}

func legacySummaryToolObservationRecord(record ObservationRecord) ObservationRecord {
	record.Role = AnswerAggregateRoleAuditLedger
	record.GroundingPolicy = ClaimGroundingDisplayOnly
	if record.Confidence <= 0 || record.Confidence > 0.2 {
		record.Confidence = 0.2
	}
	record.RichNotes = appendUniqueObservationString(record.RichNotes, TraceNoteMarkerLegacySummaryFallback)
	return record
}

func compileTraceQueryToolResultObservations(index int, result ToolResult, banners []map[string]string, add func(ObservationRecord)) {
	ref := sourceRefForToolResult(AnswerEvidenceOriginRuntimeArtifact, result, index, banners, "")
	observedAt := result.Timestamp.Format("2006-01-02T15:04:05Z07:00")
	rootCauseOrdinal := 0
	rootEvidenceOrdinal := 0
	causalImpactOrdinal := 0
	causalAggregateOrdinal := 0
	wakeupPathOrdinal := 0
	blockingOrdinal := 0
	stateChurnOrdinal := 0
	stateDrilldownOrdinal := 0
	threadCPULoadOrdinal := 0
	cpuConstraintOrdinal := 0
	runnableContextOrdinal := 0
	processCPULoadOrdinal := 0
	fileIOOrdinal := 0
	pageCacheOrdinal := 0
	storageLatencyOrdinal := 0
	ioPressureOrdinal := 0
	runtimeResourceOrdinals := map[string]int{}
	pluginEventOrdinal := 0
	lines := strings.Split(result.Summary, "\n")
	for lineIdx := 0; lineIdx < len(lines); lineIdx++ {
		rawLine := lines[lineIdx]
		line := strings.TrimSpace(rawLine)
		switch {
		case strings.HasPrefix(line, "- rank="):
			rootCauseOrdinal++
			if record, ok := traceQueryRootCauseRankRecord(index, rootCauseOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- root_evidence="):
			rootEvidenceOrdinal++
			if record, ok := traceQueryRootEvidenceRecord(index, rootEvidenceOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- causal_impact "):
			causalImpactOrdinal++
			if record, ok := traceQueryCausalImpactRecord(index, causalImpactOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- aggregated_impact "):
			causalAggregateOrdinal++
			if record, ok := traceQueryCausalAggregateRecord(index, causalAggregateOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- wakeup_chain path="):
			wakeupPathOrdinal++
			if record, ok := traceQueryWakeupPathRecord(index, wakeupPathOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- blocking "):
			blockingOrdinal++
			if record, ok := traceQueryBlockingRecord(index, blockingOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- state_churn "):
			stateChurnOrdinal++
			if record, ok := traceQueryStateChurnRecord(index, stateChurnOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- state_drilldown "):
			stateDrilldownOrdinal++
			if record, ok := traceQueryStateDrilldownRecord(index, stateDrilldownOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- thread_cpu_load "):
			threadCPULoadOrdinal++
			if record, ok := traceQueryThreadCPULoadRecord(index, threadCPULoadOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- cpu_constraint "):
			cpuConstraintOrdinal++
			if record, ok := traceQueryCPUConstraintRecord(index, cpuConstraintOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- runnable_context "):
			runnableContextOrdinal++
			if record, ok := traceQueryRunnableContextRecord(index, runnableContextOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- process_cpu_load "):
			processCPULoadOrdinal++
			if record, ok := traceQueryProcessCPULoadRecord(index, processCPULoadOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- file_io "):
			fileIOOrdinal++
			if record, ok := traceQueryFileIORecord(index, fileIOOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- page_cache "):
			pageCacheOrdinal++
			if record, ok := traceQueryPageCacheRecord(index, pageCacheOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- storage_latency "):
			storageLatencyOrdinal++
			if record, ok := traceQueryStorageLatencyRecord(index, storageLatencyOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- io_pressure "):
			ioPressureOrdinal++
			if record, ok := traceQueryIOPressureRecord(index, ioPressureOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		case traceQueryRuntimeResourceLabel(line) != "":
			label := traceQueryRuntimeResourceLabel(line)
			runtimeResourceOrdinals[label]++
			continuation := traceQueryIndentedContinuation(lines, lineIdx+1, "callstack=")
			if record, ok := traceQueryRuntimeResourceRecord(index, runtimeResourceOrdinals[label], label, line, continuation, ref, observedAt); ok {
				add(record)
			}
		case strings.HasPrefix(line, "- plugin_event "):
			pluginEventOrdinal++
			if record, ok := traceQueryPluginEventRecord(index, pluginEventOrdinal, line, ref, observedAt); ok {
				add(record)
			}
		}
	}
}

func traceQueryWakeupPathRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	path := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "- wakeup_chain path="))
	if path == "" {
		return ObservationRecord{}, false
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:wakeup_chain:path:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceObservedDirectCause,
		SourceRef:       ref,
		ClaimKey:        "wakeup_chain:path",
		Predicate:       "wakeup_chain",
		Object:          path,
		Summary:         "wakeup_chain path=" + path,
		RichNotes:       []string{"path=" + path},
		ObservedAt:      observedAt,
		Confidence:      0.82,
	}, true
}

func traceQueryRootCauseRankRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- ")
	rank := traceQueryFieldInt(fields, "rank")
	tier := strings.TrimSpace(fields["tier"])
	typ := strings.TrimSpace(fields["type"])
	thread := strings.TrimSpace(fields["thread"])
	impact := traceQueryFieldMS(fields, "impact")
	cumulativeImpact := traceQueryFieldMS(fields, "cumulative_impact")
	effectiveImpact := traceQueryFieldMS(fields, "effective_impact")
	targetImpact := traceQueryFieldMS(fields, "target_impact")
	projectedImpact := traceQueryFieldMS(fields, "projected_impact")
	actualImpact := traceQueryFieldMS(fields, "actual_impact")
	actualTotal := traceQueryFieldMS(fields, "actual_total")
	score := traceQueryFieldFloat(fields, "score")
	conf := traceQueryFieldFloat(fields, "confidence")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if rank <= 0 && tier == "" {
		// 复核 P2-3 (2026-07-09): positional backfill for identity-less legacy
		// lines only — the gate mirrors the typed-observation lane
		// (internal/tool/trace_query.go). A tier-carrying rank=0 line is the
		// engine's deliberate G9 no-board-seat signal (target_self_state /
		// data_gap rows); the unconditional backfill let this text re-parse
		// lane resurrect Rank>0 and re-badge the row on the projection face —
		// the fourth face breaking 三面同源 (reachable only on degraded
		// results without typed Observations).
		rank = ordinal
	}
	if tier == "" {
		tier = rootCauseTierName(rank)
	}
	if typ == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if impact > 0 {
		value = fmt.Sprintf("%.3f", impact)
	}
	notes := traceQuerySelectedRichNotes(fields, []string{TraceNoteKeyOccurrenceWindows})
	notes = append(notes, traceQueryPriorityRichNotes(rank, tier, typ, fields["source"], fields["causality"], traceQueryFieldInt(fields, "chain_depth"), score, impact, cumulativeImpact, effectiveImpact, targetImpact)...)
	if projectedImpact > 0 {
		notes = append(notes, fmt.Sprintf("projected_impact_ms=%.3f", projectedImpact))
	}
	if projectedTotal := traceQueryFieldMS(fields, "projected_total"); projectedTotal > 0 {
		notes = append(notes, fmt.Sprintf("projected_total_ms=%.3f", projectedTotal))
	}
	if actualImpact > 0 {
		notes = append(notes, fmt.Sprintf("actual_impact_ms=%.3f", actualImpact))
	}
	if actualTotal > 0 {
		notes = append(notes, fmt.Sprintf("actual_total_ms=%.3f", actualTotal))
	}
	notes = append(notes, traceQuerySelectedRichNotes(fields, []string{TraceNoteKeyActualWindow, TraceNoteKeyChainRelevance, TraceNoteKeyDominantState, TraceNoteKeyRunning, TraceNoteKeyRunnable, TraceNoteKeySleep, TraceNoteKeyDState, TraceNoteKeyIOWait, TraceNoteKeyPriorityRelationCaliber, TraceNoteKeyPriorityRelationProvenLowerMS, TraceNoteKeyPriorityRelationUnknownOrNonLowerMS})...)
	role := AnswerAggregateRolePrincipalAnswer
	provenance := ObservationProvenanceObservedDirectCause
	claimKey := firstNonEmptyString("root_cause_"+tier, typ)
	predicate := "root_cause_" + tier
	if traceQueryRootCauseFieldsAreBackground(fields) {
		role = AnswerAggregateRoleSupportingCoverage
		provenance = ObservationProvenanceArtifactSpan
		claimKey = "root_cause_background"
		predicate = "root_cause_background"
	} else if tier == "data_gap" || tier == "context_only" || tier == "caliber_side" {
		// EVAL-B10-Z1 degraded/text mirror: no-seat data/coverage rows must
		// never regain direct-cause authority merely because the typed payload
		// was unavailable and the summary fallback parser ran.
		role = AnswerAggregateRoleSupportingCoverage
		provenance = ObservationProvenanceArtifactSpan
	}
	// 复核 P3-1 mirror: the summary fallback of a no-seat (rank<=0) row states
	// so instead of fabricating a "#0" ordinal.
	position := fmt.Sprintf("%s cause #%d", tier, rank)
	if rank <= 0 {
		position = fmt.Sprintf("%s row (no rank seat)", tier)
	}
	return ObservationRecord{
		// P2-3: the record identity keys on the POSITION (ordinal), not the
		// parsed rank — rank=0 no-seat rows would collide on a rank-keyed ID.
		// Legacy texts list rows in rank order (rank == ordinal), so the ID is
		// byte-identical wherever the old form was well-defined.
		ID:              fmt.Sprintf("tool:%d#trace_query:root_cause_rank:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            role,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  provenance,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        claimKey,
		Subject:         thread,
		Predicate:       predicate,
		Object:          typ,
		Value:           value,
		// Legacy text re-parse lane note (终判⑧ §29.96.2): a composite-score
		// row's banner slots wear the caliber word ("X(composite score, not
		// wall clock)"), so traceQueryFieldMS above parses no impact and this
		// record publishes NO value — the ms unit can never mis-label a
		// composite score on this lane. The typed lane
		// (internal/tool/trace_query.go) is where the caliber token mints.
		Unit:        "ms",
		Summary:     firstNonEmptyString(summary, position+" ("+typ+")"),
		RichNotes:   notes,
		SupportRefs: traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:  observedAt,
		Confidence:  conf,
	}, true
}

func traceQueryRootCauseFieldsAreBackground(fields map[string]string) bool {
	return strings.TrimSpace(fields["causality"]) == "background" ||
		strings.TrimSpace(fields["chain_relevance"]) == "background"
}

func traceQueryCausalImpactRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- causal_impact ")
	thread := strings.TrimSpace(fields["thread"])
	dominant := strings.TrimSpace(fields["dominant_state"])
	impact := traceQueryFieldMS(fields, "impact")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if thread == "" && dominant == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if impact > 0 {
		value = fmt.Sprintf("%.3f", impact)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:wakeup_causal_impact:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceObservedDirectCause,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "wakeup_causal_impact:" + firstNonEmptyString(thread, dominant),
		Subject:         thread,
		Predicate:       "wakeup_causal_impact",
		Object:          dominant,
		Value:           value,
		Unit:            "ms",
		Summary:         summary,
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{TraceNoteKeyDepth, TraceNoteKeyCausality, TraceNoteKeyDominantState, TraceNoteKeyImpact, "projected_impact", TraceNoteKeyTotal, "projected_total", TraceNoteKeyActualImpact, TraceNoteKeyActualTotal, TraceNoteKeyActualWindow, "target_impact", TraceNoteKeyFragments, TraceNoteKeySwitches, TraceNoteKeyMaxSegment, TraceNoteKeyP95Segment, TraceNoteKeyRunning, TraceNoteKeyRunnable, TraceNoteKeySleep, TraceNoteKeyDState, TraceNoteKeyIOWait, TraceNoteKeyActualRunning, TraceNoteKeyActualRunnable, TraceNoteKeyActualSleep, TraceNoteKeyActualDState, TraceNoteKeyActualIOWait, "prio", TraceNoteKeyPrioritySource, "target_prio", TraceNoteKeyTargetPrioritySource, TraceNoteKeyPriorityRelation, TraceNoteKeyPriorityRelationCaliber, TraceNoteKeyPriorityRelationProvenLowerMS, TraceNoteKeyPriorityRelationUnknownOrNonLowerMS, "priority_inversion_candidate"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.78,
	}, true
}

func traceQueryCausalAggregateRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- aggregated_impact ")
	if path := traceQuerySummaryLineSpanField(line, "path", "depth"); path != "" {
		fields["path"] = path
	}
	thread := strings.TrimSpace(fields["thread"])
	dominant := strings.TrimSpace(fields["dominant_state"])
	impact := traceQueryFieldMS(fields, "impact")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if thread == "" && dominant == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if impact > 0 {
		value = fmt.Sprintf("%.3f", impact)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:wakeup_causal_aggregate:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceObservedDirectCause,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "wakeup_causal_aggregate:" + firstNonEmptyString(thread, dominant),
		Subject:         thread,
		Predicate:       "wakeup_causal_aggregate",
		Object:          dominant,
		Value:           value,
		Unit:            "ms",
		Summary:         summary,
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{TraceNoteKeyDepth, TraceNoteKeyPath, "occurrences", TraceNoteKeyOccurrenceWindows, TraceNoteKeyDominantState, TraceNoteKeyImpact, "projected_impact", TraceNoteKeyTotal, "projected_total", TraceNoteKeyActualImpact, TraceNoteKeyActualTotal, TraceNoteKeyActualWindow, "target_impact", TraceNoteKeyFragments, TraceNoteKeySwitches, TraceNoteKeyMaxSegment, TraceNoteKeyRunning, TraceNoteKeyRunnable, TraceNoteKeySleep, TraceNoteKeyDState, TraceNoteKeyIOWait, TraceNoteKeyActualRunning, TraceNoteKeyActualRunnable, TraceNoteKeyActualSleep, TraceNoteKeyActualDState, TraceNoteKeyActualIOWait, TraceNoteKeyPriorityRelation, TraceNoteKeyPriorityRelationCaliber, TraceNoteKeyPriorityRelationProvenLowerMS, TraceNoteKeyPriorityRelationUnknownOrNonLowerMS, "priority_inversion_candidate"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.80,
	}, true
}

func traceQueryRootEvidenceRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- ")
	typ := strings.TrimSpace(fields["root_evidence"])
	thread := strings.TrimSpace(fields["thread"])
	duration := traceQueryFieldMS(fields, "duration")
	conf := traceQueryFieldFloat(fields, "confidence")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if typ == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if duration > 0 {
		value = fmt.Sprintf("%.3f", duration)
	}
	provenance := ObservationProvenanceObservedDirectCause
	if typ == "trace_gap" {
		// Typed event token only: a trace gap says evidence is unavailable or
		// below the selected floor. It cannot prove uninterrupted execution,
		// CPU use, absence of preemption, or absence of sleep.
		provenance = ObservationProvenanceArtifactSpan
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:root_evidence:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  provenance,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "root_evidence:" + typ,
		Subject:         thread,
		Predicate:       typ,
		Value:           value,
		Unit:            "ms",
		Summary:         summary,
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      conf,
	}, true
}

func traceQueryBlockingRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- blocking ")
	typ := strings.TrimSpace(fields["type"])
	thread := strings.TrimSpace(fields["thread"])
	peer := strings.TrimSpace(fields["peer"])
	duration := traceQueryFieldMS(fields, "duration")
	conf := traceQueryFieldFloat(fields, "confidence")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if typ == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if duration > 0 {
		value = fmt.Sprintf("%.3f", duration)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:critical_blocking:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceObservedDirectCause,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "critical_blocking:" + typ,
		Subject:         thread,
		Predicate:       "critical_blocking",
		Object:          firstNonEmptyString(typ, peer),
		Value:           value,
		Unit:            "ms",
		Summary:         summary,
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      conf,
	}, true
}

func traceQueryStateChurnRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	thread, fields, summary := traceQueryStateChurnLineFields(line)
	dominant := strings.TrimSpace(fields["dominant_state"])
	impact := traceQueryFieldMS(fields, "impact")
	total := traceQueryFieldMS(fields, "total")
	conf := traceQueryFieldFloat(fields, "confidence")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if dominant == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if impact > 0 {
		value = fmt.Sprintf("%.3f", impact)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:state_churn:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "state_churn:" + dominant,
		Subject:         thread,
		Predicate:       "state_churn",
		Object:          dominant,
		Value:           value,
		Unit:            "ms",
		Summary:         summary,
		RichNotes:       traceQueryStateChurnRichNotes(fields, total),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      conf,
	}, true
}

func traceQueryStateChurnLineFields(line string) (string, map[string]string, string) {
	fields := map[string]string{}
	body := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "- state_churn "))
	head, summary, ok := strings.Cut(body, " — ")
	if !ok {
		head = body
	}
	thread := ""
	for _, token := range strings.Fields(head) {
		key, value, ok := strings.Cut(token, "=")
		if !ok {
			if thread == "" {
				thread = strings.TrimSpace(token)
			}
			continue
		}
		fields[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
	}
	return thread, fields, strings.TrimSpace(summary)
}

func traceQueryStateChurnRichNotes(fields map[string]string, total float64) []string {
	var notes []string
	for _, key := range []string{TraceNoteKeyDominantState, TraceNoteKeyFragments, TraceNoteKeySwitches, TraceNoteKeyMaxSegment, TraceNoteKeyP95Segment, TraceNoteKeyRunning, TraceNoteKeyRunnable, TraceNoteKeySleep, TraceNoteKeyDState, TraceNoteKeyIOWait} {
		if value := strings.TrimSpace(fields[key]); value != "" {
			notes = append(notes, key+"="+value)
		}
	}
	if total > 0 {
		notes = append(notes, fmt.Sprintf("%s=%.3fms", TraceNoteKeyTotal, total))
	}
	return notes
}

func traceQueryStateDrilldownRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- state_drilldown ")
	// drill_rank is the current wire word (RANKDIS-EXT A1, §29.104.16/.16.1);
	// bare `rank` is the pre-rename spelling — persisted artifacts and
	// replayed old tool summaries keep parsing (fail-open legacy arm).
	rankField := strings.TrimSpace(fields["drill_rank"])
	if rankField == "" {
		rankField = strings.TrimSpace(fields["rank"])
	}
	rank := 0
	if n, err := strconv.Atoi(rankField); err == nil {
		rank = n
	}
	thread := strings.TrimSpace(fields["thread"])
	state := strings.TrimSpace(fields["state"])
	impact := traceQueryFieldMS(fields, "impact")
	total := traceQueryFieldMS(fields, "total")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if rank <= 0 {
		rank = ordinal
	}
	if thread == "" && state == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if impact > 0 {
		value = fmt.Sprintf("%.3f", impact)
	}
	notes := traceQuerySelectedRichNotes(fields, []string{"state", TraceNoteKeyImpact, TraceNoteKeyTotal, TraceNoteKeySource, TraceNoteKeyRecommendedViews, TraceNoteKeyChainRequired, TraceNoteKeyRecursive, "window_proportion", TraceNoteKeySignificant, TraceNoteKeyWindow})
	if rankField != "" {
		// RANKDIS-EXT A3 (§29.104.16.1 M15): the drilldown ordinal mints on
		// its DEDICATED state_rank lane (display-tier registry literal)
		// regardless of which text spelling the line carried (drill_rank=
		// current / rank= pre-rename artifact) — the borrowed causal `rank`
		// key let the projection compile read a state-board ordinal as a
		// root-cause board seat. Value verbatim, legacy leading position.
		notes = append([]string{"state_rank=" + rankField}, notes...)
	}
	if total > 0 && !observationRichNoteHasKey(notes, TraceNoteKeyTotal) {
		notes = append(notes, fmt.Sprintf("%s=%.3fms", TraceNoteKeyTotal, total))
	}
	return ObservationRecord{
		// RANKDIS-EXT C8 (§29.104.16.1 M23, 2026-07-16): the ID tail is the
		// row POSITION (ordinal), never the parsed drill_rank — unified with
		// the typed lane (internal/tool/trace_query.go state_drilldown IDs
		// key on i+1) and the root_cause_rank P2-3 precedent on BOTH lanes.
		// The retired rank-keyed tail was the one remaining lane whose ID
		// digit could diverge from every sibling's position semantics (and
		// two malformed lines carrying one rank would collide). Byte-
		// identical wherever rank == position (every well-formed banner
		// lists drilldown rows in rank order).
		ID:              fmt.Sprintf("tool:%d#trace_query:state_drilldown:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "state_drilldown:" + firstNonEmptyString(thread, state),
		Subject:         thread,
		Predicate:       "state_drilldown",
		Object:          state,
		Value:           value,
		Unit:            "ms",
		Summary:         firstNonEmptyString(summary, fmt.Sprintf("state_drilldown drill_rank=%d thread=%s state=%s", rank, thread, state)),
		RichNotes:       notes,
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.74,
	}, true
}

func observationRichNoteHasKey(notes []string, key string) bool {
	prefix := strings.TrimSpace(key) + "="
	for _, note := range notes {
		if strings.HasPrefix(strings.TrimSpace(note), prefix) {
			return true
		}
	}
	return false
}

func traceQueryThreadCPULoadRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- thread_cpu_load ")
	// Older trace_query banners predate the explicit caliber keys, but their
	// underlying values already had these semantics. Backfill the typed
	// fallback instead of reviving the old cpu=value misbinding.
	for key, value := range map[string]string{
		TraceNoteKeyThreadCPULoadRunningScope:  TraceThreadCPULoadRunningScope,
		TraceNoteKeyThreadCPULoadRunnableScope: TraceThreadCPULoadRunnableScope,
		TraceNoteKeyThreadCPULoadValueScope:    TraceThreadCPULoadValueScope,
		TraceNoteKeyThreadCPULoadCPUScope:      TraceThreadCPULoadCPUScope,
	} {
		if strings.TrimSpace(fields[key]) == "" {
			fields[key] = value
		}
	}
	thread := strings.TrimSpace(fields["thread"])
	running := traceQueryFieldMS(fields, "running")
	runnable := traceQueryFieldMS(fields, "runnable")
	total := running + runnable
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if thread == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if total > 0 {
		value = fmt.Sprintf("%.3f", total)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:thread_cpu_load:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "thread_cpu_load:" + thread,
		Subject:         thread,
		Predicate:       "thread_cpu_load",
		Object:          TraceThreadCPULoadValueObject,
		Value:           value,
		Unit:            "ms",
		Summary:         traceQueryLoadSummaryFromFields("thread_cpu_load", fields, summary),
		RichNotes: traceQuerySelectedRichNotes(fields, []string{
			"thread", TraceNoteKeyRunning, TraceNoteKeyThreadCPULoadRunningScope,
			TraceNoteKeyRunnable, TraceNoteKeyThreadCPULoadRunnableScope,
			"high_prio_running", "system_or_kernel_running", TraceNoteKeyThreadCPULoadValueScope,
			"cpu", TraceNoteKeyThreadCPULoadCPUScope, "core_class", "freq", "prio",
		}),
		SupportRefs: traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:  observedAt,
		Confidence:  0.72,
	}, true
}

func traceQueryCPUConstraintRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- cpu_constraint ")
	thread := strings.TrimSpace(fields["thread"])
	runnable := traceQueryFieldMS(fields, "runnable")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if thread == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if runnable > 0 {
		value = fmt.Sprintf("%.3f", runnable)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:cpu_constraint:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "cpu_constraint:" + thread,
		Subject:         thread,
		Predicate:       "cpu_constraint",
		Object:          firstNonEmptyString(strings.TrimSpace(fields["cpuset"]), strings.TrimSpace(fields["allowed_cpus"]), strings.TrimSpace(fields["kind"])),
		Value:           value,
		Unit:            "ms",
		Summary:         traceQueryLoadSummaryFromFields("cpu_constraint", fields, summary),
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{"thread", "kind", "allowed_cpus", "allowed_core_classes", "cpuset", "policy", "observed_cpu", "observed_core_class", "migrations", TraceNoteKeyRunnable, "other_cpu_idle"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.72,
	}, true
}

func traceQueryRunnableContextRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- runnable_context ")
	thread := strings.TrimSpace(fields["thread"])
	verdict := strings.TrimSpace(fields["verdict"])
	runnable := traceQueryFieldMS(fields, "runnable")
	conf := traceQueryFieldFloat(fields, "confidence")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if thread == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if runnable > 0 {
		value = fmt.Sprintf("%.3f", runnable)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:runnable_context:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "runnable_context:" + thread,
		Subject:         thread,
		Predicate:       "runnable_context",
		Object:          verdict,
		Value:           value,
		Unit:            "ms",
		Summary:         traceQueryLoadSummaryFromFields("runnable_context", fields, summary),
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{"thread", TraceNoteKeyRunnable, "cpu", "core_class", "freq", "same_cpu_busy", "same_cpu_idle", "other_cpu_idle", "high_prio_running", "high_prio_overlap", "system_or_kernel_running", "system_or_kernel_overlap", "system_or_kernel_competitors", "top_background_threads", "top_background_process", "constraint", "verdict"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      conf,
	}, true
}

func traceQueryProcessCPULoadRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- process_cpu_load ")
	process := strings.TrimSpace(fields["process"])
	running := traceQueryFieldMS(fields, "running")
	runnable := traceQueryFieldMS(fields, "runnable")
	total := running + runnable
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if process == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if total > 0 {
		value = fmt.Sprintf("%.3f", total)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:process_cpu_load:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "process_cpu_load:" + process,
		Subject:         process,
		Predicate:       "process_cpu_load",
		Object:          strings.TrimSpace(fields["top_thread"]),
		Value:           value,
		Unit:            "ms",
		Summary:         traceQueryLoadSummaryFromFields("process_cpu_load", fields, summary),
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{"process", "threads", TraceNoteKeyRunning, TraceNoteKeyRunnable, "high_prio_running", "system_or_kernel_running", "top_thread", "top_thread_ms", "cpus", "core_classes"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.66,
	}, true
}

func traceQueryLoadSummaryFromFields(label string, fields map[string]string, fallback string) string {
	parts := []string{label}
	keys := []string{"thread", "process", "running", TraceNoteKeyThreadCPULoadRunningScope, "runnable", TraceNoteKeyThreadCPULoadRunnableScope, "high_prio_running", "high_prio_overlap", "system_or_kernel_running", "system_or_kernel_overlap", "system_or_kernel_competitors", TraceNoteKeyThreadCPULoadValueScope, "cpu", TraceNoteKeyThreadCPULoadCPUScope, "core_class", "freq", "allowed_cpus", "allowed_core_classes", "cpuset", "policy", "top_background_threads", "top_background_process", "constraint", "verdict", "top_thread", "cpus", "core_classes"}
	for _, key := range keys {
		if value := strings.TrimSpace(fields[key]); value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	if summary := strings.TrimSpace(fallback); summary != "" {
		parts = append(parts, "detail="+summary)
	}
	return strings.Join(parts, " ")
}

func traceQueryFileIORecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- file_io ")
	inode := strings.TrimSpace(fields["inode"])
	op := strings.TrimSpace(fields["op"])
	name := strings.TrimSpace(fields["name"])
	bytes := strings.TrimSpace(fields["bytes"])
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if inode == "" && summary == "" {
		return ObservationRecord{}, false
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:file_io:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "file_io:" + firstNonEmptyString(inode, name, op),
		Subject:         firstNonEmptyString(name, "inode="+inode),
		Predicate:       "file_io_by_inode",
		Object:          op,
		Value:           bytes,
		Unit:            "bytes",
		Summary:         traceQueryFileIOSummaryFromFields(fields, summary),
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{"inode", "dev", "name", "op", "thread", "count", "completions", "bytes", "total_latency", "max_latency", "ret", "offsets", "example"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.74,
	}, true
}

func traceQueryPageCacheRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- page_cache ")
	inode := strings.TrimSpace(fields["inode"])
	dev := strings.TrimSpace(fields["dev"])
	churn := strings.TrimSpace(fields["churn"])
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if inode == "" && summary == "" {
		return ObservationRecord{}, false
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:page_cache:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "page_cache:" + firstNonEmptyString(inode, dev),
		Subject:         "inode=" + inode,
		Predicate:       "page_cache_by_inode",
		Object:          dev,
		Value:           churn,
		Unit:            "events",
		Summary:         summary,
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{"inode", "dev", "thread", "adds", "deletes", "churn", "bytes", "offsets"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.70,
	}, true
}

func traceQueryFileIOSummaryFromFields(fields map[string]string, fallback string) string {
	parts := []string{"file_io_by_inode"}
	for _, key := range []string{"inode", "dev", "name", "op", "bytes", "count", "completions", "total_latency", "max_latency", "ret", "offsets", "example"} {
		if value := strings.TrimSpace(fields[key]); value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	if summary := strings.TrimSpace(fallback); summary != "" {
		parts = append(parts, "detail="+summary)
	}
	return strings.Join(parts, " ")
}

func traceQueryStorageLatencyRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- storage_latency ")
	layer := strings.TrimSpace(fields["layer"])
	event := strings.TrimSpace(fields["event"])
	maxLatency := traceQueryFieldMS(fields, "max_latency")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if layer == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if maxLatency > 0 {
		value = fmt.Sprintf("%.3f", maxLatency)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:storage_latency:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "storage_latency:" + firstNonEmptyString(layer, event),
		Subject:         layer,
		Predicate:       "storage_latency_by_layer",
		Object:          event,
		Value:           value,
		Unit:            "ms",
		Summary:         traceQueryStorageLatencySummaryFromFields(fields, summary),
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{"layer", "event", "dev", "op", "thread", "count", "paired", "unpaired_start", "unpaired_done", "max_latency", "avg_latency", "bytes", "example"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.72,
	}, true
}

func traceQueryStorageLatencySummaryFromFields(fields map[string]string, fallback string) string {
	parts := []string{"storage_latency_by_layer"}
	for _, key := range []string{"layer", "event", "dev", "op", "thread", "count", "paired", "unpaired_start", "unpaired_done", "max_latency", "avg_latency", "bytes", "example"} {
		if value := strings.TrimSpace(fields[key]); value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	if summary := strings.TrimSpace(fallback); summary != "" {
		parts = append(parts, "detail="+summary)
	}
	return strings.Join(parts, " ")
}

func traceQueryIOPressureRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- io_pressure ")
	signal := strings.TrimSpace(fields["signal"])
	score := traceQueryFieldFloat(fields, "score")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["lines"])
	if signal == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if score > 0 {
		value = fmt.Sprintf("%.3f", score)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:io_pressure:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingHard,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        "io_pressure:" + signal,
		Subject:         "io_pressure",
		Predicate:       signal,
		Object:          strings.TrimSpace(fields["top_inode"]),
		Value:           value,
		Unit:            "score",
		Summary:         traceQueryIOPressureSummaryFromFields(fields, summary),
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{"signal", "score", "block_max", "storage_max", "file_bytes", "file_events", "page_cache_churn", "iowait_blocked", TraceNoteKeyDState, "top_inode", "top_dev", "top_name"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.70,
	}, true
}

func traceQueryIOPressureSummaryFromFields(fields map[string]string, fallback string) string {
	parts := []string{"io_pressure_summary"}
	for _, key := range []string{"signal", "score", "top_inode", "top_dev", "top_name", "file_bytes", "file_events", "page_cache_churn", "storage_max", "block_max", "iowait_blocked", "d_state"} {
		if value := strings.TrimSpace(fields[key]); value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	if summary := strings.TrimSpace(fallback); summary != "" {
		parts = append(parts, "detail="+summary)
	}
	return strings.Join(parts, " ")
}

func traceQueryRuntimeResourceLabel(line string) string {
	switch {
	case strings.HasPrefix(line, "- bio_resource "):
		return "bio"
	case strings.HasPrefix(line, "- filesystem_resource "):
		return "filesystem"
	case strings.HasPrefix(line, "- page_fault_resource "):
		return "page_fault"
	default:
		return ""
	}
}

func traceQueryIndentedContinuation(lines []string, index int, prefix string) string {
	if index < 0 || index >= len(lines) {
		return ""
	}
	line := strings.TrimSpace(lines[index])
	if !strings.HasPrefix(line, prefix) {
		return ""
	}
	return line
}

func traceQueryRuntimeResourceRecord(index, ordinal int, label, line, continuation string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- "+label+"_resource ")
	path := strings.TrimSpace(fields["path"])
	dev := strings.TrimSpace(fields["dev"])
	address := strings.TrimSpace(fields[TraceNoteKeyAddress])
	op := strings.TrimSpace(fields["op"])
	totalLatency := traceQueryFieldMS(fields, "total_latency")
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["line"])
	if path == "" && dev == "" && address == "" && op == "" && summary == "" {
		return ObservationRecord{}, false
	}
	value := ""
	if totalLatency > 0 {
		value = fmt.Sprintf("%.3f", totalLatency)
	}
	notes := traceQuerySelectedRichNotes(fields, []string{"op", TraceNoteKeyPath, TraceNoteKeyDev, TraceNoteKeyAddress, "thread", "count", "total_latency", "max_latency", "bytes", "line", "example"})
	if continuation != "" {
		notes = append(notes, continuation)
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:%s_resource:%d", index, label, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingSoft,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        traceResourceLegacyObservationClaimKey(label+"_resource", index, ordinal, line, continuation),
		Subject:         TraceResourceObservationSubject(label, path, dev, address),
		Predicate:       label + "_resource",
		Object:          op,
		Value:           value,
		Unit:            "ms",
		Summary:         firstNonEmptyString(summary, traceQueryRuntimeResourceSummary(label, fields)),
		RichNotes:       notes,
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.68,
	}, true
}

func traceQueryRuntimeResourceSummary(label string, fields map[string]string) string {
	parts := []string{label + "_resource"}
	for _, key := range []string{"op", TraceNoteKeyPath, TraceNoteKeyDev, TraceNoteKeyAddress, "total_latency", "max_latency", "bytes", "count"} {
		if value := strings.TrimSpace(fields[key]); value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	return strings.Join(parts, " ")
}

func traceQueryPluginEventRecord(index, ordinal int, line string, ref ObservationSourceRef, observedAt string) (ObservationRecord, bool) {
	fields, summary := traceQuerySummaryLineFields(line, "- plugin_event ")
	kind := strings.TrimSpace(fields["kind"])
	domain := strings.TrimSpace(fields["domain"])
	event := strings.TrimSpace(fields["event"])
	metric := strings.TrimSpace(fields["metric"])
	value := strings.TrimSpace(fields["value"])
	lineStart, lineEnd := traceQueryFieldLineSpan(fields["line"])
	if kind == "" && event == "" && summary == "" {
		return ObservationRecord{}, false
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("tool:%d#trace_query:plugin_event:%d", index, ordinal),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: ClaimGroundingSoft,
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef:       ref,
		Span:            ObservationSpan{LineStart: lineStart, LineEnd: lineEnd},
		ClaimKey:        traceResourceLegacyObservationClaimKey("plugin_event", index, ordinal, line, ""),
		Subject:         firstNonEmptyString(domain, kind, "plugin_event"),
		Predicate:       firstNonEmptyString(kind, "plugin_event"),
		Object:          firstNonEmptyString(event, metric),
		Value:           value,
		Summary:         firstNonEmptyString(summary, traceQueryPluginEventSummary(fields)),
		RichNotes:       traceQuerySelectedRichNotes(fields, []string{"kind", "domain", "event", "metric", "value", "category", "thread", "count", "line", "example"}),
		SupportRefs:     traceQuerySupportRefs(ref, lineStart, lineEnd),
		ObservedAt:      observedAt,
		Confidence:      0.68,
	}, true
}

func traceQueryPluginEventSummary(fields map[string]string) string {
	parts := []string{"plugin_event"}
	for _, key := range []string{"kind", "domain", "event", "metric", "value", "category", "count"} {
		if value := strings.TrimSpace(fields[key]); value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	return strings.Join(parts, " ")
}

func traceQuerySelectedRichNotes(fields map[string]string, keys []string) []string {
	var notes []string
	for _, key := range keys {
		if value := strings.TrimSpace(fields[key]); value != "" {
			notes = append(notes, key+"="+value)
		}
	}
	return notes
}

func traceQuerySummaryLineSpanField(line, startKey, endKey string) string {
	body := strings.TrimSpace(line)
	if head, _, ok := strings.Cut(body, " — "); ok {
		body = strings.TrimSpace(head)
	}
	startMarker := startKey + "="
	start := strings.Index(body, startMarker)
	if start < 0 {
		return ""
	}
	start += len(startMarker)
	endMarker := " " + endKey + "="
	end := strings.Index(body[start:], endMarker)
	if end < 0 {
		return strings.TrimSpace(body[start:])
	}
	return strings.TrimSpace(body[start : start+end])
}

func traceQuerySummaryLineFields(line, prefix string) (map[string]string, string) {
	fields := map[string]string{}
	body := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), prefix))
	head, summary, ok := strings.Cut(body, " — ")
	if !ok {
		head = body
	}
	tokens := strings.Fields(head)
	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		key, value, ok := strings.Cut(token, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "example" {
			parts := []string{strings.TrimSpace(value)}
			for i+1 < len(tokens) {
				nextKey, _, nextOK := strings.Cut(tokens[i+1], "=")
				nextKey = strings.ToLower(strings.TrimSpace(nextKey))
				if nextOK && (nextKey == "line" || nextKey == "lines") {
					break
				}
				i++
				parts = append(parts, strings.TrimSpace(tokens[i]))
			}
			fields[key] = strings.TrimSpace(strings.Join(parts, " "))
			continue
		}
		fields[key] = strings.TrimSpace(value)
	}
	return fields, strings.TrimSpace(summary)
}

func traceQueryFieldInt(fields map[string]string, key string) int {
	raw := strings.TrimSpace(fields[key])
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return n
}

func traceQueryFieldFloat(fields map[string]string, key string) float64 {
	raw := strings.TrimSpace(fields[key])
	if raw == "" {
		return 0
	}
	raw = strings.TrimSuffix(raw, ",")
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return n
}

func traceQueryFieldMS(fields map[string]string, key string) float64 {
	raw := strings.TrimSpace(fields[key])
	raw = strings.TrimSuffix(raw, "ms")
	if raw == "" {
		return 0
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return n
}

func traceQueryFieldLineSpan(raw string) (int, int) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, 0
	}
	startRaw, endRaw, ok := strings.Cut(raw, "-")
	start, err := strconv.Atoi(strings.TrimSpace(startRaw))
	if err != nil {
		return 0, 0
	}
	if !ok {
		return start, start
	}
	end, err := strconv.Atoi(strings.TrimSpace(endRaw))
	if err != nil {
		return start, start
	}
	return start, end
}

func traceQueryPriorityRichNotes(rank int, tier, typ, source, causality string, chainDepth int, score, impact, cumulativeImpact, effectiveImpact, targetImpact float64) []string {
	var notes []string
	if rank > 0 {
		notes = append(notes, fmt.Sprintf("rank=%d", rank))
	}
	if tier != "" {
		notes = append(notes, "tier="+tier)
	}
	if typ != "" {
		notes = append(notes, "type="+typ)
	}
	if impact > 0 {
		notes = append(notes, fmt.Sprintf("impact_ms=%.3f", impact))
	}
	if cumulativeImpact > 0 {
		notes = append(notes, fmt.Sprintf("cumulative_impact_ms=%.3f", cumulativeImpact))
	}
	if effectiveImpact > 0 {
		notes = append(notes, fmt.Sprintf("effective_impact_ms=%.3f", effectiveImpact))
	}
	if targetImpact > 0 {
		notes = append(notes, fmt.Sprintf("target_impact_ms=%.3f", targetImpact))
	}
	if score > 0 {
		notes = append(notes, fmt.Sprintf("score=%.3f", score))
	}
	if source != "" {
		notes = append(notes, "source="+source)
	}
	if causality != "" {
		notes = append(notes, "causality="+causality)
	}
	if chainDepth > 0 {
		notes = append(notes, fmt.Sprintf("chain_depth=%d", chainDepth))
	}
	return notes
}

func traceQuerySupportRefs(ref ObservationSourceRef, lineStart, lineEnd int) []string {
	if lineStart <= 0 {
		return nil
	}
	path := firstNonEmptyString(ref.Path, ref.ArtifactID, "runtime_artifact")
	if lineEnd <= 0 || lineEnd == lineStart {
		return []string{fmt.Sprintf("%s:%d", path, lineStart)}
	}
	return []string{fmt.Sprintf("%s:%d-%d", path, lineStart, lineEnd)}
}

func rootCauseTierName(rank int) string {
	switch rank {
	case 1:
		return "primary"
	case 2:
		return "secondary"
	case 3:
		return "tertiary"
	default:
		if rank > 0 {
			return fmt.Sprintf("rank_%d", rank)
		}
		return "ranked"
	}
}

const logPeerRelationUnprovenNote = "cross_error_relation=unproven; observed_scope=peer_error_occurrences_only"

func compileLogBundleObservations(bundle *LogBundle, add func(ObservationRecord)) {
	if bundle == nil {
		return
	}
	var errIndex int
	peerRelationUnproven := len(bundle.Errors) > 1
	var walkErr func(LogError, int)
	walkErr = func(err LogError, depth int) {
		for _, fact := range projectLogErrorArtifactFacts(err) {
			lane := ObservationProvenanceObservedErrorOccurrence
			if fact.FrameOnly {
				lane = ObservationProvenanceArtifactSpan
			} else if depth > 0 {
				// Nested errors can only survive emit_log_triage when their
				// incoming cause_relation carries a validated, verbatim explicit
				// artifact marker.  That is the only log-error shape authorized to
				// enter the direct-cause lane.
				lane = ObservationProvenanceObservedDirectCause
			}
			notes := logErrorObservationRichNotes(err)
			if peerRelationUnproven && depth == 0 {
				notes = appendUniqueObservationString(notes, logPeerRelationUnprovenNote)
			}
			row := ObservationRecord{
				ID:              fmt.Sprintf("log:error:%d", errIndex),
				Origin:          AnswerEvidenceOriginRuntimeArtifact,
				Producer:        "log_triage",
				Role:            AnswerAggregateRolePrincipalAnswer,
				GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginRuntimeArtifact, AnswerAggregateRolePrincipalAnswer),
				ProvenanceLane:  lane,
				SourceRef: ObservationSourceRef{
					Kind:         ObservationSourceRuntimeArtifact,
					ArtifactID:   "attached_log",
					ArtifactKind: "log",
				},
				ClaimKey:    fact.Target,
				Subject:     fact.Target,
				Summary:     fact.Summary,
				RichNotes:   notes,
				SupportRefs: logFrameRawRefs(err.Frames),
			}
			if fact.FrameOnly {
				row.Predicate, row.RawExcerpt = "stack_frame", fact.RawExcerpt
				row.SupportRefs = []string{fact.Target}
				row.RichNotes = append(row.RichNotes, "Observed stack support only; error category, caller provenance and causal role are unproven.")
			} else {
				row = applyLogSourceBinding(err.SourceBinding, row)
			}
			add(row)
			errIndex++
		}
		if err.Cause != nil {
			walkErr(*err.Cause, depth+1)
		}
	}
	for _, err := range bundle.Errors {
		walkErr(err, 0)
	}
	if peerRelationUnproven {
		add(ObservationRecord{
			ID:              "log:cross_error_relation",
			Origin:          AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "log_triage",
			Role:            AnswerAggregateRoleSupportingCoverage,
			GroundingPolicy: ClaimGroundingSoft,
			ProvenanceLane:  ObservationProvenanceObservedErrorOccurrence,
			SourceRef: ObservationSourceRef{
				Kind:         ObservationSourceRuntimeArtifact,
				ArtifactID:   "attached_log",
				ArtifactKind: "log",
			},
			ClaimKey:   "cross_error_relation",
			Subject:    "peer error occurrences",
			Predicate:  "relation_status",
			Value:      "unproven",
			Summary:    "Multiple explicit error occurrences were observed; no explicit artifact marker established a cross-error causal edge.",
			RichNotes:  []string{"observed_scope=peer_error_occurrences_only"},
			Confidence: 1,
		})
	}
	relationFence := logOperationalSemanticsNeedRelationFence(bundle.OperationalSemantics)
	for i, semantic := range bundle.OperationalSemantics {
		add(logOperationalSemanticObservationRecord(i, semantic, relationFence))
	}
	for i, obs := range bundle.Observations {
		obs, ok := ProjectLogObservationForFacts(bundle, obs)
		if !ok {
			continue
		}
		role := logObservationRecordRole(bundle, obs)
		supersededBy := logOperationalSemanticRefsForObservation(bundle, obs)
		var richNotes []string
		for _, ref := range supersededBy {
			richNotes = appendUniqueObservationString(richNotes, "triager_interpretation_superseded_by="+ref)
		}
		add(applyLogSourceBinding(obs.SourceBinding, ObservationRecord{
			ID:              fmt.Sprintf("log:observation:%d", i),
			Origin:          AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "log_triage",
			Role:            role,
			GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginRuntimeArtifact, role),
			ProvenanceLane:  observationProvenanceLaneForLogObservation(obs),
			SourceRef: ObservationSourceRef{
				Kind:         ObservationSourceRuntimeArtifact,
				ArtifactID:   "attached_log",
				ArtifactKind: "log",
			},
			Span: ObservationSpan{
				LineStart: obs.LineStart,
				LineEnd:   obs.LineEnd,
			},
			ClaimKey:  firstNonEmptyString(obs.Subject, string(obs.Kind)),
			Subject:   strings.TrimSpace(obs.Subject),
			Predicate: string(obs.Kind),
			// The original bundle retains the interpretation for audit and
			// exploration. Answer-grade rows carry only the observed excerpt.
			Summary:    strings.TrimSpace(obs.Evidence),
			RawExcerpt: strings.TrimSpace(obs.Evidence),
			RichNotes:  richNotes,
			Confidence: obs.Confidence,
		}))
	}
}

func logOperationalSemanticObservationRecord(index int, semantic LogOperationalSemantic, relationFence bool) ObservationRecord {
	summary := fmt.Sprintf("%s producer=%s", semantic.EventKind, semantic.Producer)
	if semantic.StageKey != "" {
		summary += fmt.Sprintf(" stage=%s lifecycle=%s", semantic.StageKey, semantic.Lifecycle)
	} else if semantic.Subject != "" {
		summary += " subject=" + semantic.Subject
	}
	if semantic.CounterDomain != "" {
		summary += fmt.Sprintf(" counter_domain=%s value=%d/%d", semantic.CounterDomain, semantic.Numerator, semantic.Denominator)
	}
	if semantic.ValueKind != "" {
		summary += fmt.Sprintf(" value_kind=%s numerator_meaning=%s denominator_meaning=%s",
			semantic.ValueKind, semantic.NumeratorMeaning, semantic.DenominatorMeaning)
	}
	var richNotes []string
	if semantic.ValueKind != "" {
		richNotes = append(richNotes, fmt.Sprintf("value_semantics=%s(%s/%s)",
			semantic.ValueKind, semantic.NumeratorMeaning, semantic.DenominatorMeaning))
	}
	richNotes = append(richNotes,
		"protocol="+semantic.Protocol,
		"transition_authority="+semantic.TransitionAuthority,
	)
	if relationFence {
		richNotes = append(richNotes,
			"relation_authority=observed_log_line_order_only",
			"cross_event_transition=unproven",
			"typed_transition_witness=absent",
		)
	}
	if len(semantic.ExcludedMeanings) > 0 {
		richNotes = append(richNotes, "does_not_mean="+strings.Join(semantic.ExcludedMeanings, ","))
	}
	return ObservationRecord{
		ID:              fmt.Sprintf("log:protocol:%d", index),
		Origin:          AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "log_protocol_decoder",
		Role:            AnswerAggregateRolePrincipalAnswer,
		GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginRuntimeArtifact, AnswerAggregateRolePrincipalAnswer),
		ProvenanceLane:  ObservationProvenanceArtifactSpan,
		SourceRef: ObservationSourceRef{
			Kind:         ObservationSourceRuntimeArtifact,
			ArtifactID:   "attached_log",
			ArtifactKind: "log",
		},
		Span: ObservationSpan{
			LineStart: semantic.LineStart,
			LineEnd:   semantic.LineEnd,
		},
		ClaimKey:   string(semantic.EventKind) + ":" + semantic.Subject,
		Subject:    semantic.Subject,
		Predicate:  string(semantic.EventKind),
		Object:     string(semantic.CounterDomain),
		Value:      fmt.Sprintf("%d/%d", semantic.Numerator, semantic.Denominator),
		Summary:    summary,
		RawExcerpt: strings.TrimSpace(semantic.RawExcerpt),
		RichNotes:  richNotes,
		Confidence: 1,
	}
}

func logOperationalSemanticsNeedRelationFence(rows []LogOperationalSemantic) bool {
	if len(rows) < 2 {
		return false
	}
	for _, row := range rows {
		if strings.TrimSpace(row.TransitionAuthority) != "" &&
			row.TransitionAuthority != LogOperationalTransitionEventLocalOnly {
			return false
		}
	}
	return true
}

func logOperationalSemanticRefsForObservation(bundle *LogBundle, obs LogObservation) []string {
	// Bound observations use original-source physical lines, while these legacy
	// protocol rows use the combined preview's line axis. Numeric overlap is not
	// a source identity join, including when a binding could not be verified.
	if obs.SourceBinding != nil {
		return nil
	}
	if bundle == nil || len(bundle.OperationalSemantics) == 0 {
		return nil
	}
	start, end := obs.LineStart, obs.LineEnd
	if start <= 0 {
		return nil
	}
	if end < start {
		end = start
	}
	var refs []string
	for i, semantic := range bundle.OperationalSemantics {
		semanticEnd := semantic.LineEnd
		if semanticEnd < semantic.LineStart {
			semanticEnd = semantic.LineStart
		}
		if semantic.LineStart <= 0 || end < semantic.LineStart || semanticEnd < start {
			continue
		}
		refs = append(refs, fmt.Sprintf("log:protocol:%d", i))
	}
	return refs
}

func logErrorObservationRichNotes(err LogError) []string {
	notes := []string{"triager_diagnostic_label=" + err.Type + "; " + LogErrorTypeSourceNote(err)}
	if len(err.Frames) == 0 {
		return notes
	}
	return append(notes, "Stack frames are artifact-local runtime support; they are not current-source root-cause proof unless separate current-source evidence grounds them.")
}

func observationProvenanceLaneForLogObservation(obs LogObservation) ObservationProvenanceLane {
	if obs.Kind == LogObservationThreadSnapshot {
		return ObservationProvenanceArtifactSpan
	}
	if strings.TrimSpace(obs.Evidence) == "" {
		return ObservationProvenanceUnknown
	}
	if obs.Diagnostic || obs.Severity == LogObservationFailure || obs.Severity == LogObservationWarning {
		// Diagnostic/severity are model-emitted classification fields.  They
		// can promote an exact artifact excerpt into a principal observed
		// occurrence, but cannot establish a causal edge.  Log causality is
		// reserved for a validated errors[].cause_relation marker.
		return ObservationProvenanceObservedErrorOccurrence
	}
	if obs.LineStart > 0 || obs.LineEnd > 0 || strings.TrimSpace(obs.Evidence) != "" {
		return ObservationProvenanceArtifactSpan
	}
	return ObservationProvenanceUnknown
}

func logObservationRecordRole(bundle *LogBundle, obs LogObservation) AnswerAggregateRole {
	if obs.Kind == LogObservationThreadSnapshot {
		return AnswerAggregateRoleSupportingCoverage
	}
	if strings.TrimSpace(obs.Evidence) == "" {
		return AnswerAggregateRoleSupportingCoverage
	}
	if len(logOperationalSemanticRefsForObservation(bundle, obs)) > 0 {
		return AnswerAggregateRoleSupportingCoverage
	}
	if bundle == nil {
		return AnswerAggregateRolePrincipalAnswer
	}
	if bundle.IsExternalSource() &&
		len(bundle.Errors) > 0 &&
		!obs.Diagnostic &&
		(obs.Severity == "" || obs.Severity == LogObservationInfo) {
		return AnswerAggregateRoleSupportingCoverage
	}
	return AnswerAggregateRolePrincipalAnswer
}

func compilePerfBundleObservations(bundle *PerfBundle, add func(ObservationRecord)) {
	if bundle == nil {
		return
	}
	for i, frame := range bundle.Frames {
		label := perfFrameObservationLabel(frame)
		add(ObservationRecord{
			ID:              fmt.Sprintf("perf:frame:%d", i),
			Origin:          AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "perf_trace",
			Role:            AnswerAggregateRolePrincipalAnswer,
			GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginRuntimeArtifact, AnswerAggregateRolePrincipalAnswer),
			ProvenanceLane:  ObservationProvenanceArtifactSpan,
			SourceRef:       perfObservationSourceRef(bundle, ""),
			Span: ObservationSpan{
				StartTsMs: frame.TsMs,
				EndTsMs:   perfFrameEndTs(frame),
			},
			ClaimKey:   firstNonEmptyString(label.ClaimKey, "frame_sample"),
			Subject:    firstNonEmptyString(label.Subject, "frame sample"),
			Value:      strconv.FormatFloat(frame.DurationMs, 'f', -1, 64),
			Unit:       "ms",
			Summary:    fmt.Sprintf("%s duration %gms", firstNonEmptyString(label.Subject, "frame sample"), frame.DurationMs),
			ObservedAt: strconv.FormatFloat(frame.TsMs, 'f', -1, 64),
		})
	}
	for i, jank := range bundle.Janks {
		summary := firstNonEmptyString(jank.Reason, "observed slow interval")
		notes := cloneStringSlice(jank.Tags)
		if jank.VerdictIsPreTriageModelExtraction() || jank.CauseIsPreTriageModelExtraction() {
			summary = "pre-triage slow-frame candidate"
			notes = append(notes, "verdict_authority="+string(jank.VerdictAuthority))
			if trigger := strings.TrimSpace(jank.TriggerSpan); trigger != "" {
				notes = append(notes, "cause_candidate_trigger="+trigger)
			}
			if reason := strings.TrimSpace(jank.Reason); reason != "" {
				notes = append(notes, "cause_candidate_reason="+reason)
			}
			notes = append(notes, "cause_authority="+string(jank.CausalAuthority))
		}
		add(ObservationRecord{
			ID:              fmt.Sprintf("perf:jank:%d", i),
			Origin:          AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "perf_trace",
			Role:            AnswerAggregateRolePrincipalAnswer,
			GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginRuntimeArtifact, AnswerAggregateRolePrincipalAnswer),
			ProvenanceLane:  observationProvenanceLaneForPerfJank(jank),
			SourceRef:       perfObservationSourceRef(bundle, ""),
			Span: ObservationSpan{
				StartTsMs: jank.StartTsMs,
				EndTsMs:   jank.StartTsMs + jank.DurationMs,
			},
			ClaimKey:  firstNonEmptyString(jank.TriggerSpan, "jank"),
			Subject:   firstNonEmptyString(jank.TriggerSpan, "jank"),
			Predicate: "duration",
			Value:     strconv.FormatFloat(jank.DurationMs, 'f', -1, 64),
			Unit:      "ms",
			Summary:   summary,
			RichNotes: notes,
		})
	}
	for i, stall := range bundle.Stalls {
		role := AnswerAggregateRolePrincipalAnswer
		summary := firstNonEmptyString(stall.Kind, "observed stall")
		notes := []string(nil)
		if stall.IsNavigationOnly() {
			role = AnswerAggregateRoleSupportingCoverage
			summary = "pre-triage stall candidate"
			authority := stall.Authority
			if authority == "" {
				authority = PerfObservationAuthorityPreTriageModelExtraction
			}
			notes = append(notes,
				"stall_authority="+string(authority),
				"candidate_kind="+strings.TrimSpace(stall.Kind),
				"candidate_symbol="+strings.TrimSpace(stall.Symbol),
				"candidate_duration_ms="+strconv.FormatFloat(stall.DurationMs, 'f', -1, 64),
			)
		}
		add(ObservationRecord{
			ID:              fmt.Sprintf("perf:stall:%d", i),
			Origin:          AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "perf_trace",
			Role:            role,
			GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginRuntimeArtifact, role),
			ProvenanceLane:  observationProvenanceLaneForPerfStall(stall),
			SourceRef:       perfObservationSourceRef(bundle, stall.File),
			Span: ObservationSpan{
				LineStart: stall.Line,
				StartTsMs: stall.StartTsMs,
				EndTsMs:   stall.StartTsMs + stall.DurationMs,
			},
			ClaimKey:  firstNonEmptyString(stall.Symbol, stall.Kind, "stall"),
			Subject:   firstNonEmptyString(stall.Symbol, stall.Kind, "stall"),
			Predicate: "duration",
			Value:     strconv.FormatFloat(stall.DurationMs, 'f', -1, 64),
			Unit:      "ms",
			Summary:   summary,
			RichNotes: notes,
		})
	}
	if bundle.HasAuthoritativeStartup() {
		add(ObservationRecord{
			ID:              "perf:startup",
			Origin:          AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "perf_trace",
			Role:            AnswerAggregateRolePrincipalAnswer,
			GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginRuntimeArtifact, AnswerAggregateRolePrincipalAnswer),
			ProvenanceLane:  ObservationProvenanceArtifactSpan,
			SourceRef:       perfObservationSourceRef(bundle, ""),
			ClaimKey:        firstNonEmptyString(bundle.Startup.Mode, "startup"),
			Subject:         firstNonEmptyString(bundle.Startup.Mode, "startup"),
			Predicate:       "launch_duration",
			Value:           strconv.FormatFloat(bundle.Startup.AppLaunchMs, 'f', -1, 64),
			Unit:            "ms",
			Summary:         "startup timing",
		})
	}
	for i, obs := range bundle.Observations {
		role := AnswerAggregateRolePrincipalAnswer
		groundingPolicy := AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginRuntimeArtifact, role)
		provenanceLane := observationProvenanceLaneForPerfObservation(obs)
		richNotes := cloneStringSlice(obs.Tags)
		if obs.IsNavigationOnly() {
			role = AnswerAggregateRoleSupportingCoverage
			groundingPolicy = ClaimGroundingSoft
			provenanceLane = ObservationProvenanceInferredUpstreamPossibility
			richNotes = appendUniqueObservationString(richNotes, TraceNoteMarkerNavigationOnly)
		}
		source := perfObservationSourceRef(bundle, "")
		if obs.SourceScope != nil {
			scope := *obs.SourceScope
			source.TraceExcerptScope = &scope
		}
		add(ObservationRecord{
			ID:              fmt.Sprintf("perf:observation:%d", i),
			Origin:          AnswerEvidenceOriginRuntimeArtifact,
			Producer:        "perf_trace",
			Role:            role,
			GroundingPolicy: groundingPolicy,
			ProvenanceLane:  provenanceLane,
			SourceRef:       source,
			Span: ObservationSpan{
				LineStart: obs.LineStart,
				LineEnd:   obs.LineEnd,
				StartTsMs: obs.StartTsMs,
				EndTsMs:   obs.EndTsMs,
			},
			ClaimKey:   firstNonEmptyString(obs.Subject, obs.Kind),
			Subject:    strings.TrimSpace(obs.Subject),
			Predicate:  strings.TrimSpace(obs.Kind),
			Value:      strconv.FormatFloat(obs.DurationMs, 'f', -1, 64),
			Unit:       "ms",
			Summary:    strings.TrimSpace(obs.Summary),
			RawExcerpt: strings.TrimSpace(obs.Evidence),
			RichNotes:  richNotes,
			Confidence: obs.Confidence,
		})
	}
}

type perfFrameObservationLabelResult struct {
	ClaimKey string
	Subject  string
}

func perfFrameObservationLabel(frame PerfFrame) perfFrameObservationLabelResult {
	if frame.FrameNo > 0 {
		return perfFrameObservationLabelResult{
			ClaimKey: fmt.Sprintf("frame:%d", frame.FrameNo),
			Subject:  fmt.Sprintf("frame %d", frame.FrameNo),
		}
	}
	return perfFrameObservationLabelResult{
		ClaimKey: "frame_sample",
		Subject:  "frame sample",
	}
}

func perfFrameEndTs(frame PerfFrame) float64 {
	if frame.TsMs <= 0 || frame.DurationMs <= 0 {
		return 0
	}
	return frame.TsMs + frame.DurationMs
}

func observationProvenanceLaneForPerfJank(jank PerfJank) ObservationProvenanceLane {
	if jank.CauseIsPreTriageModelExtraction() {
		return ObservationProvenanceArtifactSpan
	}
	if strings.TrimSpace(jank.Reason) != "" || strings.TrimSpace(jank.TriggerSpan) != "" {
		return ObservationProvenanceObservedDirectCause
	}
	return ObservationProvenanceArtifactSpan
}

func observationProvenanceLaneForPerfStall(stall PerfStall) ObservationProvenanceLane {
	if stall.IsNavigationOnly() {
		return ObservationProvenanceArtifactSpan
	}
	if strings.TrimSpace(stall.Kind) != "" || strings.TrimSpace(stall.Symbol) != "" {
		return ObservationProvenanceObservedDirectCause
	}
	return ObservationProvenanceArtifactSpan
}

func observationProvenanceLaneForPerfObservation(obs PerfObservation) ObservationProvenanceLane {
	if obs.LineStart > 0 || obs.LineEnd > 0 || obs.StartTsMs > 0 || obs.EndTsMs > 0 || obs.DurationMs > 0 {
		return ObservationProvenanceArtifactSpan
	}
	return ObservationProvenanceUnknown
}

func perfObservationSourceRef(bundle *PerfBundle, path string) ObservationSourceRef {
	artifactKind := "trace"
	if bundle != nil {
		artifactKind = firstNonEmptyString(bundle.Meta.Source, artifactKind)
	}
	return ObservationSourceRef{
		Kind:         ObservationSourceRuntimeArtifact,
		Path:         strings.TrimSpace(path),
		ArtifactID:   "attached_trace",
		ArtifactKind: artifactKind,
	}
}

func compileMCPResponseObservations(responses []MCPResponse, add func(ObservationRecord)) {
	for i, response := range responses {
		if !response.Success {
			continue
		}
		if len(response.Observations) == 0 {
			add(mcpObservationRecordFromResponse(fmt.Sprintf("mcp:%d", i), response, MCPTypedObservation{}))
			continue
		}
		for j, obs := range response.Observations {
			add(mcpObservationRecordFromResponse(fmt.Sprintf("mcp:%d:%d", i, j), response, obs))
		}
	}
}

func mcpObservationRecordFromResponse(id string, response MCPResponse, obs MCPTypedObservation) ObservationRecord {
	summary := firstNonEmptyString(obs.Summary, response.Summary)
	rawExcerpt := firstNonEmptyString(obs.Summary, response.Summary)
	return ObservationRecord{
		ID:              id,
		Origin:          AnswerEvidenceOriginMCPResource,
		Producer:        firstNonEmptyString(response.Method, "mcp"),
		Role:            AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: AnswerClaimBindingGroundingPolicy(AnswerEvidenceOriginMCPResource, AnswerAggregateRoleSupportingCoverage),
		SourceRef: ObservationSourceRef{
			Kind:        ObservationSourceMCPResource,
			Server:      strings.TrimSpace(response.ServerName),
			RawRef:      strings.TrimSpace(firstNonEmptyString(obs.RawRef, response.RawRef)),
			PayloadRef:  strings.TrimSpace(firstNonEmptyString(obs.PayloadRef, response.PayloadRef)),
			RowSetRef:   strings.TrimSpace(firstNonEmptyString(obs.RowSetRef, response.RowSetRef)),
			PageRef:     strings.TrimSpace(firstNonEmptyString(obs.PageRef, response.PageRef)),
			ResourceURI: strings.TrimSpace(firstNonEmptyString(obs.ResourceURI, response.ResourceURI)),
			MIMEType:    strings.TrimSpace(firstNonEmptyString(obs.MIMEType, response.MIMEType)),
		},
		Span: ObservationSpan{
			LineStart:   firstPositiveInt(obs.LineStart, response.LineStart),
			LineEnd:     firstPositiveInt(obs.LineEnd, response.LineEnd),
			Selector:    strings.TrimSpace(firstNonEmptyString(obs.Selector, response.Selector)),
			JSONPointer: strings.TrimSpace(firstNonEmptyString(obs.JSONPointer, response.JSONPointer)),
			Row:         firstPositiveInt(obs.Row, response.Row),
		},
		ClaimKey:   firstNonEmptyString(response.Method, response.ServerName),
		Summary:    firstLine(strings.TrimSpace(summary)),
		RawExcerpt: clippedObservationExcerpt(rawExcerpt),
		ObservedAt: response.Timestamp.Format("2006-01-02T15:04:05Z07:00"),
	}
}

func aggregateFactResultCount(fact AnswerAggregateFact, dims map[string]string) *int {
	for _, raw := range []string{dims["result_count"], fact.Value} {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err == nil && n >= 0 {
			return &n
		}
	}
	return nil
}

func sourceRefForAggregateFact(origin AnswerEvidenceOrigin, dims map[string]string) ObservationSourceRef {
	ref := ObservationSourceRef{Kind: ObservationSourceKindForOrigin(origin)}
	ref.PayloadRef = firstNonEmptyString(dims["payload_ref"], dims["blob_ref"], dims["source_blob"], dims["tool_raw_ref"], dims["raw_ref"])
	ref.RowSetRef = dims["row_set_ref"]
	ref.PageRef = dims["page_ref"]
	ref.RawRef = firstNonEmptyString(dims["raw_ref"], ref.PayloadRef, ref.RowSetRef, ref.PageRef)
	ref.ToolCallID = firstNonEmptyString(dims["tool_call_id"], dims["tool_result"])
	ref.Command = strings.TrimSpace(dims["command"])
	ref.MIMEType = strings.TrimSpace(dims["mime_type"])
	switch origin {
	case AnswerEvidenceOriginCurrentSource, AnswerEvidenceOriginRepoNegativeSearch:
		ref.Repo = dims["repo"]
		ref.Path = firstNonEmptyString(dims["path"], dims["scope"])
	case AnswerEvidenceOriginVCSMetadata, AnswerEvidenceOriginVCSDiff:
		ref.Repo = dims["repo"]
		ref.Commit = dims["commit"]
		ref.Range = firstNonEmptyString(dims["commit_range"], dims["range"])
		ref.Pathspec = firstNonEmptyString(dims["pathspec"], dims["diff_path"], dims["window_path"])
	case AnswerEvidenceOriginRuntimeArtifact:
		ref.ArtifactID = firstNonEmptyString(dims["artifact_id"], dims["trace_window"], dims["scope"])
		ref.ArtifactKind = firstNonEmptyString(dims["artifact_kind"], dims["origin"], "runtime_artifact")
		ref.Path = firstNonEmptyString(dims["path"], dims["artifact_path"])
	case AnswerEvidenceOriginCommandMeasurement:
		ref.Command = dims["command"]
	case AnswerEvidenceOriginCrossRepoIndex:
		ref.Repo = dims["repo"]
		ref.Path = firstNonEmptyString(dims["path"], dims["scope"])
	case AnswerEvidenceOriginExternalDocument:
		ref.ResourceURI = firstNonEmptyString(dims["source_ref"], dims["resource_uri"], dims["scope"])
	case AnswerEvidenceOriginWebPage:
		ref.URL = firstNonEmptyString(dims["url"], dims["source_ref"], dims["scope"])
		ref.FetchedAt = dims["fetched_at"]
	case AnswerEvidenceOriginMCPResource:
		ref.Server = dims["server"]
		ref.ResourceURI = firstNonEmptyString(dims["resource_uri"], dims["source_ref"], dims["scope"])
	case AnswerEvidenceOriginConnectorResource:
		ref.Connector = dims["connector"]
		ref.ResourceURI = firstNonEmptyString(dims["resource_uri"], dims["source_ref"], dims["scope"])
	}
	return ref
}

func observationSpanForAggregateFact(dims map[string]string) ObservationSpan {
	if len(dims) == 0 {
		return ObservationSpan{}
	}
	span := ObservationSpan{
		LineStart:   firstNonNegativeIntDim(dims, "line_start", "line"),
		LineEnd:     firstNonNegativeIntDim(dims, "line_end"),
		OldLine:     firstNonNegativeIntDim(dims, "old_line"),
		NewLine:     firstNonNegativeIntDim(dims, "new_line"),
		Paragraph:   firstNonNegativeIntDim(dims, "paragraph"),
		Row:         firstNonNegativeIntDim(dims, "row"),
		TextStart:   firstNonNegativeIntDim(dims, "text_start"),
		TextEnd:     firstNonNegativeIntDim(dims, "text_end"),
		StartTs:     firstFloatDim(dims, "start_ts", "time_start"),
		EndTs:       firstFloatDim(dims, "end_ts", "time_end"),
		StartTsMs:   firstFloatDim(dims, "start_ts_ms", "start_ms"),
		EndTsMs:     firstFloatDim(dims, "end_ts_ms", "end_ms"),
		HunkHeader:  strings.TrimSpace(dims["hunk_header"]),
		Selector:    strings.TrimSpace(dims["selector"]),
		JSONPointer: strings.TrimSpace(dims["json_pointer"]),
	}
	if span.LineEnd == 0 && span.LineStart > 0 {
		span.LineEnd = span.LineStart
	}
	return span
}

func firstNonNegativeIntDim(dims map[string]string, keys ...string) int {
	for _, key := range keys {
		raw := strings.TrimSpace(dims[key])
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err == nil && n >= 0 {
			return n
		}
	}
	return 0
}

func firstFloatDim(dims map[string]string, keys ...string) float64 {
	for _, key := range keys {
		raw := strings.TrimSpace(dims[key])
		if raw == "" {
			continue
		}
		n, err := strconv.ParseFloat(raw, 64)
		if err == nil {
			return n
		}
	}
	return 0
}

func sourceRefForToolResult(origin AnswerEvidenceOrigin, result ToolResult, index int, banners []map[string]string, command string) ObservationSourceRef {
	ref := ObservationSourceRef{
		Kind:       ObservationSourceKindForOrigin(origin),
		ToolCallID: fmt.Sprintf("%s[%d]", strings.TrimSpace(result.ToolName), index),
		RawRef:     strings.TrimSpace(result.RawRef),
		PayloadRef: strings.TrimSpace(result.RawRef),
	}
	switch origin {
	case AnswerEvidenceOriginVCSMetadata, AnswerEvidenceOriginVCSDiff:
		ref.Repo = firstBannerValue(banners, "repo", "repo_path", "path")
		ref.Commit = firstBannerValue(banners, "commit")
		ref.Range = firstBannerValue(banners, "commit_range", "range", "ref")
		ref.Pathspec = firstBannerValue(banners, "pathspec", "diff_path", "window_path")
		if ref.Pathspec == "" && result.ToolName == "git_show" {
			ref.Pathspec = firstBannerValue(banners, "path")
		}
		if result.ToolName == "git_show" && ref.Commit == "" {
			ref.Commit = firstBannerValue(banners, "ref")
		}
		if result.ToolName == "git_history_search" {
			ref.Range = compactToolResultRange(
				firstBannerValue(banners, "order"),
				firstBannerValue(banners, "window_count"),
			)
		}
		if result.ToolName == "git_log" {
			ref.Range = compactGitLogToolResultRange(
				firstBannerValue(banners, "ref"),
				firstBannerValue(banners, "count"),
				firstBannerValue(banners, "first_parent"),
				firstBannerValue(banners, "merges_only"),
				firstBannerValue(banners, "no_merges"),
			)
		}
	case AnswerEvidenceOriginCommandMeasurement:
		ref.Command = command
	case AnswerEvidenceOriginRuntimeArtifact:
		ref.Path = firstBannerValue(banners, "path", "artifact_path")
		ref.ArtifactID = firstNonEmptyString(firstBannerValue(banners, "artifact_id"), firstBannerValue(banners, "source"), "trace_query")
		ref.ArtifactKind = firstNonEmptyString(firstBannerValue(banners, "artifact_kind"), "runtime_artifact")
		ref.PayloadRef = firstNonEmptyString(firstBannerValue(banners, "payload_ref", "blob_ref", "raw_ref"), ref.PayloadRef)
		ref.RowSetRef = firstBannerValue(banners, "row_set_ref")
		ref.PageRef = firstBannerValue(banners, "page_ref")
		ref.RawRef = firstNonEmptyString(firstBannerValue(banners, "raw_ref"), ref.RawRef, ref.PayloadRef, ref.RowSetRef)
	}
	if ref.Command == "" && result.ToolName == "exec_command" {
		ref.Command = command
	}
	return ref
}

func spanForToolResult(banners []map[string]string) ObservationSpan {
	return ObservationSpan{
		LineStart: parseFirstBannerInt(banners, "line_start", "start_line"),
		LineEnd:   parseFirstBannerInt(banners, "line_end", "end_line"),
		StartTs:   parseFirstBannerFloat(banners, "start_ts", "time_start"),
		EndTs:     parseFirstBannerFloat(banners, "end_ts", "time_end"),
		StartTsMs: parseFirstBannerFloat(banners, "start_ts_ms", "time_start_ms"),
		EndTsMs:   parseFirstBannerFloat(banners, "end_ts_ms", "time_end_ms"),
	}
}

func parseFirstBannerInt(banners []map[string]string, keys ...string) int {
	raw := firstBannerValue(banners, keys...)
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0
	}
	return n
}

func parseFirstBannerFloat(banners []map[string]string, keys ...string) float64 {
	raw := firstBannerValue(banners, keys...)
	if raw == "" {
		return 0
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0
	}
	return n
}

func compactGitLogToolResultRange(ref, count, firstParent, mergesOnly, noMerges string) string {
	var parts []string
	appendPart := func(key, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		parts = append(parts, key+"="+value)
	}
	appendBool := func(key, value string) {
		if strings.EqualFold(strings.TrimSpace(value), "true") {
			parts = append(parts, key+"=true")
		}
	}
	appendPart("ref", ref)
	appendPart("count", count)
	appendBool("first_parent", firstParent)
	appendBool("merges_only", mergesOnly)
	appendBool("no_merges", noMerges)
	return strings.Join(parts, " ")
}

// FormatObservationSourceRef renders an origin-specific source address for
// downstream prompts. It deliberately labels every field so external payloads
// are not mistaken for current-source file:line citations.
func FormatObservationSourceRef(ref ObservationSourceRef, maxValueLen int) string {
	return formatObservationSourceRef(ref, "", maxValueLen)
}

// formatObservationSourceRef is the one writer of a source reference's pipe
// form. queryRecord, when set, names the query record (AnswerRequestIdentity)
// a row without an observation id left its stored record to.
func formatObservationSourceRef(ref ObservationSourceRef, queryRecord string, maxValueLen int) string {
	parts := make([]string, 0, 8)
	if ref.TraceExcerptScope != nil {
		// Keep the coordinate domain before bounded optional identifiers;
		// capture identity never changes preview lines into physical lines.
		s := ref.TraceExcerptScope
		parts = append(parts, fmt.Sprintf("parent-preview lines %d-%d (not physical source lines); bytes [%d,%d)", s.LineStart, s.LineEnd, s.ByteStart, s.ByteEnd))
	}
	if ref.Kind != ObservationSourceUnknown {
		parts = append(parts, "kind="+string(ref.Kind))
	}
	appendPart := func(key, value string) {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, key+"="+clampObservationSourceRefValue(value, maxValueLen))
		}
	}
	appendPart("repo", ref.Repo)
	appendPart("path", ref.Path)
	appendPart("commit", ref.Commit)
	appendPart("range", ref.Range)
	appendPart("pathspec", ref.Pathspec)
	appendPart("command", ref.Command)
	appendPart("tool_call_id", ref.ToolCallID)
	if queryRecord != "" {
		parts = append(parts, "query_record="+queryRecord)
	}
	appendPart("payload_ref", ref.PayloadRef)
	appendPart("row_set_ref", ref.RowSetRef)
	appendPart("page_ref", ref.PageRef)
	if raw := strings.TrimSpace(ref.RawRef); raw != "" &&
		raw != strings.TrimSpace(ref.PayloadRef) &&
		raw != strings.TrimSpace(ref.RowSetRef) &&
		raw != strings.TrimSpace(ref.PageRef) {
		appendPart("raw_ref", raw)
	}
	appendPart("artifact_id", ref.ArtifactID)
	appendPart("artifact_kind", ref.ArtifactKind)
	appendPart("time_domain", ref.TimeDomain)
	appendPart("canonical_time_domain", ref.CanonicalTimeDomain)
	appendPart("clock_alignment", ref.ClockAlignment)
	if ref.ClockCalibrated {
		appendPart("clock_calibrated", "true")
	}
	if ref.ClockOffsetSec != nil {
		appendPart("clock_offset_sec", strconv.FormatFloat(*ref.ClockOffsetSec, 'g', -1, 64))
	}
	if ref.ClockSlope != nil {
		appendPart("clock_slope", strconv.FormatFloat(*ref.ClockSlope, 'g', -1, 64))
	}
	appendPart("url", ref.URL)
	appendPart("fetched_at", ref.FetchedAt)
	appendPart("server", ref.Server)
	appendPart("resource_uri", ref.ResourceURI)
	appendPart("mime_type", ref.MIMEType)
	appendPart("connector", ref.Connector)
	if len(parts) == 0 {
		return "unknown"
	}
	return strings.Join(parts, " | ")
}

func clampObservationSourceRefValue(value string, max int) string {
	value = strings.TrimSpace(value)
	if max <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return strings.TrimSpace(string(runes[:max])) + "...[truncated]"
}

func compactToolResultRange(order, count string) string {
	order = strings.TrimSpace(order)
	count = strings.TrimSpace(count)
	switch {
	case order != "" && count != "":
		return fmt.Sprintf("order=%s window_count=%s", order, count)
	case order != "":
		return "order=" + order
	case count != "":
		return "window_count=" + count
	default:
		return ""
	}
}

func toolResultClaimKey(result ToolResult, banners []map[string]string) string {
	return firstNonEmptyString(
		firstBannerValue(banners, "target", "query", "contains", "ref", "pathspec", "diff_path", "window_path"),
		strings.TrimSpace(result.ToolName),
	)
}

func toolResultResultCount(summary string, banners []map[string]string) *int {
	for _, raw := range []string{
		firstKeyValueLine(summary, "answer_count"),
		firstKeyValueLine(summary, "result_count"),
		firstBannerValue(banners, "answer_count", "result_count"),
	} {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err == nil && n >= 0 {
			return &n
		}
	}
	return nil
}

func firstKeyValueLine(summary, key string) string {
	prefix := strings.ToLower(strings.TrimSpace(key)) + "="
	for _, line := range strings.Split(summary, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, prefix) {
			return strings.TrimSpace(trimmed[len(prefix):])
		}
	}
	return ""
}

func firstBannerValue(banners []map[string]string, keys ...string) string {
	for _, banner := range banners {
		for _, key := range keys {
			if value := strings.TrimSpace(banner[strings.ToLower(strings.TrimSpace(key))]); value != "" {
				return value
			}
		}
	}
	return ""
}

func toolResultEvidenceOrigins(result ToolResult) []AnswerEvidenceOrigin {
	seen := map[AnswerEvidenceOrigin]bool{}
	var out []AnswerEvidenceOrigin
	add := func(origin AnswerEvidenceOrigin) {
		if origin == AnswerEvidenceOriginUnknown || !origin.IsValid() || seen[origin] {
			return
		}
		seen[origin] = true
		out = append(out, origin)
	}
	for _, kv := range toolResultBanners(result.Summary) {
		for _, key := range []string{"origin", "evidence_origin", "secondary_origin", "diff_origin", "proof_source", "tool", "source", "measurement_kind", "measurement_origin"} {
			answerEvidenceOriginFromStructuredToken(kv[key], add)
		}
	}
	return out
}

func toolResultCommandLine(summary string) string {
	for _, line := range strings.Split(summary, "\n") {
		line = strings.TrimSpace(line)
		const prefix = "[exec_command: $ "
		if strings.HasPrefix(line, prefix) && strings.HasSuffix(line, "]") {
			return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, prefix), "]"))
		}
	}
	return ""
}

func toolResultBanners(summary string) []map[string]string {
	var out []map[string]string
	for _, line := range strings.Split(summary, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") || !strings.HasSuffix(line, "]") {
			continue
		}
		body := strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
		colon := strings.Index(body, ":")
		if colon < 0 {
			continue
		}
		fields := strings.Fields(strings.TrimSpace(body[colon+1:]))
		kv := map[string]string{}
		for _, field := range fields {
			k, v, ok := strings.Cut(field, "=")
			if !ok {
				continue
			}
			kv[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
		if len(kv) > 0 {
			out = append(out, kv)
		}
	}
	return out
}

func logFrameRawRefs(frames []LogFrame) []string {
	out := make([]string, 0, len(frames))
	for _, frame := range frames {
		if raw := strings.TrimSpace(frame.Raw); raw != "" {
			out = append(out, raw)
			continue
		}
		if frame.File != "" && frame.Line > 0 {
			out = append(out, fmt.Sprintf("%s:%d", frame.File, frame.Line))
		}
	}
	return out
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func firstPositiveInt(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func firstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return strings.TrimSpace(s)
}

func firstNonBannerLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			continue
		}
		if toolResultExactDetailLine(line) {
			continue
		}
		return line
	}
	return firstLine(s)
}

func toolResultRichNotes(summary string) []string {
	const maxNotes = 16
	var out []string
	for _, line := range strings.Split(summary, "\n") {
		line = strings.TrimSpace(line)
		if !toolResultExactDetailLine(line) {
			continue
		}
		out = appendUniqueObservationString(out, line)
		if len(out) >= maxNotes {
			break
		}
	}
	return out
}

func toolResultExactDetailLine(line string) bool {
	line = strings.TrimSpace(line)
	return strings.HasPrefix(line, "exact_changed_paths:") ||
		strings.HasPrefix(line, "exact_path ") ||
		strings.HasPrefix(line, "exact_path_")
}

func clippedObservationExcerpt(s string) string {
	const max = 600
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "...[truncated]"
}

func aggregateFactObservationRichNotes(fact AnswerAggregateFact) []string {
	return cloneStringSlice(fact.Members)
}

func cloneStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}
