package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
)

// §391 T1 — one identity per window-scoped table.
//
// A trace_query call mints every record under its own publication id (the
// complete query + receipt digest), so the window-scoped faces it shares with
// another call on the same window (WindowStats, the target account and its
// timeline) are re-published under every caller's id. The producer now also
// stamps each such record with a typed identity: the engine's face key (the
// face's computation inputs, tracequery.WindowTableFaces), the family member
// it projects (predicate and the member coordinate of the producer-minted
// publication id), the physical source and query coordinates without the
// call's locators, and the index slice the call read. It is computed from the
// producer's inputs, never from the published rows.
//
// The identity is a display/selection key only. Every witnessing call keeps
// its own record, id, source receipt and query scope in the ledger: citations
// of any witness validate, current-source satisfaction (§29.21) still comes
// only from these deterministic records, and nothing is merged. It rides only
// in process (live records and native retained copies); restored JSON, memo
// stores and model input carry none, so they keep today's per-call listing.
type traceWindowTableWitness struct {
	face     string
	identity string
}

// TraceWindowIndexSlice is the index configuration a call read (published on
// tracequery.Result); different slices are different sources.
type TraceWindowIndexSlice struct {
	Windowed  bool
	TimeStart float64
	TimeEnd   float64
	LineStart int
	LineEnd   int
}

// MarkTraceWindowTableFace records, at the producer, the engine face a record
// projects (replacing any earlier mark). An empty face leaves the record
// unkeyed: the seal keys only a non-empty face.
func MarkTraceWindowTableFace(records []ObservationRecord, face string) []ObservationRecord {
	for i := range records {
		records[i].traceWindowTable = &traceWindowTableWitness{face: face}
	}
	return records
}

// SealTraceWindowTableIdentities computes the typed identity of every marked
// record after the producer's final source decoration. Records whose id is not
// a fresh publication coordinate stay unkeyed.
func SealTraceWindowTableIdentities(records []ObservationRecord, index TraceWindowIndexSlice) {
	for i := range records {
		w := records[i].traceWindowTable
		if w == nil || w.face == "" {
			records[i].traceWindowTable = nil
			continue
		}
		_, suffix, ok := traceWindowTablePublicationCoordinate(records[i].ID)
		if !ok || records[i].Predicate == "" {
			records[i].traceWindowTable = nil
			continue
		}
		source := records[i].SourceRef
		source.RawRef, source.PayloadRef, source.QueryScopeID, source.ToolCallID, source.RowSetRef, source.PageRef = "", "", "", "", "", ""
		raw, err := json.Marshal(struct {
			Version   int
			Face      string
			Predicate string
			Member    string
			Source    ObservationSourceRef
			Index     TraceWindowIndexSlice
		}{1, w.face, records[i].Predicate, suffix, source, index})
		if err != nil {
			records[i].traceWindowTable = nil
			continue
		}
		sum := sha256.Sum256(raw)
		records[i].traceWindowTable = &traceWindowTableWitness{face: w.face, identity: "window-table:" + hex.EncodeToString(sum[:])}
	}
}

// TraceWindowTableIdentity is the sealed typed identity ("" when unkeyed).
func (r ObservationRecord) TraceWindowTableIdentity() string {
	if r.traceWindowTable == nil {
		return ""
	}
	return r.traceWindowTable.identity
}

// traceWindowTablePublicationCoordinate splits "trace_query:<scope>#<member>".
func traceWindowTablePublicationCoordinate(id string) (scope, member string, ok bool) {
	rest, found := strings.CutPrefix(id, "trace_query:")
	if !found {
		return "", "", false
	}
	scope, member, ok = strings.Cut(rest, "#")
	return scope, member, ok && scope != "" && member != ""
}

// §391 B2/N1 — the call-level capacity stamp as typed producer provenance.
//
// A capacity-truncated trace_query call (its typed per-view compaction
// channel is non-empty) appends `capacity_truncated=true` to every record it
// publishes (trace_query.go NEW-9). That note is about the call, not about
// the record: the same literal is also a record-level fact on IO-latency
// records whose own latency histogram overflowed, which is content. The
// producer therefore records, beside the note, the 1-based position at which
// it appended the call's stamp. Later producer decorations only append notes,
// rewrite other notes in place, or drop every note, so the position stays
// exact; a reader that finds anything else at it treats the record as
// inconsistent and never removes a note it cannot place. The position is in
// process only (never serialized): a restored record carries none and keeps
// its stamp as part of its content.
const traceQueryCallCapacityStampNote = TraceNoteKeyCapacityTruncated + "=true"

// StampTraceQueryCallCapacityTruncated appends the call-level capacity stamp
// to every record of one capacity-truncated call and records its position.
func StampTraceQueryCallCapacityTruncated(records []ObservationRecord) {
	for i := range records {
		records[i].RichNotes = append(records[i].RichNotes, traceQueryCallCapacityStampNote)
		records[i].traceQueryCallCapacityStampAt = len(records[i].RichNotes)
	}
}

// TraceQueryCallCapacityStamped reports whether the producer stamped this
// record with its call's capacity truncation (typed provenance, not text).
func (r ObservationRecord) TraceQueryCallCapacityStamped() bool {
	return r.traceQueryCallCapacityStampAt > 0
}

// TraceQueryCallCapacityStampNote is the call-level capacity stamp's text,
// the literal a record of a capacity-truncated call carries in its notes.
const TraceQueryCallCapacityStampNote = traceQueryCallCapacityStampNote

// RichNotesWithoutTraceQueryCallCapacityStamp returns the record's notes
// without its call's typed capacity stamp. ok is false when the producer's
// recorded position no longer holds the stamp; the notes are then returned
// unchanged. A record-level `capacity_truncated` fact is never removed: only
// the one note at the producer's recorded position is.
func (r ObservationRecord) RichNotesWithoutTraceQueryCallCapacityStamp() (notes []string, ok bool) {
	at := r.traceQueryCallCapacityStampAt
	if at <= 0 || at > len(r.RichNotes) {
		// Unstamped, or a decoration dropped every note after the stamp was
		// appended (the record then carries no stamp to remove).
		return r.RichNotes, true
	}
	if r.RichNotes[at-1] != traceQueryCallCapacityStampNote {
		return r.RichNotes, false
	}
	notes = make([]string, 0, len(r.RichNotes)-1)
	notes = append(notes, r.RichNotes[:at-1]...)
	return append(notes, r.RichNotes[at:]...), true
}

// traceWindowTableRecordGuard is the refusal-only consistency check beside the
// identity: the complete record with only the witnessing call's locators
// removed (its publication coordinate, raw/payload refs, query scope, tool
// call, capture time, dispatch lane and the call's typed capacity stamp).
// Equal identity with a different guard is a producer defect and is never
// treated as a twin: both copies stay listed. The guard never makes two
// records twins on its own.
func traceWindowTableRecordGuard(r ObservationRecord) string {
	scope, member, ok := traceWindowTablePublicationCoordinate(r.ID)
	if !ok {
		return ""
	}
	notes, consistent := r.RichNotesWithoutTraceQueryCallCapacityStamp()
	if !consistent {
		return ""
	}
	// The call's locators are also removed wherever another field of the
	// record repeats them; the capture time is only the record's own field.
	locators := []string{r.SourceRef.QueryScopeID, r.SourceRef.PayloadRef, r.SourceRef.RawRef, r.SourceRef.ToolCallID, r.SourceRef.RowSetRef, r.SourceRef.PageRef, scope}
	c := r
	c.ID = member
	c.RichNotes = notes
	c.SourceRef.RawRef, c.SourceRef.PayloadRef, c.SourceRef.QueryScopeID, c.SourceRef.ToolCallID, c.SourceRef.RowSetRef, c.SourceRef.PageRef = "", "", "", "", "", ""
	c.ObservedAt = ""
	c.SystemSupplement = false
	raw, err := json.Marshal(c)
	if err != nil {
		return ""
	}
	s := string(raw)
	for _, locator := range locators {
		if strings.TrimSpace(locator) != "" {
			s = strings.ReplaceAll(s, locator, "")
		}
	}
	return s
}

// traceWindowTableTableGuard is the table-level refusal-only check: the
// complete table as the request presents it — every public field and every
// private presentation qualification, each compared by content with only the
// witnessing call's locators (its publication coordinate and query scope)
// removed (§391 N3):
//   - the coverage scope and the display population compare every field; the
//     query scope they name compares as a locator only when it is the call's
//     own;
//   - the source presentation compares every field; its seal is a digest of
//     the table itself (which carries the call's selector), so it compares as
//     "seals this table", the table's own content being compared above;
//   - the sampling/resource/raw/measurement fact digests are such seals too;
//   - the fact and display-data identities are compared verbatim: a form whose
//     derivation includes the call's query scope differs between two calls and
//     is refused, never assumed equal.
func traceWindowTableTableGuard(t RuntimeMeasurementTable) string {
	scope, query := t.traceWindowTableCalls[0], t.traceWindowTableCalls[1]
	c := t.Clone()
	c.ObservationID = ""
	if c.DisplayPopulation != nil && c.DisplayPopulation.QueryScopeID == query {
		c.DisplayPopulation.QueryScopeID = ""
	}
	type coverage struct {
		Predicate, Query, ClaimKey, Path string
		WindowStart, WindowEnd           float64
		WindowKnown                      bool
		TargetPID                        int
		TargetThread                     string
	}
	var cov *coverage
	if s := t.coverageScope; s != nil {
		q := s.query
		if q == query {
			q = ""
		}
		cov = &coverage{s.predicate, q, s.claimKey, s.path, s.windowStart, s.windowEnd, s.windowKnown, s.targetPID, s.targetThread}
	}
	type source struct {
		Original, QueryPath, Generation, Role, RoleBasis string
		WindowStart, WindowEnd                           float64
		WindowKnown                                      bool
		EndBound                                         runtimeMeasurementQueryEnd
		Selection                                        string
		ReferenceUse                                     runtimeMeasurementReferenceUse
		ReferenceTID                                     int
		SealsTable                                       bool
	}
	var src *source
	if p := t.nativeSourcePresentation; p != nil {
		src = &source{p.original, p.queryPath, p.generation, p.role, p.roleBasis, p.window.start, p.window.end, p.window.known, p.window.endBound,
			p.selection, p.referenceUse, p.referenceTID, p.digest != "" && p.digest == runtimeSamplingDigest(t)}
	}
	seal := func(digest string) string {
		switch {
		case digest == "":
			return ""
		case digest == runtimeSamplingDigest(t):
			return "seals-table"
		default:
			return "unsealed"
		}
	}
	raw, err := json.Marshal(struct {
		Table                                                     RuntimeMeasurementTable
		EventData, TraceDisplay, LogDisplay                       bool
		EventSelection                                            string
		EventScopeNote, EventRequestExcluded, EventTargetExcluded int
		Coverage                                                  *coverage
		Source                                                    *source
		FactIdentity, DataIdentity                                string
		Sampling, Resource, RawFacts, Measurement                 string
	}{c, c.nativeEventData, c.nativeTraceDisplayPopulation, c.nativeLogDisplayPopulation,
		c.nativeEventSelectionKey, c.nativeEventScopeNoteIndex, c.nativeEventRequestExcluded, c.nativeEventTargetExcluded,
		cov, src, c.nativeFactIdentity, c.nativeDisplayDataIdentity,
		seal(t.nativeSamplingFactsDigest), seal(t.nativeResourceFactsDigest), seal(t.nativeRawFactsDigest), seal(t.nativeMeasurementFactsDigest)})
	if err != nil {
		return ""
	}
	// A keyed table always carries its call's publication scope (the seal
	// keys only a publication coordinate); an empty locator removes nothing.
	s := string(raw)
	for _, locator := range []string{query, scope} {
		s = strings.ReplaceAll(s, locator, "")
	}
	return s
}

// traceWindowTableDecision is the one §391 T2 twin decision every surface
// reads (B2): the record listings, the handoff refs, the offer, the roster
// and every selector mapping. A later witness of a typed identity is a twin of
// the identity's first witness (in result order) only when
//   - the two records are equal by the record guard, and
//   - the two records publish the same measurement views, each pair equal by
//     the table guard.
//
// So a record leaves a listing exactly when all its tables leave the offer,
// and a table leaves the offer exactly when its record leaves the listings.
// The call-level truncation fact stays visible once per call: when every
// stamped record of a capacity-truncated call would leave, its first stamped
// record stays.
type traceWindowTableDecision struct {
	// records maps every twin record id to its representative's id.
	records map[string]string
}

func decideTraceWindowTableTwins(input ObservationLedgerInput, tables []RuntimeMeasurementTable) traceWindowTableDecision {
	var universe []ObservationRecord
	seen := map[string]bool{}
	groups := map[string][]int{}
	for _, results := range [][]ToolResult{input.ToolResults, input.SystemTraceSupplementResults} {
		for _, result := range results {
			if !result.Success || result.ToolName != "trace_query" {
				continue
			}
			for _, r := range result.Observations {
				id := strings.TrimSpace(r.ID)
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true
				universe = append(universe, r)
				if identity := r.TraceWindowTableIdentity(); identity != "" {
					groups[identity] = append(groups[identity], len(universe)-1)
				}
			}
		}
	}
	var out traceWindowTableDecision
	if len(groups) == 0 {
		return out
	}
	byID := map[string][]RuntimeMeasurementTable{}
	for _, table := range tables {
		byID[table.ObservationID] = append(byID[table.ObservationID], table)
	}
	tablesEqual := func(a, b []RuntimeMeasurementTable) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			// The view comparison is a shortcut only: the table guard below
			// encodes the whole table (view included) and is the one check
			// that pairs two tables (fix-up N-5).
			if a[i].View != b[i].View || a[i].traceWindowTable == "" || a[i].traceWindowTable != b[i].traceWindowTable {
				return false
			}
			if g := traceWindowTableTableGuard(a[i]); g == "" || g != traceWindowTableTableGuard(b[i]) {
				return false
			}
		}
		return true
	}
	for _, members := range groups {
		if len(members) < 2 {
			continue
		}
		rep := universe[members[0]]
		guard := traceWindowTableRecordGuard(rep)
		if guard == "" {
			continue
		}
		for _, i := range members[1:] {
			r := universe[i]
			if g := traceWindowTableRecordGuard(r); g != guard || !tablesEqual(byID[rep.ID], byID[r.ID]) {
				continue
			}
			if out.records == nil {
				out.records = map[string]string{}
			}
			out.records[r.ID] = rep.ID
		}
	}
	// The call-level truncation fact stays visible once per call.
	kept := map[string]bool{}
	first := map[string]string{}
	var calls []string
	for _, r := range universe {
		if !r.TraceQueryCallCapacityStamped() {
			continue
		}
		scope, _, ok := traceWindowTablePublicationCoordinate(r.ID)
		if !ok {
			continue
		}
		if _, known := first[scope]; !known {
			first[scope] = r.ID
			calls = append(calls, scope)
		}
		if _, twin := out.records[r.ID]; !twin {
			kept[scope] = true
		}
	}
	for _, scope := range calls {
		if !kept[scope] {
			delete(out.records, first[scope])
		}
	}
	return out
}

// TraceWindowTableRecordTwins is the decision's record side: every twin
// record id mapped to its representative's id. Callers own the copy.
func (c *RuntimeMeasurementContract) TraceWindowTableRecordTwins() map[string]string {
	if c == nil || len(c.windowTableTwins.records) == 0 {
		return nil
	}
	out := make(map[string]string, len(c.windowTableTwins.records))
	for id, rep := range c.windowTableTwins.records {
		out[id] = rep
	}
	return out
}

// TraceWindowTableRecordTwinsFor decides for an observation ledger input:
// the same decision its runtime measurement contract carries, and, when the
// input publishes no measurement table, the decision over its records alone.
func TraceWindowTableRecordTwinsFor(input ObservationLedgerInput) map[string]string {
	if c := BuildRuntimeMeasurementContract(input); c != nil {
		return c.TraceWindowTableRecordTwins()
	}
	return decideTraceWindowTableTwins(input, nil).records
}

// TraceWindowTableRecordTwinsForAgentContext is TraceWindowTableRecordTwinsFor
// over the input the agent's answer semantic view reads. Inside a request
// scope (DecideTraceWindowTableTwinsOncePerRequest) every call reads the one
// decision the scope's first call made.
func TraceWindowTableRecordTwinsForAgentContext(ctx *AgentContext) map[string]string {
	if ctx == nil {
		return nil
	}
	if scope := ctx.traceWindowTableTwins; scope != nil {
		scope.mu.Lock()
		defer scope.mu.Unlock()
		if !scope.decided {
			scope.twins = traceWindowTableRecordTwinsForAgentContext(ctx)
			scope.decided = true
		}
		return copyTraceWindowTableRecordTwins(scope.twins)
	}
	return traceWindowTableRecordTwinsForAgentContext(ctx)
}

func traceWindowTableRecordTwinsForAgentContext(ctx *AgentContext) map[string]string {
	return TraceWindowTableRecordTwinsFor(ObservationLedgerInputFromAgentContext(ctx, ObservationPromptRecordLimit))
}

// traceWindowTableTwinsScope is one request's twin decision, made on its first
// read (N-8: the request's surfaces each rebuilt the contract to read it).
type traceWindowTableTwinsScope struct {
	mu      sync.Mutex
	decided bool
	twins   map[string]string
}

// DecideTraceWindowTableTwinsOncePerRequest opens a scope in which every
// TraceWindowTableRecordTwinsForAgentContext call over ctx reads one decision,
// made on the first read; the returned end closes it and restores the scope
// it replaced. The caller owns a span in which the agent's ledger input does
// not change: the building of one request, during which no tool runs. Outside
// a scope every call decides afresh.
func DecideTraceWindowTableTwinsOncePerRequest(ctx *AgentContext) (end func()) {
	if ctx == nil {
		return func() {}
	}
	outer := ctx.traceWindowTableTwins
	ctx.traceWindowTableTwins = &traceWindowTableTwinsScope{}
	return func() { ctx.traceWindowTableTwins = outer }
}

func copyTraceWindowTableRecordTwins(twins map[string]string) map[string]string {
	if len(twins) == 0 {
		return nil
	}
	out := make(map[string]string, len(twins))
	for id, rep := range twins {
		out[id] = rep
	}
	return out
}

// ObservationRecordsWithoutTraceWindowTableTwins keeps every record the
// decision does not name as a twin: a twin takes no slot in a listing. Every
// witness stays in the ledger.
func ObservationRecordsWithoutTraceWindowTableTwins(records []ObservationRecord, twins map[string]string) []ObservationRecord {
	if len(twins) == 0 {
		return records
	}
	out := make([]ObservationRecord, 0, len(records))
	for _, r := range records {
		if _, twin := twins[r.ID]; !twin {
			out = append(out, r)
		}
	}
	return out
}

// Offer is Choices with every window-table twin removed (§391 T2): the
// answer schema, the measurement roster and their budgets list one selector
// per typed table identity and view — its first witness. Choices stays the
// binding universe: every witnessing call's own observation_id/view still
// binds to its own (identical) table.
func (c *RuntimeMeasurementContract) Offer() []RuntimeMeasurementTable {
	choices := c.Choices()
	if c == nil || len(c.windowTableTwins.records) == 0 {
		return choices
	}
	out := make([]RuntimeMeasurementTable, 0, len(choices))
	for _, table := range choices {
		if _, twin := c.windowTableTwins.records[table.ObservationID]; !twin {
			out = append(out, table)
		}
	}
	return out
}

// OfferedSelector maps a witnessing call's selector to the selector the
// offer lists for the same table identity (itself when it is offered).
func (c *RuntimeMeasurementContract) OfferedSelector(observationID string, view RuntimeMeasurementView) (string, RuntimeMeasurementView) {
	if c != nil {
		if rep, twin := c.windowTableTwins.records[observationID]; twin {
			return rep, view
		}
	}
	return observationID, view
}

// OfferedReceipt resolves an explorer-selected receipt through the typed
// identity (§391 B1): the offered selector and the offered view's bound
// table. ok is false when the receipt does not bind.
func (c *RuntimeMeasurementContract) OfferedReceipt(r AnswerRuntimeMeasurementReceipt) (AnswerRuntimeMeasurementReceipt, bool) {
	offered := AnswerRuntimeMeasurementReceipt{EventSelection: r.EventSelection}
	offered.ObservationID, offered.View = c.OfferedSelector(r.ObservationID, r.View)
	if !BindRuntimeMeasurementReceipt(&offered, c) || !offered.IsBound() {
		return r, false
	}
	return offered, true
}
