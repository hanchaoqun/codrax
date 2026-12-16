package types

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/threadidentity"
)

// AnalysisIR is the sole structured output of the analyze stage under the
// Analyzer v3 design. It is a single source of truth for everything the
// downstream pipeline needs to know about the user's request: intent and
// scenario classification, a canonical term graph, a task DAG, a falsifiable
// hypothesis set, a multi-dimensional risk matrix, an evidence plan, and a
// machine-checkable answer contract.
//
// Design invariants:
//
//  1. Analyzer is the *only* writer. Other stages may mutate
//     HypothesisSet[*].Status and TaskGraph.Nodes[*] execution state via
//     dedicated APIs but must not rewrite the structural fields.
//  2. Every non-probe TaskNode must bind at least one Hypothesis.
//  3. TaskGraph must be a well-formed DAG whose hard dependencies are
//     satisfiable — enforced by the analyzer quality gate, not by consumers.
//
// The deterministic pipeline that fills every field on this struct
// — normalizer, scenario compiler, hypothesis planner, risk
// evaluator, counterfactual expander, quality gate — lives under
// internal/analysis/ and is orchestrated from internal/agent/
// analyzer.go:buildAnalysisIR.
type AnalysisIR struct {
	Version        string         `json:"version"`
	TraceID        string         `json:"trace_id,omitempty"`
	RequestModel   RequestModel   `json:"request_model"`
	TaskGraph      TaskGraph      `json:"task_graph"`
	EvidencePlan   EvidencePlan   `json:"evidence_plan"`
	AnswerContract AnswerContract `json:"answer_contract"`
	HypothesisSet  []Hypothesis   `json:"hypothesis_set,omitempty"`
	QualityGate    GateReport     `json:"quality_gate"`
}

// AnalysisIRVersion is the current schema version string. Bump on any
// breaking change to the wire format so downstream consumers can refuse
// to parse IRs they do not understand.
const AnalysisIRVersion = "v19"

// ── RequestModel ────────────────────────────────────────────────────────

type RequestModel struct {
	// runtimeMaterialDomain is a detached current-context applicability hint.
	// It is rebuilt from current runtime receipts, never serialized as evidence.
	runtimeMaterialDomain bool
	// Current-turn route optionality is operational metadata, not an
	// analyzer declaration or an evidence permission. Never serialize it.
	runtimeOptionalSourceRoute bool
	RawRequest                 string `json:"raw_request"`
	// ToolDocumentationRequest selects static host-tool documentation without
	// reclassifying source/runtime facts or granting evidence authority.
	ToolDocumentationRequest *ToolDocumentationRequest `json:"tool_documentation_request,omitempty"`
	// UserPinnedFiles is the deterministic @path pin list injected by
	// the analyzer's post-processing from AgentContext (PIB-5c) —
	// NEVER decoded from the LLM emission, so the R2' schema-sync
	// obligation does not apply and hard gates may key on it as a
	// precise signal (len > 0 ⇒ the user explicitly named these
	// files; forced-read coverage applies).
	UserPinnedFiles []string `json:"user_pinned_files,omitempty"`
	Language        string   `json:"language"`
	Intent          Intent   `json:"intent"`
	Scenario        Scenario `json:"scenario"`
	// ChitchatReply carries the ANALYZER-authored greeting reply for
	// Scenario==ScenarioChitchat — model-owned content the system
	// renders verbatim (never system-authored), letting the read
	// pipeline short-circuit after analyze with zero extra LLM calls.
	// Empty on every other scenario. Chitchat WITH an empty reply is
	// a degenerate emission: the pipeline proceeds normally
	// (fail-open to full analysis, never a stranded turn).
	ChitchatReply string      `json:"chitchat_reply,omitempty"`
	Complexity    Complexity  `json:"complexity"`
	TermGraph     TermGraph   `json:"term_graph"`
	Ambiguities   []Ambiguity `json:"ambiguities,omitempty"`
	RiskMatrix    RiskMatrix  `json:"risk_matrix"`

	// IntentConfidence / ComplexityConfidence / KindConfidence are
	// LLM-emitted certainty scores in [0.0, 1.0] for each
	// classification dimension. Zero = "no opinion" (unusual — the
	// schema asks the LLM to rate explicitly). Downstream consumers
	// gate aggressive narrowing on confidence (e.g. the explorer's
	// tightenDeclarativeFrontier only fires when KindConfidence ≥
	// 0.7) so a hesitant classification cannot over-narrow the read
	// set. (Pre-PR5 a fourth ShapeConfidence rode alongside; it was
	// retired with AnswerShape.)
	IntentConfidence     float64 `json:"intent_confidence,omitempty"`
	ComplexityConfidence float64 `json:"complexity_confidence,omitempty"`
	KindConfidence       float64 `json:"kind_confidence,omitempty"`

	// Predicates carries the LLM's semantic self-assessment of the
	// question along axes that the prose-cue tables used to detect
	// (count question, scalar answer, cross-component, …). Replaces
	// language-specific keyword tables with cross-language LLM judgement.
	// Schema requires every field present (true or false) so a missing
	// field is a fail-loud signal, not a silent false.
	Predicates SemanticPredicates `json:"predicates"`

	// DiagnosticProfile is the analyzer LLM's second typed
	// diagnostic-intent lane. Predicates.IsDiagnosticQuestion remains
	// the broad "is this a diagnosis?" bit; this profile splits the
	// cases that previously collapsed when the LLM picked the wrong
	// broad predicate: current-risk checks, historical regression
	// checks, and current-version verification. Downstream routing
	// consumes this profile as a typed safety net and never scans raw
	// request text for diagnostic keywords.
	DiagnosticProfile DiagnosticIntentProfile `json:"diagnostic_profile,omitempty"`

	// ArtifactObservationProfile is system-derived from log / trace
	// triage bundles after emit_analysis. It preserves non-exception
	// observations (retry loops, line-mapping drift, topic mismatch,
	// performance symptoms, etc.) as typed facts that TaskGraph and
	// finalizer prompts can consume without treating unknown_chunks or
	// raw trace prose as authority. Empty when no structured artifact
	// observation exists.
	ArtifactObservationProfile *ArtifactObservationProfile `json:"artifact_observation_profile,omitempty"`

	// ReferencedArtifactLines are artifact-local line coordinates the
	// QUESTION itself references (e.g. "日志第 3 行" / "trace line 5").
	// Declared by the analyzer as typed classification output — the
	// system never scans request prose for line numbers. Downstream
	// answer-surface guidance uses them to keep the user's coordinate
	// anchored in the answer, distinct from repository citations.
	ReferencedArtifactLines []ArtifactLineRef `json:"referenced_artifact_lines,omitempty"`

	// ConversationReferenceProfile is the analyzer LLM's typed
	// resolution of current-turn references to prior conversation. It
	// lets non-observation follow-up questions carry resolved subjects
	// to search hints and exact-resolution contracts without pretending
	// those subjects were verbatim in the current request.
	ConversationReferenceProfile *ConversationReferenceProfile `json:"conversation_reference_profile,omitempty"`

	// SourceScopeProfile is the analyzer LLM's typed answer-scope lane for
	// repo paths: production code by default, tests/docs/fixtures/examples
	// only when the user asked for them as principal evidence. Path roles
	// are classified deterministically elsewhere; this profile carries user
	// intent so rankers do not keyword-match prose like "test".
	SourceScopeProfile *SourceScopeProfile `json:"source_scope_profile,omitempty"`

	// AnswerVisibilityProfile is the analyzer LLM's typed answer-member
	// visibility lane for code-symbol inventory questions. Downstream uses it
	// together with repo graph Exported bits to keep private/internal symbols
	// out of public/exported answer sets without scanning raw request prose.
	AnswerVisibilityProfile *AnswerVisibilityProfile `json:"answer_visibility_profile,omitempty"`

	// SourceInventoryProfile is the analyzer LLM's typed lane for bounded
	// source-code inventories: which structural roles are requested and which
	// parser-proved facets (for example Go `type X string` with a const set)
	// should constrain membership. Downstream hard decisions consume only this
	// profile plus repo-map/AST facts, not raw request text or model prose.
	SourceInventoryProfile *SourceInventoryProfile `json:"source_inventory_profile,omitempty"`

	// CallChainEndpointProfile is the sole ordered source->sink request
	// carrier. Discover preserves an explicit source while leaving a runtime
	// destination unselected; discover_terminal preserves an explicit source
	// while grounded static calls identify a conceptual terminal; discover_path
	// leaves both role-bound endpoint identities to grounded exploration.
	// Analyzer entity/exact-target arrays remain identity sets and must never be
	// interpreted as directional by downstream hard gates.
	CallChainEndpointProfile *CallChainEndpointProfile `json:"call_chain_endpoint_profile,omitempty"`

	// ChangeImpactProfile is the analyzer LLM's typed lane for
	// migration / affected-site questions: "which files/sites would
	// need changes if target X changed shape". Downstream planners use
	// it to preserve heterogeneous principal evidence (definition,
	// assignment, read, guard, call, validation, serialization, etc.)
	// instead of narrowing the answer to one dominant claim form.
	ChangeImpactProfile *ChangeImpactProfile `json:"change_impact_profile,omitempty"`

	// FieldValueProfile is the analyzer LLM's typed lane for requests that
	// ask about a field/member/config surface being set to an exact literal
	// value, especially scalar/count questions such as "how many production
	// sites set Foo.Bar=false". Downstream hard gates consume only this typed
	// carrier, not RawRequest/keyword scans.
	FieldValueProfile *FieldValueLookupProfile `json:"field_value_profile,omitempty"`

	// RuntimeArtifactValueProfile is the analyzer LLM's typed lane for exact
	// values observed in an attached log/trace/perf artifact. It is separate
	// from FieldValueProfile because artifact-derived values are supported by
	// artifact refs / observation refs, not by a verbatim current-request
	// source_quote or owner-qualified source member. Downstream hard gates must
	// still verify the value against typed runtime observations before treating
	// it as factual.
	RuntimeArtifactValueProfile *RuntimeArtifactValueProfile `json:"artifact_value_profile,omitempty"`

	// RuntimeArtifactScopeProfile is the analyzer's required typed distinction
	// between the user's requested artifact universe and model-authored
	// trace/log query windows. Exact current-request quote validation is
	// performed before full-artifact or explicit-window values may become
	// deterministic routing authority.
	RuntimeArtifactScopeProfile *RuntimeArtifactScopeProfile `json:"runtime_artifact_scope_profile,omitempty"`
	NativeFrameSelection        *NativeFrameSelection        `json:"-"`
	// RuntimeArtifactWorkProfile preserves an explicit per-specification artifact
	// work budget independently of answer cardinality and code-path selection.
	RuntimeArtifactWorkProfile *RuntimeArtifactWorkProfile `json:"runtime_artifact_work_profile,omitempty"`

	// RuntimeTargets is the analyzer/tool typed lane for runtime artifact
	// targets such as trace process IDs, thread IDs, and thread labels. Unlike
	// AnalyzerHints entity strings, this field is already structured and may be
	// consumed by trace tools to preserve target filters across follow-up calls.
	// Producers must not derive it by scanning arbitrary answer prose.
	RuntimeTargets       []RuntimeTarget       `json:"runtime_targets,omitempty"`
	RuntimeThreadLookups []RuntimeThreadLookup `json:"runtime_thread_lookups,omitempty"`

	// RuntimeTargetProfile declares whether the current runtime-artifact
	// request names a process/thread identity at all. It prevents absence of
	// RuntimeTargets from being reinterpreted through analyzer entity strings
	// or a model-selected exploration cursor.
	RuntimeTargetProfile *RuntimeTargetProfile `json:"runtime_target_profile,omitempty"`

	// RuntimeQuestionProfile declares whether the runtime request asks for a
	// bounded set of observed facts, a causal diagnosis, a relation analysis,
	// or a system overview. It is independent of the artifact's time/range and
	// target identity. Downstream report gates consume this typed declaration
	// instead of trying to infer answer breadth from unstable intent/scenario
	// combinations or from request/model prose.
	RuntimeQuestionProfile *RuntimeQuestionProfile `json:"runtime_question_profile,omitempty"`

	// HistorySelectionProfile declares which position(s) in an ordered VCS
	// history result the user selected and which typed commit universe applies.
	// It is orthogonal to history evidence origin and requested output shape.
	// Consumers conjoin it with tool-carried query order/filter fields; they do
	// not scan request or answer prose to recover latest/earliest/top-N intent.
	HistorySelectionProfile *HistorySelectionProfile `json:"history_selection_profile,omitempty"`

	// AnswerExclusionPolicy is the analyzer LLM's typed lane for user-stated
	// candidate categories that must stay out of the principal answer rows.
	// Downstream hard gates consume only this policy plus answer-row
	// candidate_role annotations, not RawRequest or final-answer prose.
	AnswerExclusionPolicy *AnswerExclusionPolicy `json:"answer_exclusion_policy,omitempty"`

	// AnswerRoleProfile is the analyzer LLM's typed lane for positive
	// role-binding constraints on exact answer rows. Examples include a
	// requested budget cap, attempt counter, guard condition, tool name,
	// import path, route, config key, commit hash, or literal value. Downstream
	// gates compare this profile with answer-row candidate_role annotations;
	// they do not infer the role from RawRequest or rendered prose.
	AnswerRoleProfile *AnswerRoleProfile `json:"answer_role_profile,omitempty"`

	// ErrorGranularityProfile is the analyzer LLM's typed lane for
	// questions that ask how failures are scoped: per item/record, whole
	// batch/call, partial success, fail-fast, or error collection. Downstream
	// stages use it to require a canonical decision-block verdict enum instead
	// of relying on natural-language synonyms in the answer.
	ErrorGranularityProfile *ErrorGranularityProfile `json:"error_granularity_profile,omitempty"`

	// RequestedAnswerDimensions is the analyzer LLM's soft typed lane for
	// visible answer dimensions explicitly requested by the current user
	// question, for example "diff 线索", "当前关键代码", "作用", and "影响".
	// It guides final-answer presentation only. A provenance-validated,
	// required role=diagram dimension may independently confirm that a visual
	// is required, but it never becomes a hard evidence origin and never
	// authorizes relations, facts, conclusions, or deterministic replacement of
	// model-authored content.
	RequestedAnswerDimensions *RequestedAnswerDimensionProfile `json:"requested_answer_dimensions,omitempty"`

	// CurrentSourceObligationSignals records source-lane obligations that were
	// present in structured analyzer output but could not survive soft display
	// profile provenance normalization. This prevents runtime/log/trace turns
	// from collapsing to external-only completion just because a display label
	// was dropped. The signal stores only typed role/reason metadata; raw user
	// wording and model rationale are not consumed for hard routing.
	CurrentSourceObligationSignals []CurrentSourceObligationSignal `json:"current_source_obligation_signals,omitempty"`

	// CurrentSourceExplanationProfile is the analyzer LLM's soft typed lane
	// for mixed external-observation + current-checkout questions. It says the
	// answer should relate non-current evidence such as logs, traces, git,
	// command output, MCP/web/connector data, or external docs back to current
	// source. It is an evidence-lane routing hint, not a display dimension and
	// not permission for deterministic answer replacement.
	CurrentSourceExplanationProfile *CurrentSourceExplanationProfile `json:"current_source_explanation_profile,omitempty"`

	// ExternalObservationPolicy is the analyzer's typed source-scope decision
	// for non-current observations. Default / omitted means external
	// observations are analyzed together with current source. Only an anchored
	// exclude policy may suppress the current-source lane.
	ExternalObservationPolicy *ExternalObservationPolicy `json:"external_observation_policy,omitempty"`

	// SubTopics lists independently-answerable sub-topics detected by
	// the analyzer. When non-empty, the compiler generates one evidence
	// DAG node per sub-topic. Empty for single-topic questions.
	SubTopics []SubTopic `json:"sub_topics,omitempty"`

	// AnalyzerHints captures the raw LLM-extracted hints from the
	// analyze stage's structured output. Intent/Scenario/Complexity
	// above are typed, mapped, and sometimes lossy projections of the
	// same LLM output; AnalyzerHints preserves the verbatim strings so
	// explorer/finalizer can read them without going back to the legacy
	// TaskItem fields. This field is the downstream read surface — not
	// a "sidecar" — because v3 Intent has fewer distinct values than
	// the LLM's question_kind enum (e.g. both "registration" and
	// "enumeration" collapse to IntentEnumerate), so the mapped form
	// is not a lossless substitute for the raw LLM string.
	AnalyzerHints AnalyzerHints `json:"analyzer_hints"`

	// AnswerSubject classifies what kind of source-code literal the
	// answer should be (skill name, agent name, config key, return
	// value, ...). Used by the chain ranker to prefer chains whose
	// terminal token matches the expected subject kind, by the
	// shape reconciler to swap config_value→value when the subject
	// is a Go-literal rather than a YAML key, and by the retry-hint
	// renderer's RebindSubject directive. Either filled by the LLM
	// via emit_analysis.answer_subject or derived deterministically
	// by analyzer_intent.go::inferAnswerSubject when the LLM left
	// the field zero. Zero-value (Kind=SubjectUnknown) is safe and
	// degrades gracefully to the pre-CGEC behaviour.
	AnswerSubject AnswerSubject `json:"answer_subject"`

	// PredicateAxis captures the action verb of the user's question
	// ("how does X CALL Y" → AxisCall; "how is X REGISTERED" →
	// AxisRegister). Orthogonal to AnswerSubject: subject asks
	// "what kind of token is the answer?"; axis asks "what
	// action-direction is the question about?". Used by the
	// evidence ranker to bias items whose AnchorKind matches the
	// axis (AxisCall × AnchorCall → 1.5x; AxisCall × AnchorDefinition
	// → 0.7x). Emitted through the schema-validated analyzer contract;
	// zero-value (AxisUnknown) is the required explicit sentinel that
	// disables the axis boost and preserves historical ranking for
	// questions without a clear action relation.
	PredicateAxis PredicateAxis `json:"predicate_axis,omitempty"`

	// DiagramHint is the analyzer LLM's optional suggestion for the
	// kind of structural diagram that would best communicate the
	// answer. The deterministic analyzer compiler reconciles this hint
	// with the resolved shape, predicate axis, intent, cross-component
	// signals, and log-triage data to derive AnswerContract.Diagram.
	DiagramHint *DiagramHint `json:"diagram_hint,omitempty"`

	// EnumerationBoundary is the analyzer LLM's request-grounded hint
	// that the user explicitly asked for a bounded set size ("the 7
	// checks", "the first 3 handlers", "top 5 stages"). The system
	// validates SourceQuote against RawRequest before downstream stages
	// use it, so this remains an LLM recommendation rather than an
	// authority lane.
	EnumerationBoundary *RequestedEnumerationBoundary `json:"enumeration_boundary,omitempty"`

	// CompletenessObligation (Plan E, 2026-05-02) captures the
	// analyzer's finding that the user asked for an EXHAUSTIVE
	// answer. Trigger: a verbatim phrase from the question that
	// signals universal coverage ("all the X" / "every X" / "complete
	// list" / "exhaustive"). When Required=true, downstream gates
	// refuse premature emit_investigation_complete (G1) and reject
	// completeness=lower_bound on the answer slate (G2). Honest
	// fallback: completeness=unknown when the investigation
	// legitimately cannot determine the full set. Distinct from
	// EnumerationBoundary which carries a count; this carries a
	// completeness demand without a count.
	CompletenessObligation *CompletenessObligation `json:"completeness_obligation,omitempty"`

	// Buckets (Plan E, 2026-05-02) lists user-named partitions of
	// the answer. Triggered by questions that explicitly carve the
	// response into labeled groups ("X for A, Y for B" / "分别列出
	// A 和 B 的 ..." / "compare A vs B"). Each bucket's Label is
	// verbatim from RawRequest; downstream rendering reuses the
	// labels as section headers so the user's mental partition
	// survives end-to-end. The bucket-alignment gate (G3) verifies
	// that the rendered answer's per-bucket items are disjoint
	// across siblings.
	//
	// SubTopics is the analyzer's existing "I split this into N
	// independent topics" surface; Buckets is the stronger claim
	// "the user PARTITIONED the answer along these N specific named
	// groups". A multi-topic question can have SubTopics without
	// Buckets (the LLM split topics for investigation parallelism
	// but the user didn't impose a partition). A bucket-partitioned
	// question always has both: each Bucket maps 1:1 to one or more
	// SubTopics by entity overlap.
	Buckets []QuestionBucket `json:"buckets,omitempty"`

	// LogTriage / PerfTrace are NOT emitted by the analyzer LLM. They
	// are bundle pointers that buildAnalysisIR attaches AFTER
	// log/perf-triage validation, exposed here so downstream
	// sub-packages (compiler / hdp / gate / criterion / request_traits)
	// can read multi-frame artifact evidence without re-threading
	// bundle pointers through every signature.
	//
	// The fields are excluded from JSON serialisation (`json:"-"`) to
	// preserve the LLM-emit contract on the wire — these are
	// system-derived attachments, not part of what emit_analysis
	// returned. nil when the user did not attach --log / --htrace /
	// --atrace.
	//
	// Read by: IsScalarSourceLiteralLookup (multi-frame artifact
	// evidence reverses the role-locate scalar short-circuit), and
	// any future cross-package decider that needs to disambiguate
	// "single literal answer" from "multi-step mechanism" using the
	// objective artifact context the user supplied.
	LogTriage *LogBundle  `json:"-"`
	PerfTrace *PerfBundle `json:"-"`
}

// AnswerSubjectKind enumerates the distinct kinds of source-code
// literals an answer can resolve to. The chain ranker, shape
// reconciler, and retry-hint renderer all dispatch on this enum so
// the LLM's "what kind of token am I looking for" intuition is
// represented as a typed value rather than as English prose in
// prompts.
//
// Add new kinds here when a real bug surfaces a missing one — do
// not pre-populate speculative kinds. Each kind that callers can
// rely on has a corresponding judge in
// internal/analysis/subject/taxonomy.go that scores tokens against
// it. SubjectUnknown is the explicit "I don't know" sentinel and
// is the zero value.
type AnswerSubjectKind string

const (
	SubjectUnknown       AnswerSubjectKind = ""
	SubjectFunctionName  AnswerSubjectKind = "function_name"
	SubjectTypeName      AnswerSubjectKind = "type_name"
	SubjectHandlerRoute  AnswerSubjectKind = "handler_route"
	SubjectConfigKey     AnswerSubjectKind = "config_key"
	SubjectReturnValue   AnswerSubjectKind = "return_value"
	SubjectFilePath      AnswerSubjectKind = "file_path"
	SubjectStringLiteral AnswerSubjectKind = "string_literal"
	SubjectNumeric       AnswerSubjectKind = "numeric"
	SubjectEnumValue     AnswerSubjectKind = "enum_value"
	SubjectStructField   AnswerSubjectKind = "struct_field"
	SubjectInterface     AnswerSubjectKind = "interface_name"
	SubjectGeneric       AnswerSubjectKind = "generic"
)

// AllAnswerSubjectKinds returns every declared kind in declaration
// order. The emit_analysis schema enum and the gate's
// criterion_resolvable check both consume this list so adding a new
// constant above is a single source of truth.
func AllAnswerSubjectKinds() []AnswerSubjectKind {
	return []AnswerSubjectKind{
		SubjectUnknown,
		SubjectFunctionName,
		SubjectTypeName,
		SubjectHandlerRoute,
		SubjectConfigKey,
		SubjectReturnValue,
		SubjectFilePath,
		SubjectStringLiteral,
		SubjectNumeric,
		SubjectEnumValue,
		SubjectStructField,
		SubjectInterface,
		SubjectGeneric,
	}
}

// IsValid returns true when k is one of the declared constants.
// SubjectUnknown is treated as valid because the zero value is the
// explicit "no classification yet" state.
func (k AnswerSubjectKind) IsValid() bool {
	for _, declared := range AllAnswerSubjectKinds() {
		if k == declared {
			return true
		}
	}
	return false
}

// AnswerSubject is the classifier the analyzer attaches to each
// RequestModel. EntityAxes captures the relational structure of
// the question (e.g. ["agent → skill"] for "what skill does the
// explorer agent use"); the chain ranker uses both Kind and
// EntityAxes to score candidate chains. Confidence is in [0, 1]
// and reflects how sure the producer (LLM or deterministic
// fallback) is about the classification — low-confidence
// classifications get a softer ranker boost.
type AnswerSubject struct {
	Kind       AnswerSubjectKind `json:"kind"`
	EntityAxes []string          `json:"entity_axes,omitempty"`
	Confidence float64           `json:"confidence,omitempty"`
}

// FieldValueLiteralKind classifies the exact literal in a
// FieldValueLookupProfile. It is intentionally small and language-neutral:
// downstream search syntax expands by repository language, while the hard
// signal remains the analyzer-emitted literal value.
type FieldValueLiteralKind string

const (
	FieldValueLiteralUnknown FieldValueLiteralKind = ""
	FieldValueLiteralBool    FieldValueLiteralKind = "bool"
	FieldValueLiteralNil     FieldValueLiteralKind = "nil"
	FieldValueLiteralNumber  FieldValueLiteralKind = "number"
	FieldValueLiteralString  FieldValueLiteralKind = "string"
	FieldValueLiteralEnum    FieldValueLiteralKind = "enum"
)

func AllFieldValueLiteralKinds() []FieldValueLiteralKind {
	return []FieldValueLiteralKind{
		FieldValueLiteralUnknown,
		FieldValueLiteralBool,
		FieldValueLiteralNil,
		FieldValueLiteralNumber,
		FieldValueLiteralString,
		FieldValueLiteralEnum,
	}
}

func (k FieldValueLiteralKind) IsValid() bool {
	for _, declared := range AllFieldValueLiteralKinds() {
		if k == declared {
			return true
		}
	}
	return false
}

// FieldValueLookupProfile is the typed analyzer contract for exact
// field/member literal lookups. SourceQuote is validated by emit_analysis
// against the current request before this reaches downstream consumers.
type FieldValueLookupProfile struct {
	IsFieldValueLookup bool                  `json:"is_field_value_lookup"`
	Target             string                `json:"target,omitempty"`
	Owner              string                `json:"owner,omitempty"`
	Field              string                `json:"field,omitempty"`
	Literal            string                `json:"literal,omitempty"`
	LiteralKind        FieldValueLiteralKind `json:"literal_kind,omitempty"`
	SourceQuote        string                `json:"source_quote,omitempty"`
	Confidence         float64               `json:"confidence,omitempty"`
	Rationale          string                `json:"rationale,omitempty"`
}

func (p *FieldValueLookupProfile) Active() bool {
	if p == nil || !p.IsFieldValueLookup {
		return false
	}
	return strings.TrimSpace(p.Target) != "" &&
		strings.TrimSpace(p.Field) != "" &&
		strings.TrimSpace(p.Literal) != ""
}

type RuntimeArtifactValueProfile struct {
	IsArtifactValueLookup bool                  `json:"is_artifact_value_lookup"`
	Target                string                `json:"target,omitempty"`
	Value                 string                `json:"value,omitempty"`
	Unit                  string                `json:"unit,omitempty"`
	LiteralKind           FieldValueLiteralKind `json:"literal_kind,omitempty"`
	ArtifactRefs          []string              `json:"artifact_refs,omitempty"`
	ObservationRefs       []string              `json:"observation_refs,omitempty"`
	Confidence            float64               `json:"confidence,omitempty"`
	Rationale             string                `json:"rationale,omitempty"`
}

func (p *RuntimeArtifactValueProfile) Active() bool {
	if p == nil || !p.IsArtifactValueLookup {
		return false
	}
	if strings.TrimSpace(p.Value) == "" {
		return false
	}
	return strings.TrimSpace(p.Target) != "" ||
		len(p.ArtifactRefs) > 0 ||
		len(p.ObservationRefs) > 0
}

type RuntimeTargetKind string

const (
	RuntimeTargetKindUnknown RuntimeTargetKind = ""
	RuntimeTargetKindProcess RuntimeTargetKind = "process"
	RuntimeTargetKindThread  RuntimeTargetKind = "thread"
)

type RuntimeTarget struct {
	Kind        RuntimeTargetKind `json:"kind,omitempty"`
	PID         int               `json:"pid,omitempty"`
	Thread      string            `json:"thread,omitempty"`
	Source      string            `json:"source,omitempty"`
	Confidence  float64           `json:"confidence,omitempty"`
	Description string            `json:"description,omitempty"`
}

// RuntimeTargetSourceExplicitToolCall is the typed provenance the trace_query
// tool stamps on RuntimeTargets it records from an explicit tool-call
// pid/thread parameter — the MODEL'S OWN EXPLORATION CURSOR, not what the user
// asked about (see internal/tool/trace_query.go
// traceQueryRecordExplicitRuntimeTarget). It is the single exclusion key every
// user-focus lane filters on: analyzerPinnedFocusThreadPID (soft recovery
// hints) and the B1 anchor election (observationLedgerAnchorUserEntities) both
// reject it. Promoted here so the types-layer ledger carrier and the
// tool-layer recovery lane share ONE source of truth for "this is a cursor,
// not a user entity" (架构红线: model cursor is LLM-driven noise, must not
// drive structural re-root + banner hard short-circuit).
const RuntimeTargetSourceExplicitToolCall = "trace_query_explicit_tool_call"

// RuntimeTargetIsExplorationCursorSource reports whether a RuntimeTarget.Source
// marks the model's exploration cursor (the trace_query explicit tool-call
// lane). User-focus lanes exclude these — the model looking at a thread is not
// the user asking about it.
func RuntimeTargetIsExplorationCursorSource(source string) bool {
	return strings.TrimSpace(source) == RuntimeTargetSourceExplicitToolCall
}

// RuntimeTargetMaxPID is the Linux PID_MAX_LIMIT (2^22) sanity cap for a typed
// runtime-target pid. A value above it is a parse artifact, not a real
// process/thread id — the single shared cap the emit-analysis normalizer, the
// trace_query inheritance lane, and the B1 anchor-election ledger carrier all
// bound against (F4 教义统一).
const RuntimeTargetMaxPID = threadidentity.MaxPID

func NormalizeRuntimeTargetKind(kind RuntimeTargetKind) RuntimeTargetKind {
	switch RuntimeTargetKind(strings.ToLower(strings.TrimSpace(string(kind)))) {
	case RuntimeTargetKindProcess:
		return RuntimeTargetKindProcess
	case RuntimeTargetKindThread:
		return RuntimeTargetKindThread
	default:
		return RuntimeTargetKindUnknown
	}
}

func (t RuntimeTarget) Active() bool {
	return t.PID > 0 || strings.TrimSpace(t.Thread) != ""
}

func ParseFieldValueTarget(target string) (full, owner, field string, ok bool) {
	full = strings.Trim(strings.TrimSpace(target), "`'\"")
	if full == "" || strings.ContainsAny(full, `/\`) {
		return "", "", "", false
	}
	if strings.Contains(full, "..") || strings.HasPrefix(full, ".") || strings.HasSuffix(full, ".") {
		return "", "", "", false
	}
	normalized := strings.NewReplacer("::", ".", "->", ".", "#", ".").Replace(full)
	parts := strings.Split(normalized, ".")
	if len(parts) < 2 {
		return "", "", "", false
	}
	for _, p := range parts {
		if !isFieldValueIdentifier(p) {
			return "", "", "", false
		}
	}
	field = parts[len(parts)-1]
	owner = parts[len(parts)-2]
	if len(owner) < 2 || len(field) < 2 {
		return "", "", "", false
	}
	return full, owner, field, true
}

func isFieldValueIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	first := s[0]
	return first == '_' || (first >= 'A' && first <= 'Z') || (first >= 'a' && first <= 'z')
}

// PredicateAxis enumerates the action-direction axis of the user's
// question. Emitted by the analyzer through a schema-validated enum;
// downstream code must not reconstruct it from raw request or answer
// prose. Paired at the evidence ranker
// with each item's AnchorKind via a static PredicateAxis × AnchorKind
// affinity matrix (see internal/analysis/axis). Zero value
// (AxisUnknown) disables the axis-aware boost and preserves
// historical ranking for questions without a verb cue.
//
// Orthogonal to AnswerSubjectKind: subject asks "what kind of
// token is the answer?"; axis asks "what direction is the
// question about?". Both can coexist: a "what does X.Y() return?"
// question is AnswerSubject=SubjectReturnValue + PredicateAxis=AxisReturn.
//
// Add new axes only when a failing run surfaces a missing one —
// do not pre-populate speculative kinds. Each new constant must be
// paired with at least one AnchorKind affinity entry in
// internal/analysis/axis/matrix.go or the axis is a no-op.
type PredicateAxis string

const (
	AxisUnknown   PredicateAxis = ""
	AxisCall      PredicateAxis = "call"
	AxisRegister  PredicateAxis = "register"
	AxisDefine    PredicateAxis = "define"
	AxisReturn    PredicateAxis = "return"
	AxisConfigure PredicateAxis = "configure"
	AxisCondition PredicateAxis = "condition"
	AxisImplement PredicateAxis = "implement"
	// AxisFlow is the multi-boundary value/state/control transfer axis. It is
	// deliberately distinct from AxisCall: a flow may be realised by calls,
	// callbacks, assignments, and returns, while a call question asks for one
	// invocation relation. The analyzer emits this typed enum; downstream code
	// must not infer it from raw request or answer prose.
	AxisFlow PredicateAxis = "flow"
)

var allPredicateAxes = []PredicateAxis{
	AxisCall, AxisRegister, AxisDefine, AxisReturn,
	AxisConfigure, AxisCondition, AxisImplement, AxisFlow,
}

// AllPredicateAxes returns every declared axis in declaration
// order, excluding the zero-value AxisUnknown. Used by tests and
// the axis package's matrix completeness check.
func AllPredicateAxes() []PredicateAxis {
	out := make([]PredicateAxis, len(allPredicateAxes))
	copy(out, allPredicateAxes)
	return out
}

// IsValid reports whether a is one of the declared axes including
// AxisUnknown (which is the explicit "no axis extracted" sentinel
// and is valid).
func (a PredicateAxis) IsValid() bool {
	if a == AxisUnknown {
		return true
	}
	for _, declared := range allPredicateAxes {
		if a == declared {
			return true
		}
	}
	return false
}

// SemanticPredicates carries the LLM's semantic self-assessment of the
// user's question along orthogonal axes that are language-neutral. It
// replaces the historical prose-cue tables (countVerbPrefixes,
// crossComponentCues, enumerationCuePrefixes, relationalVerbCues,
// categoryEnumerationCues) which only covered ZH+EN and required
// per-language curation. The LLM, by contrast, can read any language
// the user writes in.
//
// All fields are required in the emit_analysis schema (LLM must
// explicitly emit true OR false) — a missing field rejects the call
// and triggers analyzer retry. This is the fail-loud contract: we
// never silently default a predicate to false (which could mask a
// classification miss) — the LLM must affirm one way or the other.
//
// Each predicate is consumed by exactly one downstream dispatch site;
// add a new predicate only when an existing prose-cue table needs to
// be deleted and an LLM-judgement is the replacement signal.
type SemanticPredicates struct {
	// IsScalarAnswer: the answer is a single scalar value (a number, a
	// literal, a path), not a set or sequence. Drives the
	// measurement-scalar carve-out that strips the citation gate.
	IsScalarAnswer bool `json:"is_scalar_answer"`

	// IsRoleLocateLookup: the request names a clue / output / context
	// entity, but the answer is a DIFFERENT single literal that plays a
	// role relative to that clue — e.g. the entry function that
	// produces a type, the file that defines a route, or the config key
	// that controls a behaviour. This lets the analyzer keep the answer
	// in the scalar-literal lane even when the request text itself names
	// a neighboring entity, avoiding architecture/mechanism drift.
	IsRoleLocateLookup bool `json:"is_role_locate_lookup"`

	// IsCountQuestion: the answer is a single number that must be
	// computed by aggregating values across multiple source units —
	// counting items, summing lines of code, totalling bytes across a
	// directory tree, or any similar aggregation where no single
	// source-code literal holds the answer. Implies IsScalarAnswer=true.
	// False when the answer is a number that already exists as a single
	// literal (a const declaration, a default value, an enum ordinal):
	// that case is IsScalarAnswer=true without IsCountQuestion. Drives
	// intent downgrade enumerate→return_value and the measurement-scalar
	// carve-out (which strips the citation gate because an aggregated
	// number has no file:line to cite).
	IsCountQuestion bool `json:"is_count_question"`

	// IsCrossComponent: the user is comparing or relating two distinct
	// subsystems / components / types. Drives complexity upgrade to
	// Complex regardless of declared complexity.
	IsCrossComponent bool `json:"is_cross_component"`

	// IsRelationalLookup: the user is filtering set X by a relationship
	// to Y ("functions that return Z", "agents that use skill Y").
	// Combined with IsCategoryEnumeration drives the conditional-
	// enumeration shape rule.
	IsRelationalLookup bool `json:"is_relational_lookup"`

	// IsCategoryEnumeration: the user is asking "what kinds / types /
	// categories of X exist". Drives shape selection toward
	// list_of_symbols even when declared shape was value/config_value.
	IsCategoryEnumeration bool `json:"is_category_enumeration"`

	// IsHistoryLookup: the authoritative evidence source is repository-
	// history / authorship metadata (git log / blame / commit history),
	// not a repo file:line. This is orthogonal to answer shape: a history
	// question may ask for one scalar literal, a feature summary, a list
	// of recent merges, a comparison between commits, or a diagnostic that
	// combines history with logs/traces. Replaces old VCS keyword tables
	// with an explicit analyzer judgment that downstream code can combine
	// with IsScalarAnswer / IsCountQuestion / buckets / diagnostic fields.
	IsHistoryLookup bool `json:"is_history_lookup"`

	// IsDiagnosticQuestion: the user is asking to diagnose a failure,
	// regression, runtime symptom, or observed bad behaviour and wants
	// a cause / still-present-risk answer rather than an architecture
	// mechanism tour or scalar role lookup. This is a language-neutral
	// LLM judgment, not a keyword table. It applies with or without an
	// attached runtime artifact; log / trace bundles are evidence when
	// present, not the trigger source for this predicate.
	IsDiagnosticQuestion bool `json:"is_diagnostic_question"`

	// HasPerMemberTable: the request demands a per-member table or
	// per-member rows over a bounded set ("每个 stage 一行" / "a table
	// with one row per phase from A to B"), even when the overall
	// intent stays explain. The member set is part of the answer:
	// downstream completion requires a member_set aggregate fact (or
	// an explicit absence justification) before the investigation may
	// close, so the final table's row set cannot silently drop a
	// member (2026-06-12 sequence-table forensics: two rounds dropped
	// different stages with no typed signal naming the members).
	HasPerMemberTable bool `json:"has_per_member_table"`
}

// DiagnosticIntentProfile splits diagnostic intent into the cases that
// need different downstream treatment. It is emitted by the analyzer LLM
// as a required structured object and then reconciled with
// SemanticPredicates. The booleans are deliberately simple typed flags:
// hard routing may read them directly without similarity scores or raw
// text scans.
type DiagnosticIntentProfile struct {
	// IsDiagnostic is the profile-level mirror of
	// SemanticPredicates.IsDiagnosticQuestion. Either lane being true
	// is enough to route into diagnostic root-cause handling.
	IsDiagnostic bool `json:"is_diagnostic"`

	// CurrentRisk is true when the user asks whether a known or
	// observed issue can still happen in the current checkout.
	CurrentRisk bool `json:"current_risk"`

	// HistoricalRegression is true when the user asks about an issue
	// observed in a previous run/log/trace and whether the current
	// code still has that regression class.
	HistoricalRegression bool `json:"historical_regression"`

	// CurrentVersionCheck is true when the answer must explicitly
	// verify current code rather than only explain the historical
	// artifact or prior conversation.
	CurrentVersionCheck bool `json:"current_version_check"`

	// ObservationSummary is the analyzer LLM's typed, compact
	// description of the historical / user-described symptom. It is
	// especially important when no log or trace is attached and the
	// current request depends on prior conversation for "the issue"
	// being verified. Empty means no better typed summary was emitted.
	ObservationSummary string `json:"observation_summary,omitempty"`

	// Confidence is the analyzer LLM's confidence in this profile in
	// [0,1]. Zero means unset/unknown and does not block the typed
	// booleans.
	Confidence float64 `json:"confidence,omitempty"`
}

// RequiresDiagnosticRootCause reports whether the typed profile says
// downstream should use the diagnostic/root-cause lane. Artifact facts
// alone do not trigger this; the current request must carry a
// diagnostic intent flag. CurrentVersionCheck is intentionally not a
// standalone trigger: ordinary exact/config/value lookups also require
// reading the current checkout, but they are not current-status
// diagnostics unless paired with diagnostic/risk/regression intent.
func (p DiagnosticIntentProfile) RequiresDiagnosticRootCause() bool {
	return p.IsDiagnostic || p.CurrentRisk || p.HistoricalRegression
}

// RequiresCurrentStatusDiagnostic reports whether the answer needs the
// fixed two-lane current-status scaffold: historical observation plus
// current-code verification plus a bounded verdict.
func (p DiagnosticIntentProfile) RequiresCurrentStatusDiagnostic() bool {
	return p.CurrentRisk || p.HistoricalRegression || (p.IsDiagnostic && p.CurrentVersionCheck)
}

// RequiresDiagnosticArtifactMessageSurface reports whether attached
// artifact error messages are answer-bearing enough to preserve as
// exact runtime wording. This intentionally reads only typed analyzer
// intent/scenario flags, never raw request keywords: ordinary
// non-observation questions with an incidental attachment should see
// messages as soft context, while diagnostic/root-cause questions need
// the runtime's original error wording to remain visible.
func (rm RequestModel) RequiresDiagnosticArtifactMessageSurface() bool {
	return rm.Predicates.IsDiagnosticQuestion ||
		rm.DiagnosticProfile.RequiresDiagnosticRootCause() ||
		rm.Intent == IntentRootCause ||
		rm.Scenario == ScenarioRootCause
}

// AnalyzerHints is the raw LLM-extracted analyzer output, mirrored onto
// the IR so downstream consumers have a single canonical read path.
type AnalyzerHints struct {
	Keywords []string `json:"keywords,omitempty"`
	Entities []string `json:"entities,omitempty"`
	// PrimaryEntities snapshots the analyzer LLM's top-level Entities
	// list before deterministic augmentation (log/perf entities) and
	// before sub-topic entities are unioned into Entities for breadth
	// consumers. This preserves the analyzer-authored shortlist even when
	// downstream stages widen Entities for search breadth.
	PrimaryEntities []string `json:"primary_entities,omitempty"`
	// PrimaryScopes is the typed sub-repo-name lane parallel to
	// PrimaryEntities. When the analyzer LLM emits an entity whose
	// surface form matches an active sub-repo's RootRel verbatim
	// (NormalizeCodeKey-equivalent), the post-emit projection at
	// internal/agent/scope_projection.go::projectPrimaryScopes COPIES
	// that entity here while keeping it in PrimaryEntities. Empty in
	// single-repo posture (mg.IsSingle()); empty in multi-repo when
	// no emitted entity matches an active sub-repo. The
	// internal/analysis/gate/coherence.go scope-aware path (R1.3
	// widened to (entities ∪ scopes); R1.5 carve-out for scope-only
	// sub-topics; new R1.8 scope-anchor distribution advisory) reads
	// this lane to distinguish "structural scope" (sub-repo container,
	// active-set membership is authoritative) from "code symbol"
	// (must round-trip through resolver.LookupSymbol).
	//
	// Design doc: docs/design/multirepo_entity_scope_separation.md §4.1.
	PrimaryScopes []string `json:"primary_scopes,omitempty"`
	// EntityProvenance is the typed side-lane for AnalyzerHints.Entities.
	// It does not remove or rewrite any LLM-emitted entity. Producers
	// copy each surface into this lane with deterministic metadata so
	// downstream consumers can opt in later without treating every entity
	// as an equally grounded code symbol.
	//
	// Design doc: docs/design/analyzer_typed_resilience.md §0.2 / Batch 2.
	EntityProvenance []EntityProvenance `json:"entity_provenance,omitempty"`
	// MentionedEntities is the deterministic subset of PrimaryEntities plus
	// concrete high-confidence RequiredFileHints whose surface forms are
	// explicitly present in RawRequest. This is
	// the provenance-carrying "user mentioned it" lane: exact-resolution
	// contracts and exact-anchor ranking should prefer this over broader
	// entity lists so analyzer-derived context cannot be upgraded into an
	// exact target accidentally.
	MentionedEntities []string `json:"mentioned_entities,omitempty"`
	// DerivedEntities is the complement lane: entities available for
	// related-context / breadth ranking that are NOT explicitly named in
	// RawRequest. These may come from analyzer expansion, deterministic
	// log/perf augmentation, or sub-topic merge.
	DerivedEntities []string `json:"derived_entities,omitempty"`
	// SourceInventoryRequestedPathScopes is the deterministic path-boundary
	// lane for a source-inventory request. emit_analysis may populate it only
	// when a successful analyzer-stage source_inventory tool query used the
	// same canonical non-root scope that MentionedEntities already proves was
	// copied from the current request. It is therefore narrower than the
	// model's general Entities/search-hint lanes and must never be synthesized
	// from rationale, answer prose, or later exploration cursors.
	//
	// This is orthogonal to SourceScopeProfile: that profile selects source
	// classes (production/test/docs/auxiliary), while this field selects a
	// repository path boundary (for example internal/analysis/criterion).
	SourceInventoryRequestedPathScopes []string `json:"source_inventory_requested_path_scopes,omitempty"`
	// ExactTargets is the analyzer's optional shortlist of exact
	// user-asked targets (config keys / file paths / symbols / literals).
	// The system validates every item against RawRequest provenance
	// before downstream contracts consume it, so this is an LLM
	// recommendation lane rather than an authority lane.
	ExactTargets []string `json:"exact_targets,omitempty"`
	// ExactContextTerms is the analyzer's optional shortlist of narrow
	// same-scope terms for exact-resolution questions (for example, the
	// identifier-family stem that should guide nearby-context reading).
	// The system validates every term against the request-mentioned
	// exact target lane before using it downstream, so this remains an
	// LLM recommendation rather than a source of truth.
	ExactContextTerms []string `json:"exact_context_terms,omitempty"`
	// ExactContextRoles is the analyzer's optional shortlist of
	// abstract nearby-context roles the user explicitly asked to see
	// when explaining an exact target's precedence / lineage. These
	// are abstract layers such as default/config/runtime/override, not
	// repo-specific file names. The system validates and normalizes the
	// roles before using them for closure and final-answer coverage.
	ExactContextRoles []EvidenceDiagramRole `json:"exact_context_roles,omitempty"`
	// CapabilitySurface is the compiled authority lane for stage/tool
	// capability questions. It tells downstream stages which stage ->
	// skill -> tool exposure surface answers the question, and which
	// source files are the canonical authority set for closure.
	CapabilitySurface *CapabilitySurfaceHint `json:"capability_surface,omitempty"`
	// RequiredFileHints is the analyzer LLM's optional per-file
	// relevance recommendation. Each entry pairs a repo-relative
	// path with a confidence ∈ [0,1] and a short rationale. The
	// downstream explorer threshold-gates on confidence:
	//
	//   confidence ≥ 0.8   → file is treated as effective primary
	//                         AND eligible for prompt pre-read
	//                         injection (high signal: LLM judged
	//                         this file structurally needed).
	//   0.5 ≤ conf < 0.8   → soft hint only; file is eligible for
	//                         pre-read injection at lower priority
	//                         but does NOT augment primary-files.
	//   confidence < 0.5   → discarded (LLM is unsure; let the
	//                         deterministic resolver decide).
	//
	// The field is OPTIONAL. Empty slice falls through to the
	// existing post-emit entity→file resolver
	// (analyzer.go::analyzerRequiredFiles) — no migration needed.
	//
	// L3 (2026-05-10): added to bypass the entity→file resolver's
	// failure modes for qualified names + over-broad RequiredFiles.
	// The LLM has full context (user question + repo summary +
	// pre-scan results) so it can judge file relevance better than
	// any post-emit heuristic.
	//
	// Design doc: docs/design/forced_read_remediation.md §4.4.
	RequiredFileHints []RequiredFileHint `json:"required_file_hints,omitempty"`
	// DimensionOwnerUnresolved is the typed SOFT marker (V4-4, §40.22) that
	// the analyzer asserted high-confidence file responsibility yet left one
	// or more required explanation-operation dimensions without an owner
	// and/or left a high-confidence file without a declared role. Analysis
	// does not read file bodies, so "which file implements dimension 2" is
	// often legitimately unknown there; ownership is settled during
	// exploration (the explorer guide discloses this marker) and enforced
	// by the completion gate's per-index grounded-operation seats — never by
	// an analyze-stage hard reject. nil = ownership either fully declared or
	// not asserted at all.
	DimensionOwnerUnresolved *DimensionOwnerUnresolved `json:"dimension_owner_unresolved,omitempty"`
	// IrrelevantFiles is the negative-channel counterpart of
	// RequiredFileHints. The analyzer LLM may explicitly list paths
	// it has already inspected during pre-scan and judged
	// off-topic for the user's question. Downstream agents will
	// not re-inject these files via pre-read pools, mid-loop
	// "Read these next:" hints, or evidence-filter primary set.
	//
	// Use case: when the analyzer's pre-scan harvested many
	// candidate files but only a few are actually about the user's
	// subject, declaring the misses keeps subsequent dispatches
	// from wasting prompt tokens re-pushing them. The customer-
	// reported phenomenon: model complained about being forced to
	// read the same 3 unrelated files repeatedly even after it
	// had judged them irrelevant.
	//
	// Optional throughout. Empty list → no negative gating, the
	// deterministic resolver decides. Cap of 10 entries prevents
	// abuse; paths are POSIX-canonicalised by the decoder.
	//
	// Cross-language: paths are repo-relative POSIX (forward-slash,
	// no leading "./") and language-agnostic; the explorer's
	// canonicalExplorerPath normalises before comparison.
	//
	// L4 (2026-05-10). Design doc:
	// docs/design/forced_read_remediation.md §4.5.
	IrrelevantFiles []string `json:"irrelevant_files,omitempty"`
	Kind            string   `json:"kind,omitempty"`
}

// RequiredFileHint is one entry in AnalyzerHints.RequiredFileHints —
// the analyzer's per-file relevance recommendation with confidence
// and rationale. Cross-language: paths are repo-relative POSIX-style
// (canonicalised via canonicalExplorerPath at consume sites); rationale
// is free-form natural language.
type RequiredFileHint struct {
	// Path is the repo-relative file path (e.g.
	// "internal/analysis/gate/gate.go"). Must be non-empty after
	// strict-decode validation. Forward-slash normalised.
	Path string `json:"path"`
	// Confidence is the analyzer's recommendation strength ∈ [0,1].
	// 0 = "I'm not confident", 1 = "this file is definitely needed".
	// Rejected by strict-decode if outside the range or NaN.
	Confidence float64 `json:"confidence"`
	// Rationale is a short natural-language reason for the
	// recommendation (e.g. "directly implements the gate.Run with
	// 9 sequential check calls"). Required when confidence ≥ 0.5
	// (the threshold below which the field is discarded anyway).
	// Length cap 200 chars to keep prompt budget bounded.
	Rationale string `json:"rationale,omitempty"`
	// RequestedDimensionIndices optionally binds this exact source file to the
	// required current-request explanation dimensions whose implementation it
	// owns. The association is analyzer-authored typed planning state; consumers
	// must never infer it from Rationale, path names, request prose, or answer
	// text. Empty preserves the legacy navigation-only required-file contract.
	RequestedDimensionIndices []int `json:"requested_dimension_indices,omitempty"`
	// RequestedDimensionNavigationOnly persists the analyzer's explicit
	// "location/navigation aid, owns no explanation operation" declaration
	// (V4-4, §40.22). Before it was persisted only the emit-time raw parameter
	// carried the classification, so the unresolved-owner marker could not
	// distinguish a declared navigation file from an undeclared one.
	RequestedDimensionNavigationOnly bool `json:"requested_dimension_navigation_only,omitempty"`
	// Origin is the typed producer lane of this hint (§40.47 fold-in of
	// V4-4). The zero value is the analyzer's own declaration; every
	// deterministic system projection (runtime-artifact path, prescan
	// candidate, principal-scope promotion, user @path pin) stamps its own
	// constant. Consumers that reason about what the MODEL declared — the
	// unresolved-owner marker — read only model-declared hints; routing
	// consumers read every hint regardless of origin.
	Origin RequiredFileHintOrigin `json:"origin,omitempty"`
}

// RequiredFileHintOrigin is the closed enum of RequiredFileHint producers.
type RequiredFileHintOrigin string

const (
	// RequiredFileHintOriginModel is the analyzer's own required_files
	// declaration (schema-decoded emission). Zero value on purpose: persisted
	// model hints predate the field and decode as model-declared.
	RequiredFileHintOriginModel RequiredFileHintOrigin = ""
	// RequiredFileHintOriginRuntimeArtifactPath — a runtime-artifact path token
	// preserved from the request prose for artifact-lane routing.
	RequiredFileHintOriginRuntimeArtifactPath RequiredFileHintOrigin = "system_runtime_artifact_path"
	// RequiredFileHintOriginAnalyzerPrescan — a deterministic analyzer prescan
	// candidate projected for typed source-inventory coverage.
	RequiredFileHintOriginAnalyzerPrescan RequiredFileHintOrigin = "system_analyzer_prescan"
	// RequiredFileHintOriginPrincipalScopePromotion — a principal source-scope
	// path promoted out of a contradictory irrelevant_files declaration.
	RequiredFileHintOriginPrincipalScopePromotion RequiredFileHintOrigin = "system_principal_scope_promotion"
	// RequiredFileHintOriginUserPinnedPath — a file the user pinned verbatim
	// with an @path token in the request.
	RequiredFileHintOriginUserPinnedPath RequiredFileHintOrigin = "system_user_pinned_path"
)

// ModelDeclared reports whether the hint is the analyzer's own declaration
// rather than a deterministic system projection.
func (h RequiredFileHint) ModelDeclared() bool {
	return h.Origin == RequiredFileHintOriginModel
}

type EntityOrigin string

const (
	EntityOriginUnknown        EntityOrigin = ""
	EntityOriginAnalyzerEntity EntityOrigin = "analyzer_entity"
	EntityOriginSubTopicEntity EntityOrigin = "sub_topic_entity"
)

type EntityResolution string

const (
	EntityResolutionUnknown         EntityResolution = ""
	EntityResolutionScope           EntityResolution = "scope"
	EntityResolutionSymbol          EntityResolution = "symbol"
	EntityResolutionFile            EntityResolution = "file"
	EntityResolutionPrescanAnchor   EntityResolution = "prescan_anchor"
	EntityResolutionAmbiguousSymbol EntityResolution = "ambiguous_symbol"
	EntityResolutionInferredConcept EntityResolution = "inferred_concept"
)

// EntityProvenance describes how one analyzer-emitted entity should be
// interpreted by future consumers. Batch 2 is producer/telemetry-only:
// no existing flow reads UseForSearch / UseForShape until a later batch
// explicitly wires a consumer with nil-provenance fallback.
type EntityProvenance struct {
	Surface      string           `json:"surface"`
	Origin       EntityOrigin     `json:"origin,omitempty"`
	Resolution   EntityResolution `json:"resolution,omitempty"`
	Resolved     bool             `json:"resolved"`
	NoiseScore   float64          `json:"noise_score,omitempty"`
	UseForSearch bool             `json:"use_for_search,omitempty"`
	UseForShape  bool             `json:"use_for_shape,omitempty"`
	// ResolvedAs carries the oracle-verified symbol when the emitted
	// surface itself failed resolution but a single trailing camel-case
	// segment trim produced an exact oracle hit (A1c, 2026-07-03 — the
	// analyzer twice emitted the mangled ReadModePipelineStageBin for
	// the real ReadModePipelineStage). Deterministic single-step
	// correction, never fuzzy matching; consumers that need a REAL
	// symbol (anchor obligations) use ResolvedAs, display surfaces keep
	// Surface verbatim.
	ResolvedAs string `json:"resolved_as,omitempty"`
}

type Intent string

const (
	IntentExplain     Intent = "explain"
	IntentRootCause   Intent = "root_cause"
	IntentTrace       Intent = "trace"
	IntentEnumerate   Intent = "enumerate"
	IntentConfigQuery Intent = "config_query"
	IntentReturnValue Intent = "return_value"
	IntentUnknown     Intent = "unknown"
	// Write-mode note: there is no IntentWriteCode constant today.
	// Write-mode dispatch is signalled entirely by BusContext.Mode
	// (ModePlan / ModeApply / ModeVerify) — the analyzer stage runs
	// unchanged in write mode and its Intent classification describes
	// the user's request in read-mode terms. When a future B3 wires
	// ScenarioWriteProposal into the compiler, add a "write_code"
	// Intent case back alongside normalizeIntent + analyzer prompt
	// updates; until then, absence of the constant is deliberate.
)

type Scenario string

const (
	ScenarioArchitectureExplain   Scenario = "architecture_explain"
	ScenarioRootCause             Scenario = "root_cause"
	ScenarioConfigTrace           Scenario = "config_trace"
	ScenarioPerformanceBottleneck Scenario = "performance_bottleneck"
	ScenarioGeneric               Scenario = "generic"
	// ScenarioChitchat (CHATFIX-1, customer 20260810): pure
	// greeting/thanks/smalltalk with zero repository, code, log, or
	// trace reference. Terminal routing decision — the read pipeline
	// short-circuits after analyze and answers with the
	// analyzer-authored ChitchatReply (second line of defense behind
	// the REPL turn-policy classifier, which times out on slow
	// self-hosted models and falls through to the pipeline).
	ScenarioChitchat Scenario = "chitchat"
	// Write-mode note: there is no ScenarioWriteProposal constant
	// today. Write mode bypasses compiler.Compile entirely; the
	// analyzer's scenario selection applies to read-mode TaskGraph
	// generation. Adding a write scenario requires templateWriteProposal
	// + scheduler stageMapping + readyExplorerWindow integration —
	// see the B3 follow-up in project_session34_b2_shipped.md.
)

type Complexity string

const (
	ComplexitySimple   Complexity = "simple"
	ComplexityModerate Complexity = "moderate"
	ComplexityComplex  Complexity = "complex"
)

type Ambiguity struct {
	Clause     string   `json:"clause"`
	Options    []string `json:"options,omitempty"`
	Resolution string   `json:"resolution,omitempty"`
}

// SubTopic is one independently-answerable sub-topic within a multi-topic
// user question. Produced by the analyzer LLM in the sub_topics field of
// emit_analysis. The compiler maps each SubTopic to a dedicated evidence
// DAG node so the scheduler tracks per-topic investigation progress.
type SubTopic struct {
	Summary       string   `json:"summary"`
	Entities      []string `json:"entities,omitempty"`
	FramePairRole string   `json:"frame_pair_role,omitempty"`
	// Scopes is the per-sub-topic typed sub-repo-name lane parallel
	// to Entities. Same projection rule as AnalyzerHints.PrimaryScopes:
	// any SubTopic.Entities surface that matches an active sub-repo's
	// RootRel (NormalizeCodeKey-equivalent) is COPIED here at
	// post-emit time by internal/agent/scope_projection.go::projectSubTopicScopes.
	// Coherence R1.3 considers (Entities ∪ Scopes) when checking
	// PrimaryEntities overlap; R1.5 skips per-entity resolver lookup
	// for scope-only sub-topics (active-set membership is authoritative).
	//
	// Design doc: docs/design/multirepo_entity_scope_separation.md §4.1.
	Scopes []string `json:"scopes,omitempty"`
	// EntityProvenance is the typed side-lane for SubTopic.Entities.
	// Same COPY semantics as AnalyzerHints.EntityProvenance.
	EntityProvenance []EntityProvenance `json:"entity_provenance,omitempty"`
}

// ── TermGraph ───────────────────────────────────────────────────────────

// TermGraph is the canonical surface graph built by
// internal/analysis/normalizer.Normalize from the surfaces
// EXTRACTED FROM rm.RawRequest TEXT. Plus repomap-resolved Kind /
// Confidence / aliases.
//
// CAVEAT for downstream readers (especially amplifier-style rules
// that derive structure from "what entities did the LLM
// identify?"): TermGraph is NOT a mirror of the LLM's emit_analysis
// output. Entity names that the LLM names in its analysis but that
// the user never typed verbatim into the question text WILL NOT
// appear in TermGraph.Canonical, and they WILL NOT carry
// TermKind=TermSymbol. Chinese / natural-language questions almost
// always fit this shape. For "subjects the LLM identified" use
// rm.AnalyzerHints.Entities instead.
//
// This caveat bit Phase 2.1 of the analyzer amplifier (commit
// 8dfd27b → 7bf5ce5 → bc340a4); see
// internal/analysis/amplifier/trap_fixture_test.go for the
// regression-defending fixture.
type TermGraph struct {
	Canonical []CanonicalTerm `json:"canonical"`
	Aliases   []TermAlias     `json:"aliases,omitempty"`
}

type CanonicalTerm struct {
	ID         string   `json:"id"`
	Surface    string   `json:"surface"`
	Language   string   `json:"language"`
	Kind       TermKind `json:"kind"`
	Domain     string   `json:"domain,omitempty"`
	Confidence float32  `json:"confidence"`
}

type TermKind string

const (
	TermSymbol  TermKind = "symbol"
	TermConcept TermKind = "concept"
	TermConfig  TermKind = "config"
	TermCommand TermKind = "command"
	TermLiteral TermKind = "literal"
)

type TermAlias struct {
	Source     string  `json:"source"`
	Target     string  `json:"target"`
	Relation   string  `json:"relation"`
	Confidence float32 `json:"confidence"`
}

// ── TaskGraph ───────────────────────────────────────────────────────────

type TaskGraph struct {
	Nodes           []TaskNode      `json:"nodes"`
	Edges           []TaskEdge      `json:"edges,omitempty"`
	ExecutionPolicy ExecutionPolicy `json:"execution_policy"`
}

type TaskNode struct {
	ID             string       `json:"id"`
	Type           TaskNodeType `json:"type"`
	Objective      string       `json:"objective"`
	TraceFramePair bool         `json:"trace_frame_pair,omitempty"`

	// declared input artifact type slots for the per-node typed data-flow
	// contract. Runtime consumers must read them through TaskArtifactContract
	// projections, never as mutable runtime payload. Gate's
	// pending_fields_wellformed check enforces the identifier shape;
	// criterion_resolvable does not scan this field because it is not a
	// Criterion. See docs/design/ir_driven_execution_engine_delivery_20260621.md
	// M0c/M2c.
	Inputs []string `json:"inputs,omitempty"`

	// pending(artifact-exchange): declared output artifact type
	// slots. Runtime-produced artifact IDs deliberately live outside immutable
	// AnalysisIR; see TaskArtifactContract and the execution ledger design.
	Outputs []string `json:"outputs,omitempty"`

	EntryConditions []Criterion `json:"entry_conditions,omitempty"`

	SuccessCriteria  []Criterion `json:"success_criteria,omitempty"`
	Hypotheses       []string    `json:"hypotheses,omitempty"`
	SearchHints      SearchHints `json:"search_hints"`
	IsCounterfactual bool        `json:"is_counterfactual,omitempty"`
	Optional         bool        `json:"optional,omitempty"`
	MaxRetries       int         `json:"max_retries,omitempty"`

	// OneShot caps the node at one successful dispatch. After
	// markDone the scheduler skips it on subsequent ready-window
	// scans even when the node still satisfies its EntryConditions.
	// Used for terminal-shape read nodes such as NodeFinalize. Defaults to
	// false to preserve the pre-T4 yield-on-EntryConditions semantics for read
	// explorer nodes.
	OneShot bool `json:"one_shot,omitempty"`

	// SkipOnFirstVisit is retained only for historical serialized TaskGraph
	// compatibility. Controller-first write mode no longer consumes it; new
	// scheduler behavior must use typed workflow/controller state instead.
	SkipOnFirstVisit bool `json:"skip_on_first_visit,omitempty"`
}

type TaskNodeType string

const (
	NodeProbe     TaskNodeType = "probe"
	NodeEvidence  TaskNodeType = "evidence"
	NodeValidate  TaskNodeType = "validate"
	NodeReconcile TaskNodeType = "reconcile"
	NodeExtract   TaskNodeType = "extract"
	NodeFinalize  TaskNodeType = "finalize"

	// Historical write-mode node types retained for serialized TaskGraph and
	// renderer compatibility. Controller-first write mode does not execute
	// these TaskNode types.
	NodePlan   TaskNodeType = "plan"
	NodeApply  TaskNodeType = "apply"
	NodeVerify TaskNodeType = "verify"
)

type TaskEdge struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	EdgeType EdgeType `json:"edge_type"`
	Guard    string   `json:"guard,omitempty"`
}

type EdgeType string

const (
	EdgeHardDependency     EdgeType = "hard_dependency"
	EdgeSoftDependency     EdgeType = "soft_dependency"
	EdgeValidationFeedback EdgeType = "validation_feedback"
	// In controller-first write mode, repair/replan transitions are represented
	// by WriteWorkflowRun batches and attempts rather than TaskGraph feedback
	// edges.
)

type ExecutionPolicy struct {
	MaxParallelism int      `json:"max_parallelism"`
	CriticalPath   []string `json:"critical_path,omitempty"`
	RetryBudget    int      `json:"retry_budget"`
}

type Criterion struct {
	Kind string `json:"kind"`
	Expr string `json:"expr"`
}

// CriterionKind constants — the closed namespace of legal Kind
// values for Criterion fields. Every raw string that appears in a
// Criterion{Kind: ...} literal, a switch case, or a compiler
// template MUST use one of these constants so a typo is caught at
// compile time. The criterion package's evaluator dispatch table
// and the gate's criterion_resolvable check both reference this
// same set.
const (
	CritSymbolPresent                 = "symbol_present"
	CritNoCallSites                   = "no_call_sites"
	CritAnswerSetBounded              = "answer_set_bounded"
	CritAnswerSetUnbounded            = "answer_set_unbounded"
	CritMultipleResolutionChains      = "multiple_resolution_chains"
	CritUserClauseUnresolved          = "user_clause_unresolved"
	CritUntrustedReachesSink          = "untrusted_reaches_sink"
	CritInvariantBroken               = "invariant_broken"
	CritNoRelevantEvidence            = "no_relevant_evidence"
	CritSignalPresent                 = "signal_present"
	CritHasEnoughFacts                = "has_enough_facts"
	CritAllHypothesesDecided          = "all_hypotheses_decided"
	CritContractSatisfied             = "contract_satisfied"
	CritBudgetExhausted               = "budget_exhausted"
	CritEvidenceCount                 = "evidence_count"
	CritCitationCountGE               = "citation_count_ge"
	CritExtractInputReady             = "extract_input_ready"
	CritToolDocumentationReady        = "tool_documentation_ready"
	CritSourceClassUniverseIncomplete = "source_class_universe_incomplete"
	CritSourceInventoryLensMissing    = "source_inventory_lens_missing"
	CritSourceInventoryFollowupDebt   = "source_inventory_followup_debt"
	CritProgressReplanRequired        = "progress_replan_required"
	CritContainsSymbol                = "contains_symbol"
	CritRegexMatch                    = "regex_match"
	CritCounterfactualBranchesDecided = "counterfactual_branches_decided"
	CritRelationAbsent                = "relation_absent"

	// CritExternalArtifactDecoded is retained as a registered
	// compatibility criterion for historical success-criteria payloads.
	// G63 retired its answer-text token-density semantics. Current
	// runtime-artifact completeness is enforced by typed
	// AnswerDocumentV2/support-lane carriers:
	// FacetObservedArtifactFact + ClaimExternalObservation. Analyzer
	// builds no hard gate from final answer prose.
	CritExternalArtifactDecoded = "external_artifact_decoded"

	// Historical write-mode criteria. Evaluators live in
	// internal/analysis/criterion/eval.go and read MutableState.WriteClosure for
	// their ground truth. Controller-first write mode records equivalent typed
	// state on WriteWorkflowRun attempts instead of executing write TaskGraph
	// nodes. Keep the constants parseable for older artifacts and shared verdict
	// helpers.
	CritPlanReady    = "plan_ready"
	CritPatchApplies = "patch_applies"
	CritTestsPass    = "tests_pass"
	CritNoRegression = "no_regression"
)

type SearchHints struct {
	KeywordIDs []string `json:"keyword_ids,omitempty"`
	EntityIDs  []string `json:"entity_ids,omitempty"`
}

// ── EvidencePlan ────────────────────────────────────────────────────────

type EvidencePlan struct {
	Budget EvidenceBudget `json:"budget"`

	// SourceMix is the template-level declaration of per-tool
	// budget ratios (e.g. grep:30, repomap:40, read:30). The
	// sourcemix package compiles it into NodeBudgetHints at analyze
	// time; explorer consumes the compiled form, never this raw map
	// directly. Kept as the declaration source so future template
	// edits stay human-readable and diffable.
	SourceMix map[string]int `json:"source_mix,omitempty"`

	// NodeBudgetHints is the compiled, machine-consumable form of
	// SourceMix. explorerEvaluator reads it on every tool dispatch
	// to throttle per-tool calls inside the explore window.
	NodeBudgetHints NodeBudgetHints `json:"node_budget_hints"`

	StopConditions []StopCondition `json:"stop_conditions,omitempty"`

	// RequiredFiles is the analyzer's up-front list of repo-relative
	// file paths that downstream agents SHOULD consider relevant to
	// answering the user's question. Populated at analyze-time by
	// running the repo_map graph query with the analyzer-extracted
	// entities as the query and pulling the top-N scored files.
	//
	// Unlike SourceMix (which is a budget hint) and StopConditions
	// (which are termination gates), RequiredFiles carries a
	// declarative coverage signal: "these are the files I expect
	// you to read or grep to answer the question". The explorer
	// merges this list into its own keyword_search ranking so
	// high-confidence analyzer-picked files get priority alongside
	// grep IDF scores — and the CGEC phase1-unread gate counts
	// them against ReadSet for the pre-complete check.
	//
	// T3a (added after the 2026-04-18 "explorer是怎么调用subagent的？"
	// debug): closes the gap where the analyzer's repo_map query
	// identified the right files but the results were only rendered
	// into prose prompt text and never carried structurally to the
	// explorer's coverage tracker. Zero-value-safe: an empty slice
	// is the fallback when the analyzer runs without a repo_map
	// graph (sub-agent contexts, unit tests, or repo_map build
	// failures) and downstream code treats it as "no hint".
	RequiredFiles []string `json:"required_files,omitempty"`
}

// NodeBudgetHints is the compiled shape of EvidencePlan.SourceMix.
// PerToolCap is keyed by tool name (e.g. "grep", "read_file") and
// gives the maximum number of times that tool may fire inside one
// explore window. OverallCap is a ceiling on total tool calls across
// all tools — 0 means "fall through to EvidenceBudget.MaxToolCalls".
type NodeBudgetHints struct {
	PerToolCap map[string]int `json:"per_tool_cap,omitempty"`
	OverallCap int            `json:"overall_cap,omitempty"`
}

type EvidenceBudget struct {
	MaxFiles      int `json:"max_files"`
	MaxBytes      int `json:"max_bytes"`
	MaxReactIters int `json:"max_react_iters"`
	MaxToolCalls  int `json:"max_tool_calls"`
}

type StopCondition struct {
	Kind string `json:"kind"`
	Expr string `json:"expr,omitempty"`
}

// ── AnswerContract ──────────────────────────────────────────────────────

type AnswerContract struct {
	Diagram                 *DiagramContract                 `json:"diagram,omitempty"`
	ExactResolution         *ExactResolutionContract         `json:"exact_resolution,omitempty"`
	CurrentStatusDiagnostic *CurrentStatusDiagnosticContract `json:"current_status_diagnostic,omitempty"`
	MustInclude             []string                         `json:"must_include,omitempty"`
	MustIncludeTerms        []ContractTerm                   `json:"must_include_terms,omitempty"`
	MustExclude             []string                         `json:"must_exclude,omitempty"`
	MustExcludeTerms        []ContractTerm                   `json:"must_exclude_terms,omitempty"`
	CitationReq             CitationReq                      `json:"citation_requirements"`
	AcceptanceTests         []Criterion                      `json:"acceptance_tests,omitempty"`
	Language                string                           `json:"language"`
}

// ContractTermKind tells the answer-contract checker what a required
// term represents. The checker can then choose the right matching
// oracle: source-code symbols use SymbolOracle, tool names and file
// stems use literal/token-form matching, and user phrases use phrase
// containment. This prevents tool/file-stem terms such as
// "emit_evidence" from being treated as ordinary Go symbols.
type ContractTermKind string

const (
	ContractTermSymbol     ContractTermKind = "symbol"
	ContractTermToolName   ContractTermKind = "tool_name"
	ContractTermFileStem   ContractTermKind = "file_stem"
	ContractTermUserPhrase ContractTermKind = "user_phrase"
)

func (k ContractTermKind) IsValid() bool {
	switch k {
	case ContractTermSymbol, ContractTermToolName, ContractTermFileStem, ContractTermUserPhrase:
		return true
	}
	return false
}

// ContractTermSource records where a hard-term obligation came from.
// Empty is the legacy / explicit-contract default and remains hard.
// Analyzer-entity pins are softer: they are useful as principal
// candidates, but a later model-authored member_set may narrow them
// to the verified answer set.
type ContractTermSource string

const (
	ContractTermSourceAnalyzerEntity ContractTermSource = "analyzer_entity"
)

func (s ContractTermSource) IsValid() bool {
	switch s {
	case "", ContractTermSourceAnalyzerEntity:
		return true
	}
	return false
}

type ContractTerm struct {
	Text   string             `json:"text"`
	Kind   ContractTermKind   `json:"kind"`
	Source ContractTermSource `json:"source,omitempty"`
}

type CurrentStatusVerdict string

const (
	CurrentStatusStillPresent      CurrentStatusVerdict = "still_present"
	CurrentStatusFixed             CurrentStatusVerdict = "fixed"
	CurrentStatusNotEnoughEvidence CurrentStatusVerdict = "not_enough_evidence"
)

// CurrentStatusDiagnosticContract is set when the user's diagnostic
// request asks whether a historical / observed issue still exists in
// the current checkout. It pins the final answer to three surfaces:
// historical observation, current-code verification, and a bounded
// verdict.
type CurrentStatusDiagnosticContract struct {
	Required                     bool                   `json:"required"`
	AllowedVerdicts              []CurrentStatusVerdict `json:"allowed_verdicts,omitempty"`
	RequireHistoricalObservation bool                   `json:"require_historical_observation"`
	RequireCurrentVerification   bool                   `json:"require_current_verification"`
}

type DiagramKind string

const (
	DiagramNone         DiagramKind = ""
	DiagramFlow         DiagramKind = "flow"
	DiagramSequence     DiagramKind = "sequence"
	DiagramCallDAG      DiagramKind = "call_dag"
	DiagramArchitecture DiagramKind = "architecture"
)

func AllDiagramKinds() []DiagramKind {
	return []DiagramKind{
		DiagramNone,
		DiagramFlow,
		DiagramSequence,
		DiagramCallDAG,
		DiagramArchitecture,
	}
}

func (k DiagramKind) IsValid() bool {
	for _, declared := range AllDiagramKinds() {
		if k == declared {
			return true
		}
	}
	return false
}

type DiagramScope string

const (
	DiagramScopeOverall     DiagramScope = "overall"
	DiagramScopePerSubTopic DiagramScope = "per_subtopic"
)

func AllDiagramScopes() []DiagramScope {
	return []DiagramScope{
		DiagramScopeOverall,
		DiagramScopePerSubTopic,
	}
}

func (s DiagramScope) IsValid() bool {
	for _, declared := range AllDiagramScopes() {
		if s == declared {
			return true
		}
	}
	return false
}

// DiagramHint is the analyzer LLM's optional pre-contract suggestion.
// Kind selects a useful visual family. Required is a separate typed
// authority bit: it is true only when the current request (or its typed
// presentation directive) explicitly requires a visual. Keeping these
// axes separate prevents an advisory family suggestion from becoming a
// hard answer-shape obligation.
type DiagramHint struct {
	Kind               DiagramKind              `json:"kind"`
	Required           bool                     `json:"required"`
	RelationScopeQuote string                   `json:"relation_scope_quote,omitempty"`
	Participants       []DiagramParticipantHint `json:"participants,omitempty"`
}

// DiagramParticipantRole is the analyzer-authored presentation role for one
// explicitly named diagram participant. It is intentionally not evidence and
// cannot mint an edge. The distinction lets downstream agents spend their
// investigation budget on the participants the current request actually asks
// to relate without forcing containers or visual context onto a fabricated
// path.
type DiagramParticipantRole string

const (
	// DiagramParticipantIncidentRequired means the requested relationship view
	// is incomplete unless this participant is touched by at least one grounded
	// relation or is disclosed as an explicit unproven boundary.
	DiagramParticipantIncidentRequired DiagramParticipantRole = "incident_required"

	// DiagramParticipantContextOnly means the request names this participant as
	// a visual boundary, container, or context node but does not require a
	// relation incident to it. It must never be forced into a path merely to make
	// the diagram look connected.
	DiagramParticipantContextOnly DiagramParticipantRole = "context_only"
)

func AllDiagramParticipantRoles() []DiagramParticipantRole {
	return []DiagramParticipantRole{
		DiagramParticipantIncidentRequired,
		DiagramParticipantContextOnly,
	}
}

func (r DiagramParticipantRole) IsValid() bool {
	for _, declared := range AllDiagramParticipantRoles() {
		if r == declared {
			return true
		}
	}
	return false
}

// DiagramParticipantHint names one current-request participant and the role
// its diagram surface must play. Identity is analyzer-authored typed planning
// input, not source authority: exact code endpoints and every visible edge
// still require independently grounded evidence.
type DiagramParticipantHint struct {
	Identity    string                 `json:"identity"`
	Role        DiagramParticipantRole `json:"role"`
	SourceQuote string                 `json:"source_quote,omitempty"`
}

// DiagramContract is the finalizer-facing presentation contract for
// answers that need a grounded structural diagram in summary. It is
// intentionally orthogonal to the principal answer block — a scalar
// or boolean answer may still require a diagram when the question
// is fundamentally about flow, call relationships, timing, or
// architecture.
type DiagramContract struct {
	Required       bool          `json:"required"`
	Minimum        int           `json:"minimum,omitempty"`
	RequiredKind   DiagramKind   `json:"required_kind,omitempty"`
	PreferredKinds []DiagramKind `json:"preferred_kinds,omitempty"`
	ScopeHint      DiagramScope  `json:"scope_hint,omitempty"`
	Reasons        []string      `json:"reasons,omitempty"`
	// Participants is copied from DiagramHint after strict schema/enum
	// validation. It remains a presentation/investigation obligation only;
	// evidence validators must never treat it as relation authority.
	Participants []DiagramParticipantHint `json:"participants,omitempty"`
}

type ExactResolutionContextPolicy string

const (
	ExactContextGroundedOnly          ExactResolutionContextPolicy = "grounded_only"
	ExactContextSameFamilyGrounded    ExactResolutionContextPolicy = "same_family_grounded"
	ExactContextSameDirectoryGrounded ExactResolutionContextPolicy = "same_directory_grounded"
)

func AllExactResolutionContextPolicies() []ExactResolutionContextPolicy {
	return []ExactResolutionContextPolicy{
		ExactContextGroundedOnly,
		ExactContextSameFamilyGrounded,
		ExactContextSameDirectoryGrounded,
	}
}

func (p ExactResolutionContextPolicy) IsValid() bool {
	for _, declared := range AllExactResolutionContextPolicies() {
		if p == declared {
			return true
		}
	}
	return false
}

// ExactResolutionContract is the finalizer-facing contract for
// exact-target questions where the user named a concrete config key,
// file path, symbol, route, or literal and the answer must resolve
// THAT exact target before any nearby context is discussed.
//
// The contract is intentionally orthogonal to the principal answer
// block. A scalar or explanation answer may still need to (a)
// explicitly name the requested target, (b) allow honest "absent"
// outcomes, and (c) require explicit proof before claiming a
// nearby item is an alias / equivalent / substitute.
type ExactResolutionContract struct {
	TargetKind              AnswerSubjectKind            `json:"target_kind,omitempty"`
	TargetLabel             string                       `json:"target_label,omitempty"`
	Targets                 []string                     `json:"targets,omitempty"`
	AllowAbsence            bool                         `json:"allow_absence,omitempty"`
	RequireTargetMention    bool                         `json:"require_target_mention,omitempty"`
	AliasRequiresProof      bool                         `json:"alias_requires_proof,omitempty"`
	RelatedContextPolicy    ExactResolutionContextPolicy `json:"related_context_policy,omitempty"`
	RelatedContextScopeHint string                       `json:"related_context_scope_hint,omitempty"`
	RelatedContextTerms     []string                     `json:"related_context_terms,omitempty"`
	RequestedContextRoles   []EvidenceDiagramRole        `json:"requested_context_roles,omitempty"`
}

// type AnswerShape and the seven Shape* constants (ShapeListOfSymbols /
// ShapeStepList / ShapeValue / ShapeBoolean / ShapeConfigValue /
// ShapeExplanation / ShapeNone) were retired with the AnswerShape
// terminal-retirement migration (PR5, 2026-05-03). The V2 block-only
// AnswerDocumentV2 carrier derives rendering from
// AnswerSemanticView (compiled per QuestionFamily) — there is no
// longer a typed shape enum. See docs/migration/
// answer_shape_terminal_retirement.md for the full rationale.

type CitationReq struct {
	Required     bool   `json:"required"`
	Granularity  string `json:"granularity"`
	MinCitations int    `json:"min_citations"`
}

// ── HypothesisSet ───────────────────────────────────────────────────────

type Hypothesis struct {
	ID                     string           `json:"id"`
	Statement              string           `json:"statement"`
	RequiredEvidence       []Criterion      `json:"required_evidence,omitempty"`
	FalsificationCondition Criterion        `json:"falsification_condition"`
	Priority               int              `json:"priority"`
	Status                 HypothesisStatus `json:"status"`
}

type HypothesisStatus string

const (
	HypUnknown      HypothesisStatus = "unknown"
	HypConfirmed    HypothesisStatus = "confirmed"
	HypRejected     HypothesisStatus = "rejected"
	HypInconclusive HypothesisStatus = "inconclusive"
)

// MarkHypothesis is the P2.1 D7 carve-out documented in the IR
// header invariant: "Other stages may mutate
// HypothesisSet[*].Status and TaskGraph.Nodes[*] execution state via
// dedicated APIs but must not rewrite the structural fields." This
// method is the dedicated API for the Status mutation. It is the
// ONLY supported way to write back per-hypothesis verdicts produced
// by the extractor (Turn B) — direct field assignment from outside
// internal/types is forbidden by convention so the carve-out stays
// auditable from a single grep.
//
// The method takes id and status by value, validates both, and
// rejects unknown IDs and unknown statuses loudly. Rationale and
// citation are intentionally NOT carried into the IR — they live on
// MutableState's verdict buffer (see HypothesisVerdict struct in
// context.go) so the structural Hypothesis type stays minimal. The
// orchestrator's drain hook in Session 2 reads both halves: it
// calls MarkHypothesis to update the IR and renders the rationale /
// citation via the finalizer prompt builder.
//
// memory/project_p1_3_deferred_items.md D7 names this as
// "MutableState.MarkHypothesis" — implementing it on AnalysisIR
// instead keeps the IR write encapsulated with the type that owns
// the field, and avoids storing an aliased *AnalysisIR pointer on
// MutableState (which would reach across the analyzer's
// single-writer invariant). The deferred memo will be updated to
// point at this location when P2.1 ships.
func (ir *AnalysisIR) MarkHypothesis(id string, status HypothesisStatus) error {
	if ir == nil {
		return fmt.Errorf("MarkHypothesis: nil AnalysisIR")
	}
	if id == "" {
		return fmt.Errorf("MarkHypothesis: empty hypothesis id")
	}
	switch status {
	case HypUnknown, HypConfirmed, HypRejected, HypInconclusive:
		// known status
	default:
		return fmt.Errorf("MarkHypothesis: unknown status %q (allowed: unknown, confirmed, rejected, inconclusive)", status)
	}
	for i := range ir.HypothesisSet {
		if ir.HypothesisSet[i].ID == id {
			ir.HypothesisSet[i].Status = status
			return nil
		}
	}
	return fmt.Errorf("MarkHypothesis: hypothesis id %q not found in HypothesisSet (size %d)", id, len(ir.HypothesisSet))
}

// ── RiskMatrix ──────────────────────────────────────────────────────────

type RiskMatrix struct {
	Security      RiskLevel `json:"security"`
	DataIntegrity RiskLevel `json:"data_integrity"`
	Compatibility RiskLevel `json:"compatibility"`
	Performance   RiskLevel `json:"performance"`
	Ops           RiskLevel `json:"ops"`
	Compliance    RiskLevel `json:"compliance"`
}

// RiskLevel is a 0..5 score with supporting free-text evidence.
// 0 = not relevant, 1 = trivial, 2 = minor, 3 = moderate,
// 4 = high, 5 = critical.
type RiskLevel struct {
	Level    int      `json:"level"`
	Evidence []string `json:"evidence,omitempty"`
}

// ── Quality Gate ────────────────────────────────────────────────────────

type GateReport struct {
	Passed    bool        `json:"passed"`
	Rejected  bool        `json:"rejected"`
	Retryable bool        `json:"retryable"`
	Checks    []GateCheck `json:"checks,omitempty"`
	// Fingerprint is a stable hash of the failure SHAPE (rule names
	// + rule prefixes from each failed check Detail). Empty when
	// Rejected==false. The orchestrator's analyze retry loop
	// (orchestrator.go::runAnalyzePhase) compares fingerprints
	// across attempts to detect a retry storm: when the SAME
	// fingerprint repeats ≥ ceil(maxRetries/2) consecutive
	// attempts, the LLM is stuck in a loop (each attempt
	// produces a structurally distinct emit but each new shape
	// fails the same gate combination). Early-exit to the
	// degraded path saves LLM round-trips and surfaces a
	// user-actionable diagnostic.
	//
	// Forensic anchor: 2026-05-10 chatpp-7d46dee4 log L1320 +
	// L2714 — TWO turns each burning the full 3-attempt budget on
	// the same subtopic_coherence gate. Pre-B6 the orchestrator
	// could not distinguish "LLM is converging" from "LLM is
	// stuck"; with the fingerprint it can.
	//
	// Design doc: docs/design/multirepo_entity_scope_separation.md §4.6.
	Fingerprint string `json:"fingerprint,omitempty"`
}

type GateCheck struct {
	Name      string  `json:"name"`
	Passed    bool    `json:"passed"`
	Score     float32 `json:"score"`
	Threshold float32 `json:"threshold"`
	Detail    string  `json:"detail,omitempty"`
}
