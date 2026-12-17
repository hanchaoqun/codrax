package tracequery

import (
	"context"
	"fmt"
)

// launch_ledger.go — HMC-04.3 slices 2–4 (engine only; no public view, no
// handoff): process generations, streamed launch observations from the
// versioned token table, and the instance / relation / endpoint assembly.
//
// Identity is built once over the whole artifact by one streaming pass
// (StreamScan, O(observations) memory, no index event budget); the user
// window only projects (launch_ledger_window.go). The ledger never ranks,
// never names a bottleneck or a dominant phase, never fills a gap and never
// substitutes an endpoint from another instance or another endpoint kind.
// Every cross-record binding is an exact integer or byte-equal machine-token
// comparison plus structural uniqueness; names and comm never participate.

// launchPoint is one physical row coordinate.
type launchPoint struct {
	Line int     `json:"line"`
	Ts   float64 `json:"ts"`
}

// launchGenerationKey identifies one host process generation: the host TGID
// plus the generation ordinal of its leader TID under the exact lifecycle
// signals of the incarnation guard (sched_wakeup_new reuse, reappearance
// after an X/Z exit). comm drift never advances it.
type launchGenerationKey struct {
	HostTGID int `json:"host_tgid"`
	Ordinal  int `json:"ordinal"`
}

func (k launchGenerationKey) String() string {
	return fmt.Sprintf("%d/g%d", k.HostTGID, k.Ordinal)
}

const (
	launchStartCreatedInCapture  = "created_in_capture"
	launchStartPoolSpecialized   = "pool_specialized"
	launchStartExistedBefore     = "existed_before_capture"
	launchStartUnknown           = "unknown"
	launchEndDiedInCapture       = "died_in_capture"
	launchEndAliveAtCaptureEnd   = "alive_at_capture_end"
	launchEndUnknown             = "unknown"
	launchNamespaceUnique        = "leader_emission_pair_unique"
	launchNamespaceSame          = "same_namespace"
	launchNamespaceAmbiguous     = "ambiguous_not_published"
	launchNamespaceNoEmission    = "no_leader_emission"
	launchVisibilityStandardRow  = "standard_row"
	launchRelationSameGeneration = "same_process_generation"
	launchRelationExactPackage   = "exact_package_token"
	launchRelationSelfReported   = "self_reported_package"
	launchRelationTimeOverlap    = "time_overlap_only"
)

// Completion states of one record (closed enum).
const (
	launchCompletionClosed = "closed"
	// launchCompletionOpenAtCaptureEnd: the begin is witnessed and the
	// capture ended with the record still open.
	launchCompletionOpenAtCaptureEnd = "open_at_capture_end"
	// launchCompletionBeginBeforeCapture: only the end is witnessed and no
	// row of the owner's host process precedes it in the capture, so the
	// begin necessarily predates the first captured row of that process.
	launchCompletionBeginBeforeCapture = "begin_before_capture"
	// launchCompletionEndOnlyInCapture: only the end is witnessed; the begin
	// is not in the capture for an unproven reason.
	launchCompletionEndOnlyInCapture = "end_only_in_capture"
	// launchCompletionOpenAtLifecycle: the begin is witnessed and the
	// emitting thread's generation ended (exit or reuse) before any end.
	launchCompletionOpenAtLifecycle = "open_at_lifecycle_boundary"
	// launchCompletionPairingReset: a malformed row of the emitter reset
	// exact pairing before any end.
	launchCompletionPairingReset = "pairing_reset_by_malformed_row"
	// launchCompletionAmbiguous: overlapping duplicate async begins of one
	// exact key; no pair is guessed.
	launchCompletionAmbiguous = "ambiguous_duplicate_begin"
	// launchCompletionInstant: an instant record (I action).
	launchCompletionInstant = "instant"
)

// Endpoint kinds (closed enum, design §5.5) and statuses.
const (
	launchEndpointNativeWindowFirstDraw = "native_window_first_draw_callback"
	launchEndpointSystemFirstFrame      = "system_first_frame_report"
	launchEndpointAppFirstFrame         = "app_first_frame_callback"
	launchEndpointAppFirstContentDraw   = "app_first_content_draw"
	launchEndpointSystemLaunchComplete  = "system_reported_launch_complete"
	launchEndpointDisplayPresented      = "display_presented"
	launchEndpointInteractive           = "interactive"

	launchStatusWitnessed    = "witnessed"
	launchStatusCandidate    = "candidate"
	launchStatusNotWitnessed = "not_witnessed"
	launchStatusAmbiguous    = "ambiguous"
)

// launchDuration separates a known zero from an unknown duration.
type launchDuration struct {
	Known bool    `json:"known"`
	Ms    float64 `json:"ms,omitempty"`
}

func launchDurationBetween(begin, end *launchPoint) launchDuration {
	if begin == nil || end == nil || end.Ts < begin.Ts {
		return launchDuration{}
	}
	return launchDuration{Known: true, Ms: (end.Ts - begin.Ts) * 1000}
}

// launchRecord is one token-matched source record (an observed phase, an
// anchor, an event, an endpoint witness or a system protocol record).
type launchRecord struct {
	Token      launchTokenID       `json:"token"`
	TID        int                 `json:"tid"`
	HostTGID   int                 `json:"host_tgid"`
	Generation launchGenerationKey `json:"generation"`
	PayloadPID int                 `json:"payload_pid,omitempty"`
	Name       string              `json:"name,omitempty"`
	Cookie     string              `json:"cookie,omitempty"`
	Begin      *launchPoint        `json:"begin,omitempty"`
	End        *launchPoint        `json:"end,omitempty"`
	Completion string              `json:"completion"`
	Duration   launchDuration      `json:"duration"`
	Package    string              `json:"package,omitempty"`
	Class      string              `json:"class,omitempty"`
	Number     int                 `json:"number,omitempty"`
	// ReportedType is relayed verbatim from a completion record (Q5).
	ReportedType string `json:"reported_type,omitempty"`
	Bundle       string `json:"bundle,omitempty"`
	AbilityName  string `json:"ability_name,omitempty"`
	Attachment   string `json:"attachment,omitempty"`
	// SourceText keeps a source-reported value verbatim (launchArgText).
	SourceText string `json:"source_text,omitempty"`
	// TargetGeneration is the live generation of the exact pid a system
	// report names (render-service first-frame report), at the report row.
	TargetGeneration *launchGenerationKey `json:"target_generation,omitempty"`
	Visibility       string               `json:"visibility"`

	tok      *launchToken
	asyncKey *traceMarkAsyncKey
}

func (r *launchRecord) firstPoint() launchPoint {
	if r.Begin != nil {
		return *r.Begin
	}
	if r.End != nil {
		return *r.End
	}
	return launchPoint{}
}

// launchNameRun is one recorded name of a generation leader (display only;
// the display name is elected by thread_display_identity.go at publication).
type launchProcessGeneration struct {
	Key         launchGenerationKey `json:"key"`
	StartKind   string              `json:"start_kind"`
	StartBasis  string              `json:"start_basis"`
	Start       *launchPoint        `json:"start,omitempty"`
	CreatorTID  int                 `json:"creator_tid,omitempty"`
	CreatorTGID int                 `json:"creator_tgid,omitempty"`
	EndKind     string              `json:"end_kind"`
	EndBasis    string              `json:"end_basis"`
	End         *launchPoint        `json:"end,omitempty"`
	FirstSeen   launchPoint         `json:"first_seen"`
	LastSeen    launchPoint         `json:"last_seen"`
	// NamespacePID is published only on the unique leader emission pair
	// (LCK-2 structural uniqueness); 0 otherwise.
	NamespacePID        int    `json:"namespace_pid,omitempty"`
	NamespaceBasis      string `json:"namespace_basis"`
	NamespaceCandidates []int  `json:"namespace_candidates,omitempty"`
	// Names are the leader's recorded names (scheduler payload runs and
	// row-header names), display material only.
	Names          []ThreadNameObservation `json:"names,omitempty"`
	NamesTruncated bool                    `json:"names_truncated,omitempty"`
	// Phases are generation-level observed phases (spawn hooks, attach,
	// application launch, container process bring-up before its anchor):
	// they belong to the generation and are never copied into an instance.
	Phases []launchRecord `json:"phases,omitempty"`
	// Specialization is the generation's first leader
	// AppSpawnExecuteClearEnvHook row (the spawn-pool child's
	// specialization), recorded on every start kind: a generation created
	// inside the capture carries both its creation (Start) and its
	// specialization. 0/nil when the generation has no such row.
	Specialization      *launchPoint `json:"specialization,omitempty"`
	SpecializationBasis string       `json:"specialization_basis,omitempty"`
	// DerivedIntervals are generation-level derived intervals bounded by
	// exact lifecycle/anchor references, listed separately and never folded
	// into an instance's derived phase: fork_to_specialization is the
	// interval from the creation row to the specialization row (the
	// spawn-pool wait), published whenever a specialization exists (its
	// begin is not witnessed when the creation is outside the capture).
	DerivedIntervals []launchDerivedPhase `json:"derived_intervals,omitempty"`
	// Events are process-scope event-type records (any thread of the host
	// process), never attributed to one instance.
	Events          []launchRecord `json:"events,omitempty"`
	EventsTruncated int            `json:"events_truncated,omitempty"`
	Derived         bool           `json:"derived"`
}

type launchEndpoint struct {
	Kind    string        `json:"kind"`
	Status  string        `json:"status"`
	Basis   string        `json:"basis"`
	At      *launchPoint  `json:"at,omitempty"`
	Witness *launchRecord `json:"witness,omitempty"`
	// Order is the witness row's order against the instance's anchor row
	// (system first-frame reports only; N5).
	Order string `json:"order,omitempty"`
}

// Report order against an instance's anchor row (N5).
const (
	launchOrderBeforeAnchor     = "before_launch_anchor"
	launchOrderFirstAfterAnchor = "first_after_launch_anchor"
	launchOrderAfterFirstReport = "after_first_report"
	launchOrderAfterAnchor      = "after_launch_anchor"
)

type launchGap struct {
	Begin       launchPoint    `json:"begin"`
	End         launchPoint    `json:"end"`
	Duration    launchDuration `json:"duration"`
	Attribution string         `json:"attribution"`
	Derived     bool           `json:"derived"`
}

// launchDerivedPhase is one native L1 protocol phase bounded by exact anchor
// references, published apart from the raw execution records.
type launchDerivedPhase struct {
	ID        string         `json:"id"`
	BeginRef  string         `json:"begin_ref"`
	EndRef    string         `json:"end_ref"`
	Begin     *launchPoint   `json:"begin,omitempty"`
	End       *launchPoint   `json:"end,omitempty"`
	Duration  launchDuration `json:"duration"`
	Status    string         `json:"status"`
	Derived   bool           `json:"derived"`
	Attribute string         `json:"attribute,omitempty"`
}

type launchInstance struct {
	ID         string              `json:"id"`
	Kind       launchProtocol      `json:"kind"`
	Generation launchGenerationKey `json:"generation"`
	Ordinal    int                 `json:"ordinal"`
	PayloadPID int                 `json:"payload_pid,omitempty"`
	Name       string              `json:"name,omitempty"`
	Cookie     string              `json:"cookie,omitempty"`
	Package    string              `json:"package,omitempty"`
	Class      string              `json:"class,omitempty"`
	Bundle     string              `json:"bundle,omitempty"`
	Anchor     launchRecord        `json:"anchor"`
	// Phases are the instance's own observed phases (leader records inside
	// its anchor segment); Gaps are the unattributed intervals between them.
	Phases        []launchRecord       `json:"phases,omitempty"`
	Gaps          []launchGap          `json:"gaps,omitempty"`
	DerivedPhases []launchDerivedPhase `json:"derived_phases,omitempty"`
	Endpoints     []launchEndpoint     `json:"endpoints"`
	// Observations are protocol records bound to this instance by an exact
	// basis (system launch records, desktop reports, pre-activity frames).
	Observations []launchRecord `json:"observations,omitempty"`
	ParentID     string         `json:"parent_id,omitempty"`
	// GenerationPhases states where the generation-level phases are: "own"
	// for the first instance of its generation, else
	// "first_launch_of_generation" (never "missing").
	GenerationPhases string `json:"generation_phases,omitempty"`
	// ReportedType is relayed from the bound completion record; never inferred.
	ReportedType       string `json:"reported_type,omitempty"`
	ReportedTypeBasis  string `json:"reported_type_basis,omitempty"`
	VendorColdAppStart string `json:"vendor_cold_app_start,omitempty"`
	// ProcessCreationOffsetMs is the lifecycle fact "process creation relative
	// to this launch's begin" for the exactly related process generation.
	ProcessCreationOffsetMs *float64 `json:"process_creation_offset_ms,omitempty"`
	PreActivityFrames       int      `json:"pre_activity_frame_callbacks,omitempty"`
	Visibility              string   `json:"visibility"`
	Derived                 bool     `json:"derived"`
}

type launchRelation struct {
	Basis string `json:"basis"`
	From  string `json:"from"`
	To    string `json:"to"`
	Exact bool   `json:"exact"`
	Note  string `json:"note,omitempty"`
}

type launchLedger struct {
	TokenTableVersion string                    `json:"token_table_version"`
	CaptureFirst      launchPoint               `json:"capture_first"`
	CaptureLast       launchPoint               `json:"capture_last"`
	LifecycleCaptured bool                      `json:"lifecycle_captured"`
	SwitchCaptured    bool                      `json:"switch_captured"`
	Complete          bool                      `json:"complete"`
	Generations       []launchProcessGeneration `json:"generations"`
	Instances         []launchInstance          `json:"instances"`
	Relations         []launchRelation          `json:"relations"`
	// Unattributed lists exact witnesses that no instance could take
	// (unknown reported pid, ambiguous self-report, frames before any
	// activity on a process without an instance ...).
	Unattributed []launchRecord `json:"unattributed,omitempty"`
	Caveats      []string       `json:"caveats,omitempty"`
	// SourceComments are source-table intervals relayed as typed comments
	// (typed_comment_only), never instances.
	SourceComments []launchSourceComment `json:"-"`
	// scan is the parse census of the one streaming pass (public result
	// header only).
	scan launchScanCensus
	// tsMin/tsMax bound every captured row's timestamp.
	tsMin, tsMax float64
}

type launchScanCensus struct {
	lines, scanned, events, unparsed, panics, regressions int
}

// ---------------------------------------------------------------------------
// Streaming builder.

type launchTidGen struct {
	tid     int
	ordinal int
}

type launchLifecycleFacts struct {
	creation    *launchPoint
	creatorTID  int
	creatorTGID int
	death       *launchPoint
	firstSeen   launchPoint
	lastSeen    launchPoint
	boundary    string
	names       threadDisplayAccumulator
	payloadPIDs map[int]bool
}

type launchSyncFrame struct {
	rec *launchRecord // nil for a non-token B kept for LIFO alignment
}

type launchLedgerBuilder struct {
	source    string
	tracker   *threadIncarnationTracker
	facts     map[launchTidGen]*launchLifecycleFacts
	ns        *nsSpanDerivation
	stacks    map[int][]launchSyncFrame
	async     *traceMarkAsyncPairer
	asyncRecs map[*launchRecord]bool
	records   []*launchRecord
	// processFirstRow is the first captured row of every host process
	// generation (any thread), for begin_before_capture proofs.
	processFirstRow map[launchGenerationKey]launchPoint
	first, last     launchPoint
	started         bool
	// minTs/maxTs bound every row's timestamp (rows need not be in time
	// order); the view's default window is [minTs, maxTs].
	minTs, maxTs  float64
	sawWakeupNew  bool
	sawSwitch     bool
	stackOverflow bool
	// hostlessTokenRows counts exact token rows whose header carries no host
	// TGID; no host process generation can own them (disclosed, not guessed).
	hostlessTokenRows int
	caveats           []string
	// app_startup source intervals by source row id, in first-row order
	// (slice 7; typed_comment_only).
	sourceComments     map[int64]*launchSourceComment
	sourceCommentOrder []int64
}

const (
	launchSyncStackCap      = 4096
	launchGenerationEvents  = 256
	launchLedgerSourceLabel = "launch-ledger"
)

func newLaunchLedgerBuilder() *launchLedgerBuilder {
	b := &launchLedgerBuilder{
		source:          launchLedgerSourceLabel,
		tracker:         newPerfGenerationTracker(),
		facts:           map[launchTidGen]*launchLifecycleFacts{},
		ns:              newNsSpanDerivation(),
		stacks:          map[int][]launchSyncFrame{},
		asyncRecs:       map[*launchRecord]bool{},
		processFirstRow: map[launchGenerationKey]launchPoint{},
	}
	b.async = newTraceMarkAsyncPairer(Query{}, nil, b.onAsyncPair)
	return b
}

// buildLaunchLedger is the internal entry point: one streaming pass over one
// artifact, then assembly.
func buildLaunchLedger(ctx context.Context, path string, flavor TraceFlavor) (*launchLedger, error) {
	b := newLaunchLedgerBuilder()
	idx, err := StreamScan(ctx, path, flavor, func(ev Event) bool {
		b.observe(ev)
		return true
	})
	if err != nil {
		return nil, err
	}
	ledger := b.finish()
	if idx != nil && len(idx.TraceArtifacts) > 1 {
		ledger.Complete = false
		ledger.Caveats = append(ledger.Caveats, fmt.Sprintf("launch_ledger_multi_artifact=true; artifacts=%d; process generations are built per physical capture and this ledger does not join artifacts", len(idx.TraceArtifacts)))
	}
	return ledger, nil
}

// generationOf is the current generation ordinal of a TID. A TID that has
// not yet appeared in any role is in its first generation: a row header that
// names a host TGID proves the process exists before its leader is seen.
func (b *launchLedgerBuilder) generationOf(tid int) int {
	if g := b.tracker.generationForPID(tid); g > 0 {
		return g
	}
	return 1
}

func (b *launchLedgerBuilder) factsFor(tid int) *launchLifecycleFacts {
	key := launchTidGen{tid: tid, ordinal: b.generationOf(tid)}
	f := b.facts[key]
	if f == nil {
		f = &launchLifecycleFacts{}
		b.facts[key] = f
	}
	return f
}

func (b *launchLedgerBuilder) observe(ev Event) {
	pt := launchPoint{Line: ev.Line, Ts: ev.Ts}
	if !b.started {
		b.first, b.started = pt, true
		b.minTs, b.maxTs = pt.Ts, pt.Ts
	}
	b.last = pt
	b.minTs, b.maxTs = min(b.minTs, pt.Ts), max(b.maxTs, pt.Ts)
	if ev.Type == EventSchedSwitch {
		b.sawSwitch = true
	}
	creation := schedWakeupStartsNewIncarnation(ev) && ev.WakeePID > 0
	if creation {
		b.sawWakeupNew = true
	}
	// Lifecycle first: a creation or reappearance row starts the new
	// generation at this row.
	conflicts := b.tracker.observeAll(ev, 0)
	for _, c := range conflicts {
		f := b.factsFor(c.PID)
		if f.boundary == "" {
			f.boundary = c.Signal
		}
	}
	if resetPID, reset := schedulerLifecycleResetPID(ev); reset {
		b.cutSync(resetPID, launchCompletionOpenAtLifecycle)
		b.observeAsyncLifecycle(resetPID, ev)
		if !creation {
			// The engine's lifecycle reset that is not a creation is the
			// thread's exit row (prev_state dead): this generation died here.
			// Any later row of the TID is a reappearance, so the tracker has
			// already moved it to a new generation: one death per facts.
			x := pt
			b.factsFor(resetPID).death = &x
		}
	}
	for _, pid := range schedulerEventRolePIDs(ev) {
		f := b.factsFor(pid)
		if f.firstSeen.Line == 0 {
			f.firstSeen = pt
		}
		f.lastSeen = pt
	}
	if creation {
		// The creation row is the first appearance of the wakee's (new)
		// generation: the tracker above advanced the generation of an
		// already-seen TID, so these facts are fresh. Its row emitter is the
		// creator.
		f := b.factsFor(ev.WakeePID)
		x := pt
		f.creation, f.creatorTID, f.creatorTGID = &x, ev.PID, ev.TGID
		f.names.creationLine = ev.Line
	}
	if ev.TGID > 0 {
		key := launchGenerationKey{HostTGID: ev.TGID, Ordinal: b.generationOf(ev.TGID)}
		if _, ok := b.processFirstRow[key]; !ok {
			b.processFirstRow[key] = pt
		}
	}
	switch ev.Type {
	case EventSchedSwitch:
		if ev.PrevPID > 0 {
			b.factsFor(ev.PrevPID).names.payload(ev.PrevComm, ev.Line, ev.Ts)
		}
		if ev.NextPID > 0 {
			b.factsFor(ev.NextPID).names.payload(ev.NextComm, ev.Line, ev.Ts)
		}
	case EventSchedWakeup, EventSchedWaking:
		if ev.WakeePID > 0 {
			b.factsFor(ev.WakeePID).names.payload(ev.WakeeComm, ev.Line, ev.Ts)
		}
	}
	if ev.PID > 0 {
		f := b.factsFor(ev.PID)
		f.names.header(ev.Comm, ev.Line, ev.Ts)
	}
	if ev.Type != EventTraceMark {
		return
	}
	if ev.Name == launchProcessIntervalEventName && ev.PluginFields != nil && ev.PluginFields.MarkerNameOrigin != nil {
		// A source-table interval row has no emitter: never a protocol record.
		b.observeSourceInterval(ev, ev.PluginFields.MarkerNameOrigin)
		return
	}
	b.ns.observe(&ev)
	if traceMarkEventMalformed(ev) {
		b.cutSync(ev.PID, launchCompletionPairingReset)
		for key, lane := range b.async.lanes {
			if _, ok := lane.emitters[ev.PID]; ok {
				b.markAsyncOpen(func(k traceMarkAsyncKey) bool { return k == key }, launchCompletionPairingReset)
			}
		}
		b.async.observeMalformed(b.source, ev.PID, ev)
		return
	}
	if ev.PID > 0 && ev.PID == ev.TGID && ev.SpanPID > 0 {
		// Only the leader's own B/E/C emissions vote for its host process's
		// namespace pid (LCK-2 emission set).
		switch ev.SpanAction {
		case "B", "E", "C":
			f := b.factsFor(ev.TGID)
			if f.payloadPIDs == nil {
				f.payloadPIDs = map[int]bool{}
			}
			if ev.SpanAction == "C" {
				// A counter votes only with a valid owner identity and a
				// numeric value; its owner is the row's payload pid.
				if sample := parseTraceCounterSample(ev); !sample.identityOK || !sample.numericValid {
					break
				}
			}
			f.payloadPIDs[ev.SpanPID] = true
		}
	}
	switch ev.SpanAction {
	case "B":
		b.observeBegin(ev, pt)
	case "E":
		b.observeEnd(ev, pt)
	case "S", "F":
		b.observeAsync(ev, pt)
	case "I":
		b.observeInstant(ev, pt)
	}
}

// newRecord builds a token record for a row when the row has a host process
// and the token's scope admits the row: leader tokens only on a leader row.
// This is the only scope gate; assembly reads one record list per generation.
func (b *launchLedgerBuilder) newRecord(ev Event, m launchTokenMatchResult) (*launchRecord, bool) {
	if ev.TGID <= 0 {
		b.hostlessTokenRows++
		return nil, false
	}
	if m.Token.Scope == launchScopeLeader && ev.PID != ev.TGID {
		return nil, false
	}
	rec := &launchRecord{
		Token:        m.Token.ID,
		TID:          ev.PID,
		HostTGID:     ev.TGID,
		Generation:   launchGenerationKey{HostTGID: ev.TGID, Ordinal: b.generationOf(ev.TGID)},
		PayloadPID:   ev.SpanPID,
		Package:      m.Package,
		Class:        m.Class,
		Number:       m.Number,
		ReportedType: m.ReportedType,
		Bundle:       m.Bundle,
		AbilityName:  m.AbilityName,
		Attachment:   m.Attachment,
		Visibility:   launchVisibilityStandardRow,
		tok:          m.Token,
	}
	if m.Token.Arg == launchArgText {
		rec.SourceText = m.Arg
	}
	if m.Token.Arg == launchArgPID && m.Number > 0 {
		rec.TargetGeneration = &launchGenerationKey{HostTGID: m.Number, Ordinal: b.generationOf(m.Number)}
	}
	return rec, true
}

func (b *launchLedgerBuilder) observeBegin(ev Event, pt launchPoint) {
	var frame launchSyncFrame
	if m, ok := matchLaunchToken("B", ev.SpanName, ev.TGID); ok {
		if rec, ok := b.newRecord(ev, m); ok {
			x := pt
			rec.Begin = &x
			rec.Completion = launchCompletionOpenAtCaptureEnd
			b.records = append(b.records, rec)
			frame.rec = rec
		}
	}
	stack := b.stacks[ev.PID]
	if len(stack) >= launchSyncStackCap {
		// Fail closed: an unbounded unclosed stack cannot keep exact LIFO.
		b.stackOverflow = true
		b.cutSync(ev.PID, launchCompletionPairingReset)
		stack = nil
	}
	b.stacks[ev.PID] = append(stack, frame)
}

func (b *launchLedgerBuilder) observeEnd(ev Event, pt launchPoint) {
	stack := b.stacks[ev.PID]
	if len(stack) == 0 {
		return
	}
	frame := stack[len(stack)-1]
	b.stacks[ev.PID] = stack[:len(stack)-1]
	if frame.rec == nil {
		return
	}
	if ev.Ts < frame.rec.Begin.Ts {
		// Same rule as the engine's sync pairer: a timestamp rollback mints
		// no duration.
		frame.rec.Completion = launchCompletionPairingReset
		return
	}
	x := pt
	frame.rec.End = &x
	frame.rec.Completion = launchCompletionClosed
	frame.rec.Duration = launchDurationBetween(frame.rec.Begin, frame.rec.End)
}

func (b *launchLedgerBuilder) cutSync(tid int, completion string) {
	stack := b.stacks[tid]
	for _, frame := range stack {
		if frame.rec != nil && frame.rec.End == nil {
			frame.rec.Completion = completion
		}
	}
	delete(b.stacks, tid)
}

func (b *launchLedgerBuilder) observeInstant(ev Event, pt launchPoint) {
	m, ok := matchLaunchToken("I", ev.SpanName, ev.TGID)
	if !ok {
		return
	}
	rec, ok := b.newRecord(ev, m)
	if !ok {
		return
	}
	x := pt
	rec.Begin, rec.End = &x, &x
	rec.Completion = launchCompletionInstant
	rec.Duration = launchDuration{Known: true}
	b.records = append(b.records, rec)
}

// Async S/F: the engine's own pairer (traceMarkAsyncPairer, owner keyed with
// the namespace host since NS-COLL-1) decides every pair; the builder only
// records which begins and ends it published, left open, cut or refused.
func (b *launchLedgerBuilder) observeAsync(ev Event, pt launchPoint) {
	m, ok := matchLaunchToken(ev.SpanAction, ev.SpanName, ev.TGID)
	if !ok {
		return
	}
	rec, ok := b.newRecord(ev, m)
	if !ok {
		return
	}
	key, ok := b.async.key(b.source, ev)
	if !ok {
		return
	}
	lane := b.async.lanes[key]
	rec.Name, rec.Cookie = ev.SpanName, ev.SpanValue
	x := pt
	if ev.SpanAction == "S" {
		rec.Begin = &x
		rec.Completion = launchCompletionOpenAtCaptureEnd
		k := key
		rec.asyncKey = &k
		b.records = append(b.records, rec)
		b.asyncRecs[rec] = true
		if lane != nil {
			// The pairer keeps a lane only while its cohort is open: a second
			// overlapping begin on one exact key makes the whole cohort
			// ambiguous; no pair is guessed.
			b.markAsyncOpen(func(k traceMarkAsyncKey) bool { return k == key }, launchCompletionAmbiguous)
		}
		b.async.observeEndpoint(b.source, ev)
		return
	}
	if lane == nil {
		// No open cohort on this exact key: an end whose begin is not in the
		// capture (or not provably so).
		rec.End = &x
		rec.Completion = launchCompletionEndOnlyInCapture
		if first, ok := b.processFirstRow[rec.Generation]; ok && first.Line == pt.Line {
			// No row of the owner's host process precedes this end: its begin
			// predates the process's first captured row.
			rec.Completion = launchCompletionBeginBeforeCapture
		}
		b.records = append(b.records, rec)
	}
	b.async.observeEndpoint(b.source, ev)
}

// markAsyncOpen re-labels every still-open async begin whose exact key
// matches.
func (b *launchLedgerBuilder) markAsyncOpen(match func(traceMarkAsyncKey) bool, completion string) {
	for r := range b.asyncRecs {
		if r.End == nil && r.asyncKey != nil && match(*r.asyncKey) {
			r.Completion = completion
			delete(b.asyncRecs, r)
		}
	}
}

func (b *launchLedgerBuilder) onAsyncPair(pair traceMarkAsyncPair) {
	for r := range b.asyncRecs {
		if r.End == nil && r.Begin != nil && r.Begin.Line == pair.start.Line {
			x := launchPoint{Line: pair.end.Line, Ts: pair.end.Ts}
			r.End = &x
			r.Completion = launchCompletionClosed
			r.Duration = launchDurationBetween(r.Begin, r.End)
			delete(b.asyncRecs, r)
			return
		}
	}
}

func (b *launchLedgerBuilder) observeAsyncLifecycle(resetPID int, ev Event) {
	lifecycle := traceMarkAsyncLifecycleKey{source: b.source, pid: resetPID}
	b.markAsyncOpen(func(k traceMarkAsyncKey) bool { return k.owner.lifecycleKey() == lifecycle }, launchCompletionOpenAtLifecycle)
	b.async.observeLifecycle(b.source, resetPID, ev)
}
