package tracequery

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// launch_instances_view.go — HMC-04.3 slice 5: the public view
// launch_instances over the whole-capture launch records
// (launch_ledger*.go). The view only selects and projects: identity, every
// endpoint and every relation come from the one whole-capture build; the
// window and the pid choose what is listed, never what an instance is.
// Nothing is ranked, no phase or gap is named a cause, and every cap states
// its omission as a typed count.

const ViewLaunchInstances = "launch_instances"

// Display caps (R-391-5 Q9). Each list states its omitted count.
const (
	LaunchInstancesInstanceCap = 12
	LaunchInstancesRecordCap   = 16
	LaunchInstancesRelationCap = 24
	LaunchInstancesHostCap     = 24
)

// The single teaching source of the view (R-391-5 ②, U-391-2 ④). The
// explorer's surfaces that every request carries (the tool schema's view
// description, the skill view row, the capability rows) read the short
// selection row LaunchInstancesTeaching. The field legend, one definition of
// every typed word the view publishes, travels with the view's result: once
// at the head of every launch_instances tool result and once at the head of
// the answer-stage launch section. Typed public words only.
const (
	// LaunchInstancesTeaching is the view's selection row: what it lists, its
	// parameters and its default window.
	LaunchInstancesTeaching = "launch_instances lists app launch instances recognised from exact launch protocol rows over the whole capture, with their records, phases, endpoints and exact relations; the window only selects which instances are listed and adds in-window lengths beside the full ones. Parameters: time_start/time_end and an optional process pid (the launched app's process id; it also lists instances tied to that process by an exact relation, and without pid every instance in the window is listed with a per-process count); thread, line and name filters are not accepted. Pass the question's window; without time_start/time_end the window is the whole capture."
	// LaunchInstancesCompletionTeaching defines every public completion
	// value (R-391-5 Q1).
	LaunchInstancesCompletionTeaching = "Record completion: closed = begin and end both recorded; open = begin recorded and the capture ended before any end; begin_before_capture = only the end is recorded and no earlier row of the owning process exists, so the begin predates the capture; end_only_in_capture = only the end is recorded and why the begin is missing is not known; open_at_lifecycle_boundary = begin recorded and the thread that wrote it (for an async record, its owning process) exited or its id was reused before any end; pairing_reset_by_malformed_row = begin recorded and a malformed row of the same emitter reset exact pairing before any end; ambiguous_duplicate_begin = overlapping duplicate begins of one exact key, so no pair is chosen; instant = a single instant record."
	// launchTeachingInstance defines every typed word of an instance and of
	// its process (R-391-5 Q1; the launch type is relayed only, Q5).
	launchTeachingInstance = "Instance kind: native_ability = an application ability launch; native_extension = an extension launch; container_process = a container app process start; container_activity = an activity start in a container app process; container_system_launch = the container system's launch record of one package; desktop_scene = a desktop icon scene. listed_by: target_process = an instance of the selected process; exact_relation = tied to a listed instance by an exact relation. reported_type is the launch type relayed verbatim from this launch's completion record; reported_type_basis: relayed_from_completion_record = taken from that record; no_completion_record = no such record exists; completion_record_not_bindable_launch_not_unique = one exists but its package has several launches; conflicting_completion_records_not_relayed = the bound records disagree. vendor_cold_app_start is the record completion of the vendor's own cold-app-start record bound to this launch, or absent = no such record; not_bindable_launch_not_unique = one exists but its package has several launches; ambiguous_multiple_records = several are bound; it describes that record only and is not the launch type. Process-level phases are listed once, under the process: process_phases_at: own = this is the process's first launch; first_launch_of_generation = they belong to the process's first launch. A process's start_kind: created_in_capture = its creation row is captured; pool_specialized = a pre-started pool process was specialized for the app inside the capture; existed_before_capture = present without a creation row; unknown = the capture cannot decide; end_kind: died_in_capture = its exit row is captured; alive_at_capture_end = no exit row up to the capture end; unknown as for start_kind. namespace_pid is the pid the process writes in its own launch rows: same_namespace = that pid is its host pid; leader_emission_pair_unique = one other pid, which belongs to this host process alone; ambiguous_not_published = other pids that do not belong to it alone, so none is stated; no_leader_emission = it writes none. A source-table comment row (visibility typed_comment_only = relayed from a source table's own interval) is never a launch instance and is never compared with a protocol record; its owner_issue: null_reference = the row names no owning process; invalid_reference = the row's owner is not a valid process reference; either way the row's process is unknown."
	// launchTeachingDerived defines every derived-phase status (R-391-5 Q1).
	launchTeachingDerived   = "A derived phase (process_create, app_ability_load, business_init, page_load, page_refresh; for a process, fork_to_specialization) spans two exact rows; status: witnessed = both rows recorded in order; begin_not_witnessed = only its end row is recorded; end_not_witnessed = only its begin row is recorded; not_witnessed = neither row is recorded; belongs_to_first_launch_of_generation = a process-level phase stated on the process's first launch; end_precedes_begin means its end row precedes its begin row, so no length exists."
	launchTeachingEndpoints = "Endpoints: witnessed = an exact row bound to this instance; candidate = an exact row that cannot be bound to one instance alone; ambiguous = several exact rows qualify and none is structurally unique, so none is bound; not_witnessed = no such row, with the reason. A first-frame report is listed with its order against the instance's launch row (before_launch_anchor, first_after_launch_anchor, after_first_report, after_launch_anchor): with several launches in one process every report stays a candidate; with one launch only the first report after its launch row is witnessed. interactive stays not_witnessed unless an exact interactive record exists. Relations: same_process_generation, self_reported_package and exact_package_token are exact; time_overlap_only means only that the times overlap, never ownership or cause."
	launchTeachingWindow    = "Window relations: inside, begins_before, ends_after, spans, outside, end_only (only the end is recorded, at or after the window start, and whether the record began inside the window is unknown), begins_before_end_unknown and ends_after_begin_unknown (the only recorded side lies before or after the window and the other side is unknown, so the record may reach into the window); in-window lengths are given only when both clipped ends are proven, an absent length is unknown, not 0, and a record outside the window has in-window length 0."
	launchTeachingLimits    = "Gaps between recorded phases are unattributed. The launch type is relayed verbatim from the system record, never inferred. No phase, gap or duration is a cause and the longest phase is not a bottleneck; other launches interleaved in time are separate instances and never counted into this one. Lists are capped (instances 12 per query, 16 records per list, relations 24), each with its omitted count; a missing row is not an absent fact. complete=false means some launch protocol rows of the capture could not be admitted or exactly paired (a caveat says which), so instances or records may be missing."
	launchTeachingAsync     = "Async records pair by " + AsyncSpanPairingRule + "."

	// LaunchInstancesLegend is the field legend: every part a listed instance
	// is stated in, each typed word defined once (LaunchPublicWordFields).
	// The answer-stage launch section states it once per section.
	LaunchInstancesLegend = LaunchInstancesCompletionTeaching + " " + launchTeachingInstance + " " + launchTeachingDerived + " " + launchTeachingEndpoints + " " + launchTeachingWindow + " " + launchTeachingLimits
	// LaunchInstancesResultTeaching heads every launch_instances tool result
	// once: the field legend and the async pairing rule (N2), which the
	// explorer read in the view description before the legend moved to the
	// result.
	LaunchInstancesResultTeaching = LaunchInstancesLegend + " " + launchTeachingAsync

	// AsyncSpanPairingRule is the one statement of async S/F pairing
	// (N2): the marker pid, name and cookie within one source, and within one
	// host process when the row header names one.
	AsyncSpanPairingRule = "marker pid + name + cookie within one source and one host process (a begin and an end written by different host processes, as named by their row headers, never pair)"
)

// The machine values of LaunchInstancesResult.MembershipAuthority: the basis
// a launch query's pid resolved by (NS-COLL-1). They are typed identity
// bases, never model-facing words; the text states them in plain language.
const (
	LaunchPIDBasisHostProcess           = processScopeBasisHostTGID
	LaunchPIDBasisHostProcessSliceOnly  = processScopeBasisHostTGID + "_slice_only"
	LaunchPIDBasisContainerPIDUnique    = processScopeBasisNamespacePID
	LaunchPIDBasisContainerPIDAmbiguous = processScopeBasisNamespaceAmbiguous
)

// Public completion value of an internal record completion.
func launchPublicCompletion(c string) string {
	if c == launchCompletionOpenAtCaptureEnd {
		return "open"
	}
	return c
}

type LaunchInstancesWindow struct {
	StartTs float64 `json:"start_ts"`
	EndTs   float64 `json:"end_ts"`
}

type LaunchPointView struct {
	Line int     `json:"line"`
	Ts   float64 `json:"ts"`
}

// LaunchRecordView is one exact protocol record. Record is the protocol
// text that matched (the source row's own text); typed arguments are listed
// separately. A nil duration is unknown, never 0.
type LaunchRecordView struct {
	Record         string           `json:"record"`
	Role           string           `json:"role,omitempty"`
	TID            int              `json:"tid,omitempty"`
	HostPID        int              `json:"host_pid,omitempty"`
	PayloadPID     int              `json:"payload_pid,omitempty"`
	Begin          *LaunchPointView `json:"begin,omitempty"`
	End            *LaunchPointView `json:"end,omitempty"`
	Completion     string           `json:"completion"`
	DurationMs     *float64         `json:"duration_ms,omitempty"`
	WindowRelation string           `json:"window_relation"`
	InWindowMs     *float64         `json:"in_window_ms,omitempty"`
	Package        string           `json:"package,omitempty"`
	Class          string           `json:"class,omitempty"`
	Number         int              `json:"number,omitempty"`
	ReportedType   string           `json:"reported_type,omitempty"`
	Bundle         string           `json:"bundle,omitempty"`
	AbilityName    string           `json:"ability_name,omitempty"`
	SourceText     string           `json:"source_text,omitempty"`
	ReportedPID    int              `json:"reported_pid,omitempty"`
	Visibility     string           `json:"visibility"`
}

type LaunchEndpointView struct {
	Kind           string            `json:"kind"`
	Status         string            `json:"status"`
	Basis          string            `json:"basis"`
	Order          string            `json:"order,omitempty"`
	At             *LaunchPointView  `json:"at,omitempty"`
	WindowRelation string            `json:"window_relation,omitempty"`
	Witness        *LaunchRecordView `json:"witness,omitempty"`
}

type LaunchGapView struct {
	Begin          LaunchPointView `json:"begin"`
	End            LaunchPointView `json:"end"`
	DurationMs     *float64        `json:"duration_ms,omitempty"`
	Attribution    string          `json:"attribution"`
	WindowRelation string          `json:"window_relation"`
	InWindowMs     *float64        `json:"in_window_ms,omitempty"`
}

type LaunchDerivedPhaseView struct {
	Phase          string           `json:"phase"`
	Status         string           `json:"status"`
	BeginRecord    string           `json:"begin_record,omitempty"`
	EndRecord      string           `json:"end_record,omitempty"`
	Begin          *LaunchPointView `json:"begin,omitempty"`
	End            *LaunchPointView `json:"end,omitempty"`
	DurationMs     *float64         `json:"duration_ms,omitempty"`
	WindowRelation string           `json:"window_relation,omitempty"`
	InWindowMs     *float64         `json:"in_window_ms,omitempty"`
	BelongsTo      string           `json:"belongs_to,omitempty"`
}

type LaunchInstanceView struct {
	ID                        string                   `json:"id"`
	Kind                      string                   `json:"kind"`
	HostPID                   int                      `json:"host_pid"`
	ProcessGeneration         int                      `json:"process_generation"`
	Ordinal                   int                      `json:"ordinal"`
	ListedBy                  string                   `json:"listed_by"`
	WindowRelation            string                   `json:"window_relation"`
	PayloadPID                int                      `json:"payload_pid,omitempty"`
	Name                      string                   `json:"name,omitempty"`
	Cookie                    string                   `json:"cookie,omitempty"`
	Package                   string                   `json:"package,omitempty"`
	Class                     string                   `json:"class,omitempty"`
	Bundle                    string                   `json:"bundle,omitempty"`
	Anchor                    LaunchRecordView         `json:"launch_record"`
	Phases                    []LaunchRecordView       `json:"phases,omitempty"`
	OmittedPhases             int                      `json:"omitted_phases,omitempty"`
	Gaps                      []LaunchGapView          `json:"gaps,omitempty"`
	OmittedGaps               int                      `json:"omitted_gaps,omitempty"`
	DerivedPhases             []LaunchDerivedPhaseView `json:"derived_phases,omitempty"`
	Endpoints                 []LaunchEndpointView     `json:"endpoints"`
	OmittedEndpoints          int                      `json:"omitted_endpoints,omitempty"`
	Observations              []LaunchRecordView       `json:"observations,omitempty"`
	OmittedObservations       int                      `json:"omitted_observations,omitempty"`
	ParentID                  string                   `json:"parent_id,omitempty"`
	GenerationPhases          string                   `json:"process_phases_at,omitempty"`
	ReportedType              string                   `json:"reported_type,omitempty"`
	ReportedTypeBasis         string                   `json:"reported_type_basis,omitempty"`
	VendorColdAppStart        string                   `json:"vendor_cold_app_start,omitempty"`
	ProcessCreationOffsetMs   *float64                 `json:"process_creation_offset_ms,omitempty"`
	PreActivityFrameCallbacks int                      `json:"pre_activity_frame_callbacks,omitempty"`
	Visibility                string                   `json:"visibility"`
}

type LaunchGenerationView struct {
	HostPID           int                      `json:"host_pid"`
	ProcessGeneration int                      `json:"process_generation"`
	StartKind         string                   `json:"start_kind"`
	StartBasis        string                   `json:"start_basis"`
	Start             *LaunchPointView         `json:"start,omitempty"`
	CreatorTID        int                      `json:"creator_tid,omitempty"`
	CreatorPID        int                      `json:"creator_pid,omitempty"`
	Specialization    *LaunchPointView         `json:"specialization,omitempty"`
	EndKind           string                   `json:"end_kind"`
	End               *LaunchPointView         `json:"end,omitempty"`
	NamespacePID      int                      `json:"namespace_pid,omitempty"`
	NamespaceBasis    string                   `json:"namespace_basis"`
	Names             []string                 `json:"names,omitempty"`
	OmittedNames      int                      `json:"omitted_names,omitempty"`
	Intervals         []LaunchDerivedPhaseView `json:"intervals,omitempty"`
	Phases            []LaunchRecordView       `json:"phases,omitempty"`
	OmittedPhases     int                      `json:"omitted_phases,omitempty"`
	Events            []LaunchRecordView       `json:"events,omitempty"`
	OmittedEvents     int                      `json:"omitted_events,omitempty"`
	EventsBeyondKept  int                      `json:"events_beyond_retention,omitempty"`
}

type LaunchRelationView struct {
	Relation string `json:"relation"`
	From     string `json:"from"`
	To       string `json:"to"`
	Exact    bool   `json:"exact"`
	Note     string `json:"note,omitempty"`
}

type LaunchHostCount struct {
	HostPID   int `json:"host_pid"`
	Instances int `json:"instances"`
}

// LaunchSourceCommentRow is a source-table interval relayed as a typed
// comment (typed_comment_only): it never becomes an instance, an endpoint or
// a phase.
type LaunchSourceCommentRow struct {
	Table          string           `json:"table"`
	Name           string           `json:"name,omitempty"`
	NameStatus     string           `json:"name_status,omitempty"`
	RowID          int64            `json:"row_id"`
	OwnerPID       int              `json:"owner_pid,omitempty"`
	OwnerIssue     string           `json:"owner_issue,omitempty"`
	StartNS        int64            `json:"start_ns"`
	EndNS          int64            `json:"end_ns"`
	Begin          *LaunchPointView `json:"begin_row,omitempty"`
	End            *LaunchPointView `json:"end_row,omitempty"`
	WindowRelation string           `json:"window_relation"`
	Visibility     string           `json:"visibility"`
}

type LaunchInstancesCounts struct {
	CaptureInstances      int `json:"capture_instances"`
	TargetInstances       int `json:"target_instances"`
	OutsideWindow         int `json:"target_instances_outside_window"`
	WindowInstances       int `json:"window_instances"`
	ListedInstances       int `json:"listed_instances"`
	OmittedInstances      int `json:"omitted_instances"`
	WindowRelations       int `json:"window_relations"`
	ListedRelations       int `json:"listed_relations"`
	OmittedRelations      int `json:"omitted_relations"`
	WindowUnattributed    int `json:"window_unattributed_records"`
	ListedUnattributed    int `json:"listed_unattributed_records"`
	OmittedUnattributed   int `json:"omitted_unattributed_records"`
	WindowSourceComments  int `json:"window_source_comment_rows"`
	ListedSourceComments  int `json:"listed_source_comment_rows"`
	OmittedSourceComments int `json:"omitted_source_comment_rows"`
	OwnerUnknownComments  int `json:"source_comment_rows_owner_unknown,omitempty"`
	Hosts                 int `json:"hosts"`
	ListedHosts           int `json:"listed_hosts"`
	OmittedHosts          int `json:"omitted_hosts"`
	ListedGenerations     int `json:"listed_process_generations"`
}

// LaunchInstancesResult is the published view. Status "unavailable" carries
// a typed reason and no partial listing.
type LaunchInstancesResult struct {
	Status              string                   `json:"status"`
	Reason              string                   `json:"reason,omitempty"`
	SourcePath          string                   `json:"source_path"`
	Window              LaunchInstancesWindow    `json:"window"`
	TargetScope         string                   `json:"target_scope,omitempty"`
	TargetPID           int                      `json:"target_pid,omitempty"`
	TargetHostPID       int                      `json:"target_host_pid,omitempty"`
	MembershipAuthority string                   `json:"membership_authority,omitempty"`
	ProtocolVersion     string                   `json:"protocol_table_version"`
	Complete            bool                     `json:"complete"`
	Capture             LaunchInstancesWindow    `json:"capture"`
	Hosts               []LaunchHostCount        `json:"hosts,omitempty"`
	Instances           []LaunchInstanceView     `json:"instances"`
	Generations         []LaunchGenerationView   `json:"process_generations,omitempty"`
	Relations           []LaunchRelationView     `json:"relations,omitempty"`
	Unattributed        []LaunchRecordView       `json:"unattributed_records,omitempty"`
	SourceComments      []LaunchSourceCommentRow `json:"source_comment_rows,omitempty"`
	Counts              LaunchInstancesCounts    `json:"counts"`
	Caveats             []string                 `json:"caveats,omitempty"`
}

// ValidLaunchInstances is the structural publication check shared by the
// producer and every decoder.
func ValidLaunchInstances(p LaunchInstancesResult) bool {
	switch p.Status {
	case "available":
		return p.ProtocolVersion == launchTokenTableVersion && p.Instances != nil && len(p.Instances) == p.Counts.ListedInstances &&
			len(p.Instances) <= LaunchInstancesInstanceCap && p.Counts.ListedInstances+p.Counts.OmittedInstances == p.Counts.WindowInstances &&
			len(p.Relations) == p.Counts.ListedRelations && p.Counts.ListedRelations+p.Counts.OmittedRelations == p.Counts.WindowRelations &&
			len(p.Unattributed) == p.Counts.ListedUnattributed && p.Counts.ListedUnattributed+p.Counts.OmittedUnattributed == p.Counts.WindowUnattributed &&
			len(p.SourceComments) == p.Counts.ListedSourceComments && p.Counts.ListedSourceComments+p.Counts.OmittedSourceComments == p.Counts.WindowSourceComments &&
			len(p.Hosts) == p.Counts.ListedHosts && p.Counts.ListedHosts+p.Counts.OmittedHosts == p.Counts.Hosts &&
			p.Window.EndTs >= p.Window.StartTs
	case "unavailable":
		return p.Reason != "" && len(p.Instances) == 0
	}
	return false
}

var launchTokenTextByID = func() map[launchTokenID]*launchToken {
	out := map[launchTokenID]*launchToken{}
	for i := range launchTokenTableV1 {
		out[launchTokenTableV1[i].ID] = &launchTokenTableV1[i]
	}
	return out
}()

func launchRecordToken(r launchRecord) *launchToken {
	if r.tok != nil {
		return r.tok
	}
	return launchTokenTextByID[r.Token]
}

func launchPointView(p *launchPoint) *LaunchPointView {
	if p == nil {
		return nil
	}
	return &LaunchPointView{Line: p.Line, Ts: p.Ts}
}

// launchDurationView: a known length in ms, rounded to the microsecond of
// the source timestamps; nil when unknown (never 0).
func launchDurationView(d launchDuration) *float64 {
	if !d.Known {
		return nil
	}
	x := launchRoundMs(d.Ms)
	return &x
}

func launchRoundMs(ms float64) float64 {
	return math.Round(ms*1000) / 1000
}

func launchRecordView(r launchRecord, w launchWindow, l *launchLedger) LaunchRecordView {
	v := LaunchRecordView{TID: r.TID, HostPID: r.HostTGID, PayloadPID: r.PayloadPID, Begin: launchPointView(r.Begin), End: launchPointView(r.End),
		Completion: launchPublicCompletion(r.Completion), DurationMs: launchDurationView(r.Duration), Package: r.Package, Class: r.Class,
		Number: r.Number, ReportedType: r.ReportedType, Bundle: r.Bundle, AbilityName: r.AbilityName, SourceText: r.SourceText, Visibility: r.Visibility}
	if tok := launchRecordToken(r); tok != nil {
		v.Record, v.Role = tok.Text, string(tok.Role)
	}
	if r.TargetGeneration != nil {
		v.ReportedPID = r.TargetGeneration.HostTGID
	}
	v.WindowRelation, v.InWindowMs = launchWindowFacts(r, w, l)
	return v
}

// launchWindowFacts is a record's window relation and in-window length; a
// record proven outside the window has a known zero in-window length.
func launchWindowFacts(r launchRecord, w launchWindow, l *launchLedger) (string, *float64) {
	rel, in := launchRecordWindowRelation(r, w, l)
	if rel == launchWindowOutside {
		in = launchDuration{Known: true}
	}
	return rel, launchDurationView(in)
}

// launchPublicBasis is the published form of a basis: a protocol table row
// id becomes the row's protocol text (the source record name); every other
// basis is already a public reason.
func launchPublicBasis(basis string) string {
	if tok := launchTokenTextByID[launchTokenID(basis)]; tok != nil {
		return tok.Text
	}
	return basis
}

// launchPublicRef names a derived phase bound by the protocol text of its
// bounding record and side (never an internal row id).
func launchPublicRef(ref string) string {
	if basis, ok := strings.CutPrefix(ref, "generation_start:"); ok {
		return "process start (" + launchPublicBasis(basis) + ")"
	}
	id, side, ok := strings.Cut(ref, ":")
	if !ok {
		return ""
	}
	tok := launchTokenTextByID[launchTokenID(id)]
	if tok == nil {
		return ""
	}
	return tok.Text + " " + side
}

func launchDerivedView(d launchDerivedPhase, w launchWindow, l *launchLedger) LaunchDerivedPhaseView {
	v := LaunchDerivedPhaseView{Phase: d.ID, Status: d.Status, BeginRecord: launchPublicRef(d.BeginRef), EndRecord: launchPublicRef(d.EndRef),
		Begin: launchPointView(d.Begin), End: launchPointView(d.End), DurationMs: launchDurationView(d.Duration), BelongsTo: d.Attribute}
	if d.Begin == nil && d.End == nil {
		// No row of the phase was recorded: no window relation exists.
		return v
	}
	// A derived phase has no record completion: its window relation reads
	// the witnessed rows only.
	r := launchRecord{Begin: d.Begin, End: d.End}
	if d.Status == "end_precedes_begin" {
		// Both rows exist but out of order: no interval to project.
		r.End = nil
	}
	v.WindowRelation, v.InWindowMs = launchWindowFacts(r, w, l)
	return v
}

func launchRecordViews(records []launchRecord, w launchWindow, l *launchLedger) ([]LaunchRecordView, int) {
	var out []LaunchRecordView
	for i, r := range records {
		if i == LaunchInstancesRecordCap {
			return out, len(records) - i
		}
		out = append(out, launchRecordView(r, w, l))
	}
	return out, 0
}

func launchInstanceView(inst launchInstance, listedBy, relation string, w launchWindow, l *launchLedger) LaunchInstanceView {
	v := LaunchInstanceView{ID: inst.ID, Kind: string(inst.Kind), HostPID: inst.Generation.HostTGID, ProcessGeneration: inst.Generation.Ordinal,
		Ordinal: inst.Ordinal, ListedBy: listedBy, WindowRelation: relation, PayloadPID: inst.PayloadPID, Name: inst.Name, Cookie: inst.Cookie,
		Package: inst.Package, Class: inst.Class, Bundle: inst.Bundle, Anchor: launchRecordView(inst.Anchor, w, l), ParentID: inst.ParentID,
		GenerationPhases: inst.GenerationPhases, ReportedType: inst.ReportedType, ReportedTypeBasis: inst.ReportedTypeBasis,
		VendorColdAppStart: launchPublicCompletion(inst.VendorColdAppStart), PreActivityFrameCallbacks: inst.PreActivityFrames, Visibility: inst.Visibility,
		Endpoints: []LaunchEndpointView{}}
	if inst.ProcessCreationOffsetMs != nil {
		x := launchRoundMs(*inst.ProcessCreationOffsetMs)
		v.ProcessCreationOffsetMs = &x
	}
	v.Phases, v.OmittedPhases = launchRecordViews(inst.Phases, w, l)
	v.Observations, v.OmittedObservations = launchRecordViews(inst.Observations, w, l)
	for i, g := range inst.Gaps {
		if i == LaunchInstancesRecordCap {
			v.OmittedGaps = len(inst.Gaps) - i
			break
		}
		b, e := g.Begin, g.End
		rel, in := launchWindowFacts(launchRecord{Begin: &b, End: &e, Completion: launchCompletionClosed}, w, l)
		v.Gaps = append(v.Gaps, LaunchGapView{Begin: LaunchPointView{b.Line, b.Ts}, End: LaunchPointView{e.Line, e.Ts}, DurationMs: launchDurationView(g.Duration),
			Attribution: g.Attribution, WindowRelation: rel, InWindowMs: in})
	}
	for _, d := range inst.DerivedPhases {
		v.DerivedPhases = append(v.DerivedPhases, launchDerivedView(d, w, l))
	}
	for i, ep := range inst.Endpoints {
		if i == LaunchInstancesRecordCap {
			v.OmittedEndpoints = len(inst.Endpoints) - i
			break
		}
		ev := LaunchEndpointView{Kind: ep.Kind, Status: ep.Status, Basis: ep.Basis, Order: ep.Order, At: launchPointView(ep.At), WindowRelation: launchPointWindowRelation(ep.At, w)}
		if ep.Witness != nil {
			wv := launchRecordView(*ep.Witness, w, l)
			ev.Witness = &wv
		}
		v.Endpoints = append(v.Endpoints, ev)
	}
	return v
}

func launchGenerationView(g launchProcessGeneration, w launchWindow, l *launchLedger) LaunchGenerationView {
	v := LaunchGenerationView{HostPID: g.Key.HostTGID, ProcessGeneration: g.Key.Ordinal, StartKind: g.StartKind, StartBasis: launchPublicBasis(g.StartBasis),
		Start: launchPointView(g.Start), CreatorTID: g.CreatorTID, CreatorPID: g.CreatorTGID, Specialization: launchPointView(g.Specialization),
		EndKind: g.EndKind, End: launchPointView(g.End), NamespacePID: g.NamespacePID, NamespaceBasis: g.NamespaceBasis, EventsBeyondKept: g.EventsTruncated}
	const nameCap = 4
	for i, n := range g.Names {
		if i == nameCap {
			v.OmittedNames = len(g.Names) - i
			break
		}
		v.Names = append(v.Names, n.Comm)
	}
	for _, d := range g.DerivedIntervals {
		v.Intervals = append(v.Intervals, launchDerivedView(d, w, l))
	}
	v.Phases, v.OmittedPhases = launchRecordViews(g.Phases, w, l)
	v.Events, v.OmittedEvents = launchRecordViews(g.Events, w, l)
	return v
}

// launchInstancesScope is the listing scope of one query.
type launchInstancesScope struct {
	all      bool
	host     int
	identity processScopeIdentity
}

// projectLaunchInstances builds the public view of one ledger for one
// window and scope.
func projectLaunchInstances(l *launchLedger, path string, w launchWindow, pid int, scope launchInstancesScope) LaunchInstancesResult {
	out := LaunchInstancesResult{Status: "available", SourcePath: path, Window: LaunchInstancesWindow{w.Start, w.End}, ProtocolVersion: l.TokenTableVersion,
		Complete: l.Complete, Capture: LaunchInstancesWindow{l.CaptureFirst.Ts, l.CaptureLast.Ts}, Instances: []LaunchInstanceView{},
		Caveats: append([]string(nil), l.Caveats...)}
	if pid > 0 {
		out.TargetPID, out.TargetScope = pid, TargetScopeProcess
		out.TargetHostPID, out.MembershipAuthority = scope.host, scope.identity.authority()
		out.Caveats = append(out.Caveats, processScopeIdentityCaveats(scope.identity)...)
	}
	out.Counts.CaptureInstances = len(l.Instances)
	byID := map[string]int{}
	for i, inst := range l.Instances {
		byID[inst.ID] = i
	}
	// Scope: the target host's instances, then instances tied to one of them
	// (or to the host's generation) by an exact relation.
	listedBy := map[string]string{}
	for _, inst := range l.Instances {
		if scope.all || scope.host > 0 && inst.Generation.HostTGID == scope.host {
			listedBy[inst.ID] = "target_process"
		}
	}
	if !scope.all && scope.host > 0 {
		// The closure over exact relations stays exact: a system launch
		// self-reported by the target generation, the desktop scene of the
		// same package token, the activities of one generation.
		hostGen := func(ref string) bool {
			key, ok := strings.CutPrefix(ref, "generation:")
			if !ok {
				return false
			}
			host, _, _ := strings.Cut(key, "/")
			return host == fmt.Sprint(scope.host)
		}
		for changed := true; changed; {
			changed = false
			for _, r := range l.Relations {
				if !r.Exact {
					continue
				}
				from, to := listedBy[r.From] != "", listedBy[r.To] != "" || hostGen(r.To)
				if from == to {
					continue
				}
				other := r.To
				if to {
					other = r.From
				}
				if _, ok := byID[other]; ok {
					listedBy[other], changed = "exact_relation", true
				}
			}
		}
	}
	projection := l.project(w)
	relationOf := map[string]string{}
	for _, p := range projection.Instances {
		relationOf[p.ID] = p.Relation
	}
	type listed struct {
		inst launchInstance
		by   string
		rel  string
	}
	var inWindow []listed
	hosts := map[int]int{}
	for _, inst := range l.Instances {
		by := listedBy[inst.ID]
		if by == "" {
			continue
		}
		out.Counts.TargetInstances++
		rel, touches := relationOf[inst.ID]
		if !touches {
			out.Counts.OutsideWindow++
			continue
		}
		inWindow = append(inWindow, listed{inst, by, rel})
		hosts[inst.Generation.HostTGID]++
	}
	sort.SliceStable(inWindow, func(i, j int) bool {
		a, b := inWindow[i].inst.Anchor.firstPoint().Line, inWindow[j].inst.Anchor.firstPoint().Line
		if a != b {
			return a < b
		}
		return inWindow[i].inst.ID < inWindow[j].inst.ID
	})
	out.Counts.WindowInstances = len(inWindow)
	shown := map[string]bool{}
	gens := map[launchGenerationKey]bool{}
	for i, x := range inWindow {
		if i == LaunchInstancesInstanceCap {
			out.Counts.OmittedInstances = len(inWindow) - i
			break
		}
		out.Instances = append(out.Instances, launchInstanceView(x.inst, x.by, x.rel, w, l))
		shown[x.inst.ID] = true
		gens[x.inst.Generation] = true
	}
	out.Counts.ListedInstances = len(out.Instances)
	hostIDs := make([]int, 0, len(hosts))
	for h := range hosts {
		hostIDs = append(hostIDs, h)
	}
	sort.Ints(hostIDs)
	out.Counts.Hosts = len(hostIDs)
	for i, h := range hostIDs {
		if i == LaunchInstancesHostCap {
			out.Counts.OmittedHosts = len(hostIDs) - i
			break
		}
		out.Hosts = append(out.Hosts, LaunchHostCount{HostPID: h, Instances: hosts[h]})
	}
	out.Counts.ListedHosts = len(out.Hosts)
	for _, g := range l.Generations {
		if gens[g.Key] {
			out.Generations = append(out.Generations, launchGenerationView(g, w, l))
		}
	}
	out.Counts.ListedGenerations = len(out.Generations)
	// Relations touching a listed instance (or its generation), sorted.
	var rels []LaunchRelationView
	for _, r := range l.Relations {
		touch := shown[r.From] || shown[r.To]
		if key, ok := strings.CutPrefix(r.To, "generation:"); ok {
			for g := range gens {
				if g.String() == key {
					touch = true
				}
			}
		}
		if touch {
			rels = append(rels, LaunchRelationView{Relation: r.Basis, From: r.From, To: r.To, Exact: r.Exact, Note: r.Note})
		}
	}
	sort.SliceStable(rels, func(i, j int) bool {
		if rels[i].Relation != rels[j].Relation {
			return rels[i].Relation < rels[j].Relation
		}
		if rels[i].From != rels[j].From {
			return rels[i].From < rels[j].From
		}
		return rels[i].To < rels[j].To
	})
	out.Counts.WindowRelations = len(rels)
	if len(rels) > LaunchInstancesRelationCap {
		out.Counts.OmittedRelations = len(rels) - LaunchInstancesRelationCap
		rels = rels[:LaunchInstancesRelationCap]
	}
	out.Relations = rels
	out.Counts.ListedRelations = len(rels)
	// Unattributed records in the window: every one without pid; with pid
	// those emitted by the host or naming it.
	for _, r := range l.Unattributed {
		if rel, _ := launchRecordWindowRelation(r, w, l); rel == launchWindowOutside {
			continue
		}
		if !scope.all && !(scope.host > 0 && (r.HostTGID == scope.host || r.TargetGeneration != nil && r.TargetGeneration.HostTGID == scope.host)) {
			continue
		}
		out.Counts.WindowUnattributed++
		if len(out.Unattributed) == LaunchInstancesRecordCap {
			out.Counts.OmittedUnattributed++
			continue
		}
		out.Unattributed = append(out.Unattributed, launchRecordView(r, w, l))
	}
	out.Counts.ListedUnattributed = len(out.Unattributed)
	for _, c := range l.SourceComments {
		v := c.view(w)
		if v.WindowRelation == launchWindowOutside {
			continue
		}
		if !scope.all {
			if c.OwnerPID == 0 {
				out.Counts.OwnerUnknownComments++
				continue
			}
			// The source table names the host process that owns the row; a
			// scope without a resolved host (host 0) matches no owner.
			if c.OwnerPID != scope.host {
				continue
			}
		}
		out.Counts.WindowSourceComments++
		if len(out.SourceComments) == LaunchInstancesRecordCap {
			out.Counts.OmittedSourceComments++
			continue
		}
		out.SourceComments = append(out.SourceComments, v)
	}
	out.Counts.ListedSourceComments = len(out.SourceComments)
	return out
}

func launchInstancesUnavailable(path string, w launchWindow, pid int, reason string) LaunchInstancesResult {
	out := LaunchInstancesResult{Status: "unavailable", Reason: reason, SourcePath: path, Window: LaunchInstancesWindow{w.Start, w.End},
		ProtocolVersion: launchTokenTableVersion, Instances: []LaunchInstanceView{}}
	if pid > 0 {
		out.TargetPID, out.TargetScope = pid, TargetScopeProcess
	}
	return out
}
