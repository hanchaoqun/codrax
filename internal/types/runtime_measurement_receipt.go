package types

import "strings"

// RuntimeMeasurementView selects a producer-owned factual projection. None of
// these views proves a dependency, target wait, or root cause.
type RuntimeMeasurementView string

const (
	RuntimeMeasurementSummary      RuntimeMeasurementView = "summary"
	RuntimeMeasurementMembers      RuntimeMeasurementView = "members"
	RuntimeMeasurementTimeline     RuntimeMeasurementView = "timeline"
	RuntimeMeasurementDistribution RuntimeMeasurementView = "distribution"
)

func (v RuntimeMeasurementView) IsValid() bool {
	return v == RuntimeMeasurementSummary || v == RuntimeMeasurementMembers || v == RuntimeMeasurementTimeline || v == RuntimeMeasurementDistribution
}

// RuntimeMeasurementTable is a lossless display projection supplied by a typed
// measurement provider, never decoded from model-authored answer JSON. The
// provider owns units, unknown values, membership, source/window boundaries,
// and coverage/omission notes. Rows are already formatted, not re-computed by
// the answer renderer. ObservationID must identify the complete measurement
// scope rather than merely a display name or device name.
type RuntimeMeasurementTable struct {
	ObservationID string
	View          RuntimeMeasurementView
	Label         string
	Columns       []string
	Rows          [][]string
	Notes         []string
	// RowNoteIndices addresses original, not possibly shortened, Notes.
	// RowNoteKeys binds these zero-based slots by exact content.
	RowNoteIndices []int    `json:"row_note_indices,omitempty"`
	RowNoteKeys    []string `json:"row_note_keys,omitempty"`
	// Optional offsets into a shared producer note. The first offset skips
	// its general preface; subsequent offsets are exclusive row ends.
	RowDetailOffsets []int  `json:"row_detail_offsets,omitempty"`
	RowDetailKey     string `json:"row_detail_key,omitempty"`
	// Bytes in each row's complete shared explanation, excluding extra
	// facts carried by this view only. Absent on independent/legacy views.
	SharedRowDetailBytes []int `json:"shared_row_detail_bytes,omitempty"`
	// Producer-defined prefix lengths for a compact display of each detail.
	// These offsets never authorize a new measurement or replace full notes.
	RowDetailCoreBytes []int                         `json:"row_detail_core_bytes,omitempty"`
	SharedQueryNotes   *RuntimeMeasurementQueryNotes `json:"shared_query_notes,omitempty"`
	// RowLabels are producer-supplied navigation only, never member IDs.
	RowLabels []string `json:"row_labels,omitempty"`
	// Grouping addresses the producer's own cells. It is display navigation
	// only: a subtotal does not grant membership or completion authority.
	Grouping *RuntimeMeasurementGrouping `json:"grouping,omitempty"`
	// DefaultPresentation selects the producer's minimal lossless fact view.
	// It is display intent only, not completeness, source or causal authority.
	DefaultPresentation bool                         `json:"default_presentation,omitempty"`
	MemberSet           *RuntimeMeasurementMemberSet `json:"member_set,omitempty"`
	// DisplayPopulation describes the native rows matched by this one query.
	// It is not a capture roster or investigation-completion certificate.
	DisplayPopulation *RuntimeMeasurementDisplayPopulation `json:"display_population,omitempty"`
	// EventData is a native event query's field pool. Public transport alone
	// cannot grant selection authority; the decoder rechecks the inventory.
	EventData                 *RuntimeEventData `json:"event_data,omitempty"`
	nativeEventData           bool
	nativeEventSelectionKey   string
	nativeEventScopeNoteIndex int
	// Window and target exclusions are display selection, not source omissions.
	nativeEventRequestExcluded int
	nativeEventTargetExcluded  int
	coverageScope              *runtimeMeasurementCoverageScope
	// Native log query population is fully retained and every source read is
	// healthy. This private display credential never grants completion.
	nativeLogDisplayPopulation   bool
	nativeTraceDisplayPopulation bool
	// Exact whole-publication display identity, qualified by a current private
	// source receipt. Never serialized or used as member/completion authority.
	nativeFactIdentity           string
	nativeDisplayDataIdentity    string
	nativeSamplingFactsDigest    string
	nativeResourceFactsDigest    string
	nativeRawFactsDigest         string
	nativeMeasurementFactsDigest string
	// Dispatch-local source presentation, derived from the existing current
	// source receipt. It is not a new source/measurement/role authority.
	nativeSourcePresentation *runtimeMeasurementSourcePresentation
	// §391 T1: the producing record's typed window-table identity and the
	// call locators its display carries (publication coordinate, query
	// scope). Selection only; never serialized or a binding authority.
	traceWindowTable      string
	traceWindowTableCalls [2]string
}

func (t RuntimeMeasurementTable) HasCompleteNativeDisplayPopulation() bool {
	return t.IsValid() && t.View == RuntimeMeasurementMembers && len(t.Rows) > 0 &&
		(t.nativeLogDisplayPopulation || t.nativeTraceDisplayPopulation && t.DisplayPopulation.valid(len(t.Rows)))
}

// RuntimeMeasurementDisplayPopulation never supplies MemberSet authority.
// Unknown-time rows are outside this timed query population; their separate
// tables and omission notes remain visible without inventing coordinates.
type RuntimeMeasurementDisplayPopulation struct {
	QueryScopeID string   `json:"query_scope_id"`
	RowIDs       []string `json:"row_ids"`
	MatchedRows  int      `json:"matched_rows"`
	OmittedRows  int      `json:"omitted_rows"`
}

func (p *RuntimeMeasurementDisplayPopulation) valid(rows int) bool {
	if p == nil || strings.TrimSpace(p.QueryScopeID) == "" || rows <= 0 || p.MatchedRows != rows || p.OmittedRows != 0 || len(p.RowIDs) != rows {
		return false
	}
	seen := make(map[string]bool, rows)
	for _, id := range p.RowIDs {
		if strings.TrimSpace(id) == "" || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (t RuntimeMeasurementTable) IsValid() bool {
	if t.nativeMeasurementFactsDigest != "" && !t.HasNativeMeasurementFacts() {
		return false
	}
	if t.nativeRawFactsDigest != "" && !t.HasNativeRawFacts() {
		return false
	}
	if t.nativeResourceFactsDigest != "" && !t.HasNativeResourceFacts() {
		return false
	}
	if t.nativeSamplingFactsDigest != "" && !t.HasNativeSamplingFacts() {
		return false
	}
	if t.EventData != nil && !t.nativeEventData {
		return false
	}
	if strings.TrimSpace(t.ObservationID) == "" || !t.View.IsValid() || len(t.Columns) == 0 {
		return false
	}
	for _, column := range t.Columns {
		if strings.TrimSpace(column) == "" {
			return false
		}
	}
	for _, row := range t.Rows {
		if len(row) != len(t.Columns) {
			return false
		}
	}
	return (len(t.RowLabels) == 0 || len(t.RowLabels) == len(t.Rows)) && t.validRowNoteBindings() && t.validRowDetails() && t.Grouping.valid(len(t.Rows), len(t.Columns))
}

func (t RuntimeMeasurementTable) Clone() RuntimeMeasurementTable {
	out := t
	out.EventData = t.EventData.Clone()
	out.MemberSet = t.MemberSet.clone()
	out.Grouping = t.Grouping.clone()
	if t.DisplayPopulation != nil {
		population := *t.DisplayPopulation
		population.RowIDs = append([]string(nil), t.DisplayPopulation.RowIDs...)
		out.DisplayPopulation = &population
	}
	if t.coverageScope != nil {
		scope := *t.coverageScope
		out.coverageScope = &scope
	}
	out.Columns = append([]string(nil), t.Columns...)
	out.Notes = append([]string(nil), t.Notes...)
	out.RowNoteIndices = append([]int(nil), t.RowNoteIndices...)
	out.RowNoteKeys = append([]string(nil), t.RowNoteKeys...)
	out.RowDetailOffsets = append([]int(nil), t.RowDetailOffsets...)
	out.SharedRowDetailBytes = append([]int(nil), t.SharedRowDetailBytes...)
	out.RowDetailCoreBytes = append([]int(nil), t.RowDetailCoreBytes...)
	if t.SharedQueryNotes != nil {
		q := *t.SharedQueryNotes
		out.SharedQueryNotes = &q
	}
	out.RowLabels = append([]string(nil), t.RowLabels...)
	if t.Rows != nil {
		out.Rows = make([][]string, len(t.Rows))
		for i := range t.Rows {
			out.Rows[i] = append([]string(nil), t.Rows[i]...)
		}
	}
	return out
}

type RuntimeMeasurementContract struct {
	groupColumns map[string]groupCountColumns
	Tables       []RuntimeMeasurementTable
	// Only current request-owned native display dimensions. Not persisted in
	// provider publications and never used by investigation completion.
	displayDimensionIndices []int
	displayPopulationKeys   map[string][]int
	// Exact current-source interval annotations, never recovered from JSON.
	nativeBusinessDiagramAnnotations []NativeBusinessDiagramAnnotation
	// Exact current executed publication identity for an explicit answer
	// display choice. Not a completeness, source-code or causal credential.
	answerDisplayIdentities map[string]string
	// eventRowListing is the answer request's decision whether it lists the
	// selector row IDs of the native event tables, and listedEventRows, when
	// it lists them, the IDs it lists per table by observation id. A row ID
	// no message shows may be named by no selector: not listed, the request
	// offers none; listed, each table only the IDs listed for it.
	eventRowListing FinalizerEventRowListing
	listedEventRows map[string]map[string]bool
	// The engine's typed forms of the per-marker integrity caveats the
	// request's native results published, by their exact text (NoteEntries).
	// Display grouping only; never serialized, never a fact or count source.
	integrityCaveatForms map[string]TraceIntegrityCaveatForm
	// §391 T2: the one window-table twin decision over the results this
	// contract was built from (trace_window_table_identity.go). Selection
	// only; never serialized or a binding authority.
	windowTableTwins traceWindowTableDecision
}

// FinalizerEventRowListing is one answer request's decision whether it lists
// the selector row IDs of its native event tables. They are listed only with
// the request's optional event inventory preview, which the request publishes
// or leaves out as a whole, and a published preview lists the IDs of the rows
// it shows; before that decision the row IDs stay offered.
type FinalizerEventRowListing int

const (
	FinalizerEventRowsUndecided FinalizerEventRowListing = iota
	FinalizerEventRowsListed
	FinalizerEventRowsNotListed
)

// EventRowsListed reports whether the request the contract is compiled for
// may name native event rows by their selector row IDs at all.
func (c *RuntimeMeasurementContract) EventRowsListed() bool {
	return c == nil || c.eventRowListing != FinalizerEventRowsNotListed
}

// EventRowListed reports whether the request the contract is compiled for may
// name the row of the native event table observationID by its selector row ID
// rowID: before the decision every row, without the preview none, and with
// the preview the rows it lists for that table.
func (c *RuntimeMeasurementContract) EventRowListed(observationID, rowID string) bool {
	if c == nil {
		return true
	}
	switch c.eventRowListing {
	case FinalizerEventRowsNotListed:
		return false
	case FinalizerEventRowsListed:
		return c.listedEventRows[observationID][rowID]
	}
	return true
}

// Choices excludes invalid or ambiguous identifiers, including identical
// duplicate publications. Binding must never silently choose one of two rows.
func (c *RuntimeMeasurementContract) Choices() []RuntimeMeasurementTable {
	if c == nil {
		return nil
	}
	type key struct {
		id   string
		view RuntimeMeasurementView
	}
	counts := make(map[key]int, len(c.Tables))
	for _, table := range c.Tables {
		counts[key{table.ObservationID, table.View}]++
	}
	var out []RuntimeMeasurementTable
	for _, table := range c.Tables {
		if table.IsValid() && counts[key{table.ObservationID, table.View}] == 1 {
			out = append(out, table.Clone())
		}
	}
	return out
}

func (c *RuntimeMeasurementContract) Active() bool { return len(c.Choices()) > 0 }

func (c *RuntimeMeasurementContract) Clone() *RuntimeMeasurementContract {
	if c == nil {
		return nil
	}
	out := &RuntimeMeasurementContract{Tables: make([]RuntimeMeasurementTable, len(c.Tables)), eventRowListing: c.eventRowListing, listedEventRows: c.listedEventRows,
		integrityCaveatForms: c.integrityCaveatForms, windowTableTwins: c.windowTableTwins}
	out.displayDimensionIndices = append([]int(nil), c.displayDimensionIndices...)
	if c.groupColumns != nil {
		out.groupColumns = make(map[string]groupCountColumns, len(c.groupColumns))
		for k, v := range c.groupColumns {
			out.groupColumns[k] = v
		}
	}
	out.nativeBusinessDiagramAnnotations = cloneNativeBusinessDiagramAnnotations(c.nativeBusinessDiagramAnnotations)
	if c.answerDisplayIdentities != nil {
		out.answerDisplayIdentities = make(map[string]string, len(c.answerDisplayIdentities))
		for key, value := range c.answerDisplayIdentities {
			out.answerDisplayIdentities[key] = value
		}
	}
	if c.displayPopulationKeys != nil {
		out.displayPopulationKeys = make(map[string][]int, len(c.displayPopulationKeys))
		for key, value := range c.displayPopulationKeys {
			out.displayPopulationKeys[key] = append([]int(nil), value...)
		}
	}
	for i, table := range c.Tables {
		out.Tables[i] = table.Clone()
	}
	return out
}

// AnswerRuntimeMeasurementReceipt is an optional pure selector. The system
// binds the exact published table; neither values nor a causal conclusion are
// model inputs. BoundTable stays outside the model JSON surface.
type AnswerRuntimeMeasurementReceipt struct {
	ObservationID  string                   `json:"observation_id"`
	View           RuntimeMeasurementView   `json:"view"`
	EventSelection *RuntimeEventSelection   `json:"event_selection,omitempty"`
	BoundTable     *RuntimeMeasurementTable `json:"-"`
}

func (r *AnswerRuntimeMeasurementReceipt) IsBound() bool {
	return r != nil && r.BoundTable != nil && r.BoundTable.IsValid() &&
		r.ObservationID == r.BoundTable.ObservationID && r.View == r.BoundTable.View &&
		(r.BoundTable.nativeSamplingFactsDigest == "" || r.BoundTable.HasNativeSamplingFacts()) &&
		(r.BoundTable.EventData != nil && r.BoundTable.nativeEventSelectionKey == runtimeEventSelectionKey(r.EventSelection) || r.BoundTable.EventData == nil && r.EventSelection == nil)
}

func (r *AnswerRuntimeMeasurementReceipt) Clone() *AnswerRuntimeMeasurementReceipt {
	if r == nil {
		return nil
	}
	out := *r
	out.EventSelection = r.EventSelection.Clone()
	if r.BoundTable != nil {
		table := r.BoundTable.Clone()
		out.BoundTable = &table
	}
	return &out
}

func BindRuntimeMeasurementReceipt(r *AnswerRuntimeMeasurementReceipt, c *RuntimeMeasurementContract) bool {
	if r == nil {
		return false
	}
	r.BoundTable = nil // A stale successful binding cannot survive a failed rebind.
	for _, table := range c.Choices() {
		if r.ObservationID == table.ObservationID && r.View == table.View {
			if table.EventData != nil {
				selected, ok := selectRuntimeEventTable(table, r.EventSelection)
				if !ok {
					return false
				}
				table = selected
			} else if r.EventSelection != nil {
				return false
			}
			r.BoundTable = &table
			return true
		}
	}
	return false
}
