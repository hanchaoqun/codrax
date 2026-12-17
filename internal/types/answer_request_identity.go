package types

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/hanchaoqun/codrax/internal/canonpath"
)

// AnswerRequestIdentity is the one table of the long typed identities an
// answer request names in many of its rows (HMC §378 RE-B1, R-378-7 §3 (cap)
// and (unit)): a trace file's addressable path, named in rows by the file name
// the trace label authority already mints, and a query's stored record (the
// tool call, stored result, stored summary and query scope of one trace_query
// publication), named in rows by the publication every such row's
// observation_id already starts with.
//
// It is built once per answer-composition dispatch from typed ledger fields
// only, carried on that dispatch's AgentContext and nil for every other stage.
// A nil table returns every value unchanged, so a request of any other stage
// or lane is the same bytes by construction.
//
// A producer asks the table for the spelling of its own typed field at the
// place it writes it, before any clamp; nothing here reads rendered text, and
// the compact spelling is never stored back into a struct. Uses are recorded
// per unit while the builder renders it (Record); the plan commits the uses
// of the units it keeps (Commit) and states exactly those, once, in the one
// required unit (Statement). After the first request the table is frozen
// (Freeze): a later render compacts only what that unit stated.
//
// Outside a recorded render and before the table is frozen every entry point
// returns its input: no text outside a planned unit carries a compact
// spelling.
type AnswerRequestIdentity struct {
	mu sync.Mutex
	// captures maps a record's addressable Path, as the record spells it, to
	// the one capture behind it. A field is compacted only when it is that
	// spelling byte for byte, so the unit's path expands it back exactly.
	captures map[string]*answerRequestCapture
	labels   []*answerRequestCapture
	// queries maps a publication to its stored record; idless maps the
	// record's complete reference to its publication for rows that print no
	// observation id (nil when two publications carry the same reference).
	queries          map[string]*answerRequestQuery
	queryOrder       []*answerRequestQuery
	idless           map[answerRequestStoredRecord]*answerRequestQuery
	keptFull         int
	queryTotal       int
	notUniform       int
	recorders        []*AnswerRequestIdentityUses
	committed        AnswerRequestIdentityUses
	frozen           bool
	stated           AnswerRequestIdentityUses
	frameInventories map[string]string
}

type answerRequestCapture struct {
	label string
	path  string
}

type answerRequestQuery struct {
	publication string
	label       string
	key         answerRequestQueryKey
	// capacityTruncated: a record of this publication holds its call's typed
	// capacity stamp (§391 B2): the call-level fact is stated once on the
	// query's own line, which every request naming the query renders, so a
	// row note limit or a repeated publication left out of a listing never
	// hides it.
	capacityTruncated bool
}

// answerRequestQueryKey is the complete stored record of one publication as
// every ledger record of it carries it.
type answerRequestQueryKey struct {
	toolCallID, payloadRef, rawRef, queryScopeID string
}

// answerRequestStoredRecord is the part of a query record a row leaves to it:
// the stored result, the stored summary and the query scope. A row keeps its
// tool call id; a source reference that carries none still names the same
// stored result.
type answerRequestStoredRecord struct {
	payloadRef, rawRef, queryScopeID string
}

func (k answerRequestQueryKey) stored() answerRequestStoredRecord {
	return answerRequestStoredRecord{payloadRef: k.payloadRef, rawRef: k.rawRef, queryScopeID: k.queryScopeID}
}

func answerRequestStoredRecordOf(ref ObservationSourceRef) answerRequestStoredRecord {
	return answerRequestStoredRecord{payloadRef: ref.PayloadRef, rawRef: ref.RawRef, queryScopeID: ref.QueryScopeID}
}

// AnswerRequestIdentityUses counts what one render used of the table: the
// trace files and query records its rows name, how many fields it wrote in a
// compact spelling, and how many bytes those spellings are shorter than the
// expanded ones.
type AnswerRequestIdentityUses struct {
	Labels          map[string]int
	Queries         map[string]int
	DisplayPrefixes map[string]bool
	CaptureFields   int
	SelectorFields  int
	LocatorFields   int
	ScopeFields     int
	IdlessRows      int
	SavedBytes      int
	// AccountReferences counts the reference lines written in place of an
	// account body already written for the same instance, and
	// AccountSavedBytes what they are shorter than the full lines.
	AccountReferences int
	AccountSavedBytes int
}

func (u *AnswerRequestIdentityUses) add(v AnswerRequestIdentityUses) {
	for label, n := range v.Labels {
		if u.Labels == nil {
			u.Labels = map[string]int{}
		}
		u.Labels[label] += n
	}
	for publication, n := range v.Queries {
		if u.Queries == nil {
			u.Queries = map[string]int{}
		}
		u.Queries[publication] += n
	}
	u.CaptureFields += v.CaptureFields
	for pub := range v.DisplayPrefixes {
		if u.DisplayPrefixes == nil {
			u.DisplayPrefixes = map[string]bool{}
		}
		u.DisplayPrefixes[pub] = true
	}
	u.SelectorFields += v.SelectorFields
	u.LocatorFields += v.LocatorFields
	u.ScopeFields += v.ScopeFields
	u.IdlessRows += v.IdlessRows
	u.SavedBytes += v.SavedBytes
	u.AccountReferences += v.AccountReferences
	u.AccountSavedBytes += v.AccountSavedBytes
}

// Empty reports whether the render used nothing of the table.
func (u AnswerRequestIdentityUses) Empty() bool {
	return len(u.Labels) == 0 && len(u.Queries) == 0
}

// SameStatements reports whether two renders name the same trace files and
// the same query records (counts aside): two forms of one unit must.
func (u AnswerRequestIdentityUses) SameStatements(v AnswerRequestIdentityUses) bool {
	if len(u.Labels) != len(v.Labels) || len(u.Queries) != len(v.Queries) || len(u.DisplayPrefixes) != len(v.DisplayPrefixes) {
		return false
	}
	for label := range u.Labels {
		if v.Labels[label] == 0 {
			return false
		}
	}
	for publication := range u.Queries {
		if v.Queries[publication] == 0 || u.DisplayPrefixes[publication] != v.DisplayPrefixes[publication] {
			return false
		}
	}
	return true
}

// NewAnswerRequestIdentity builds the table of one answer-composition
// dispatch from its ledger records. namesake reports whether a capture's file
// name also names another existing file the answer may cite (a repository-
// relative or work-directory file that is not the capture at path); such a
// name is not used. materialised lists the paths of an attachment that is not
// one physical source (a converted capture or a bundle, with the file it was
// prepared from): their records keep their full spelling. It returns nil when
// no record has an identity the table can state.
//
// A trace file is named by its file name only when (R-378-7 §3 (cap)):
//   - its addressable Path canonicalises equal to the capture identity of
//     every record that carries it (or that identity is empty): a Path that
//     stands for more than one capture (a bundle, a materialised attachment)
//     keeps its full spelling;
//   - exactly one capture of the dispatch has that file name, and the Path is
//     written one way;
//   - the name is not a reserved artifact blob name and names no other file.
//
// A query record is stated for a publication only while every ledger record
// of it carries the same tool call, stored result, stored summary and query
// scope.
func NewAnswerRequestIdentity(records []ObservationRecord, namesake func(label, path string) bool, materialised ...string) *AnswerRequestIdentity {
	keep := map[string]bool{}
	for _, path := range materialised {
		if path = strings.TrimSpace(path); path != "" {
			keep[canonpath.CanonicalRepoRelative(path, "")] = true
		}
	}
	type pathFacts struct {
		canon    string
		mismatch bool
	}
	paths := map[string]*pathFacts{}
	var pathOrder []string
	spellings := map[string]map[string]bool{} // canonical path -> verbatim Paths
	owners := map[string]map[string]bool{}    // file name -> canonical paths
	addOwner := func(canon string) {
		label := traceCausalProjectionArtifactBasename(canon)
		if label == "" {
			return
		}
		if owners[label] == nil {
			owners[label] = map[string]bool{}
		}
		owners[label][canon] = true
	}
	type queryFacts struct {
		key       answerRequestQueryKey
		uniform   bool
		truncated bool
	}
	queries := map[string]*queryFacts{}
	var queryOrder []string
	for _, record := range records {
		ref := record.SourceRef
		if ref.Kind != ObservationSourceRuntimeArtifact {
			continue
		}
		if path := strings.TrimSpace(ref.Path); path != "" && path == ref.Path {
			canon := canonpath.CanonicalRepoRelative(path, "")
			facts := paths[path]
			if facts == nil {
				facts = &pathFacts{canon: canon}
				paths[path] = facts
				pathOrder = append(pathOrder, path)
			}
			if identity := strings.TrimSpace(ref.CaptureIdentityPath); identity != "" {
				identityCanon := canonpath.CanonicalRepoRelative(identity, "")
				if identityCanon != canon {
					facts.mismatch = true
				}
				addOwner(identityCanon)
			}
			if spellings[canon] == nil {
				spellings[canon] = map[string]bool{}
			}
			spellings[canon][path] = true
			addOwner(canon)
		} else if path != "" {
			// A Path written with surrounding space is not an addressable
			// spelling the table can state; its capture keeps its spelling.
			addOwner(canonpath.CanonicalRepoRelative(path, ""))
		}
		publication := answerRequestPublicationOf(record.ID)
		if publication == "" {
			continue
		}
		key := answerRequestQueryKey{toolCallID: ref.ToolCallID, payloadRef: ref.PayloadRef, rawRef: ref.RawRef, queryScopeID: ref.QueryScopeID}
		facts := queries[publication]
		if facts == nil {
			queries[publication] = &queryFacts{key: key, uniform: true, truncated: record.TraceQueryCallCapacityStamped()}
			queryOrder = append(queryOrder, publication)
			continue
		}
		if facts.key != key {
			facts.uniform = false
		}
		facts.truncated = facts.truncated || record.TraceQueryCallCapacityStamped()
	}
	s := &AnswerRequestIdentity{captures: map[string]*answerRequestCapture{}, queries: map[string]*answerRequestQuery{},
		idless: map[answerRequestStoredRecord]*answerRequestQuery{}}
	kept := map[string]bool{}
	for _, path := range pathOrder {
		facts := paths[path]
		label := traceCausalProjectionArtifactBasename(facts.canon)
		eligible := !facts.mismatch && !keep[facts.canon] && label != "" && len(path) > len(label) &&
			len(spellings[facts.canon]) == 1 && len(owners[label]) == 1 &&
			ReservedRuntimeArtifactBlobKind(label) == "" &&
			(namesake == nil || !namesake(label, path))
		if !eligible {
			kept[facts.canon] = true
			continue
		}
		capture := &answerRequestCapture{label: label, path: path}
		s.captures[path] = capture
		s.labels = append(s.labels, capture)
	}
	s.keptFull = len(kept)
	ambiguous := map[answerRequestStoredRecord]bool{}
	for _, publication := range queryOrder {
		facts := queries[publication]
		s.queryTotal++
		if !facts.uniform {
			s.notUniform++
			continue
		}
		if facts.key.payloadRef == "" && facts.key.rawRef == "" && facts.key.queryScopeID == "" {
			continue
		}
		query := &answerRequestQuery{publication: publication, key: facts.key, capacityTruncated: facts.truncated}
		s.queries[publication] = query
		s.queryOrder = append(s.queryOrder, query)
		if _, seen := s.idless[facts.key.stored()]; seen {
			ambiguous[facts.key.stored()] = true
			continue
		}
		s.idless[facts.key.stored()] = query
	}
	for key := range ambiguous {
		s.idless[key] = nil
	}
	if len(s.labels) == 0 && len(s.queryOrder) == 0 {
		return nil
	}
	return s
}

// answerRequestPublicationOf returns the publication part of a trace_query
// observation id ("trace_query:publication-<digest>"), "" for any other id.
func answerRequestPublicationOf(id string) string {
	if !strings.HasPrefix(id, traceQueryPublicationCoordinatePrefix) {
		return ""
	}
	publication, suffix, ok := strings.Cut(id, "#")
	if !ok || suffix == "" || len(publication) == len(traceQueryPublicationCoordinatePrefix) {
		return ""
	}
	return publication
}

// EnableFramePresentation is set once before rendering the first read-only
// frame request. The aliases never enter a receipt, ledger or tool enum.
func (s *AnswerRequestIdentity) EnableFramePresentation() {
	if s == nil {
		return
	}
	s.frameInventories = make(map[string]string)
	for i, q := range s.queryOrder {
		q.label = fmt.Sprintf("Q%d", i+1)
	}
}

func (s *AnswerRequestIdentity) FramePresentationEnabled() bool {
	return s != nil && s.frameInventories != nil
}

// FrameInventory shares only unconditional units of this request. The caller
// supplies a typed ledger key and both views must render identically.
func (s *AnswerRequestIdentity) FrameInventory(key, reference string, render func() string) string {
	if s == nil || s.frameInventories == nil {
		return render()
	}
	var body string
	uses := s.Record(func() { body = render() })
	s.mu.Lock()
	if !s.frozen && len(s.recorders) > 0 && len(body) > len(reference) {
		if s.frameInventories[key] == body {
			s.mu.Unlock()
			return reference
		}
		s.frameInventories[key] = body
	}
	s.mu.Unlock()
	s.Commit(uses)
	return body
}

// FrameObservationLabel shortens a display coordinate only when this row
// already requires the full publication in the request's query records.
func (s *AnswerRequestIdentity) FrameObservationLabel(id string, source *AnswerRequestIdentityUses) string {
	if s == nil || s.frameInventories == nil {
		return id
	}
	pub := answerRequestPublicationOf(id)
	q := s.queries[pub]
	if q == nil || source.Queries[pub] == 0 || len(pub) <= len(q.label)+24 {
		return id
	}
	source.SavedBytes += len(pub) - len(q.label)
	source.DisplayPrefixes = map[string]bool{pub: true}
	return q.label + id[len(pub):]
}

// Record runs one render and returns what it used. The uses are not
// committed: the caller commits those of the render it keeps.
func (s *AnswerRequestIdentity) Record(render func()) AnswerRequestIdentityUses {
	if s == nil {
		render()
		return AnswerRequestIdentityUses{}
	}
	uses := &AnswerRequestIdentityUses{}
	s.mu.Lock()
	s.recorders = append(s.recorders, uses)
	depth := len(s.recorders)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.recorders = s.recorders[:depth-1]
		s.mu.Unlock()
	}()
	render()
	s.mu.Lock()
	defer s.mu.Unlock()
	return *uses
}

// Commit keeps the uses of one render: into the render that encloses it, or
// into the request when none does.
func (s *AnswerRequestIdentity) Commit(uses AnswerRequestIdentityUses) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.recorders); n > 0 {
		s.recorders[n-1].add(uses)
		return
	}
	s.committed.add(uses)
}

// CountAccountReference records, in the render in progress, one account
// reference line that is saved bytes shorter than the full account line.
func (s *AnswerRequestIdentity) CountAccountReference(saved int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.recorders); n > 0 && !s.frozen {
		s.recorders[n-1].AccountReferences++
		s.recorders[n-1].AccountSavedBytes += saved
	}
}

// Committed is what the request's committed units used.
func (s *AnswerRequestIdentity) Committed() AnswerRequestIdentityUses {
	if s == nil {
		return AnswerRequestIdentityUses{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out AnswerRequestIdentityUses
	out.add(s.committed)
	return out
}

// Freeze fixes the table after the first request: from now on a render
// compacts only the trace files and query records stated names, and records
// nothing.
func (s *AnswerRequestIdentity) Freeze(stated AnswerRequestIdentityUses) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frozen = true
	s.stated = AnswerRequestIdentityUses{}
	s.stated.add(stated)
	s.recorders = nil
}

// Frozen reports whether the first request has been committed.
func (s *AnswerRequestIdentity) Frozen() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frozen
}

// StatedTraceFiles maps each file name the frozen request stated to the
// addressable path it stands for; nil before the table is frozen.
func (s *AnswerRequestIdentity) StatedTraceFiles() map[string]string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.frozen || len(s.stated.Labels) == 0 {
		return nil
	}
	out := make(map[string]string, len(s.stated.Labels))
	for _, capture := range s.labels {
		if s.stated.Labels[capture.label] > 0 {
			out[capture.label] = capture.path
		}
	}
	return out
}

// active reports whether a write now may use a compact spelling of the given
// trace file or query record (exactly one of the two is set), and records
// the use. Callers hold s.mu.
func (s *AnswerRequestIdentity) activeLocked(label, publication string) *AnswerRequestIdentityUses {
	if s.frozen {
		if label != "" && s.stated.Labels[label] > 0 || publication != "" && s.stated.Queries[publication] > 0 {
			return &AnswerRequestIdentityUses{} // a sink: nothing more is recorded
		}
		return nil
	}
	n := len(s.recorders)
	if n == 0 {
		return nil
	}
	uses := s.recorders[n-1]
	if label != "" {
		if uses.Labels == nil {
			uses.Labels = map[string]int{}
		}
		uses.Labels[label]++
	}
	if publication != "" {
		if uses.Queries == nil {
			uses.Queries = map[string]int{}
		}
		uses.Queries[publication]++
	}
	return uses
}

// Capture returns the spelling of one capture-path typed field: the trace
// file's name when the value is the addressable path of a capture the table
// states, otherwise the value itself.
func (s *AnswerRequestIdentity) Capture(path string) string {
	if s == nil {
		return path
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.captureLocked(path)
}

func (s *AnswerRequestIdentity) captureLocked(path string) string {
	capture := s.captures[path]
	if capture == nil {
		return path
	}
	uses := s.activeLocked(capture.label, "")
	if uses == nil {
		return path
	}
	uses.CaptureFields++
	uses.SavedBytes += len(path) - len(capture.label)
	return capture.label
}

// CaptureSpan returns the spelling of one "<path>:<line>[-<line>]" typed
// reference: its path part is compacted, its line part kept. The split is
// the label authority's own locator splitter.
func (s *AnswerRequestIdentity) CaptureSpan(ref string) string {
	if s == nil {
		return ref
	}
	path, suffix := traceCausalProjectionLocatorSplitLineSuffix(ref)
	if suffix == "" {
		return s.Capture(ref)
	}
	if compact := s.Capture(path); compact != path {
		return compact + suffix
	}
	return ref
}

// CaptureSpans is CaptureSpan over a list; the list itself is not changed.
func (s *AnswerRequestIdentity) CaptureSpans(refs []string) []string {
	if s == nil || len(refs) == 0 {
		return refs
	}
	out := make([]string, len(refs))
	for i, ref := range refs {
		out[i] = s.CaptureSpan(ref)
	}
	return out
}

// Selector returns the spelling of one producer selector of the exact
// grammar trace_query mints for artifact spans,
// "artifact_spans=<path>:<a>-<b>[<domain>](,<path>:<a>-<b>[<domain>])*",
// optionally beside other ";"-separated selectors. Every span of the part
// must have that grammar and a stated capture, or the selector is returned
// unchanged.
func (s *AnswerRequestIdentity) Selector(selector string) string {
	if s == nil {
		return selector
	}
	parts := strings.Split(selector, ";")
	changed := false
	for i, part := range parts {
		body, ok := strings.CutPrefix(part, "artifact_spans=")
		if !ok {
			continue
		}
		members := strings.Split(body, ",")
		paths := make([]string, len(members))
		for j, member := range members {
			open := strings.LastIndexByte(member, '[')
			if open < 0 || !strings.HasSuffix(member, "]") {
				return selector
			}
			path, suffix := traceCausalProjectionLocatorSplitLineSuffix(member[:open])
			if suffix == "" || path == "" {
				return selector
			}
			paths[j] = path
		}
		s.mu.Lock()
		for _, path := range paths {
			if capture := s.captures[path]; capture == nil || s.frozen && s.stated.Labels[capture.label] == 0 || !s.frozen && len(s.recorders) == 0 {
				s.mu.Unlock()
				return selector
			}
		}
		for j, member := range members {
			members[j] = s.captureLocked(paths[j]) + member[len(paths[j]):]
		}
		s.mu.Unlock()
		parts[i] = "artifact_spans=" + strings.Join(members, ",")
		changed = true
	}
	if !changed {
		return selector
	}
	s.mu.Lock()
	if uses := s.activeLocked("", ""); uses != nil {
		uses.SelectorFields++
	}
	s.mu.Unlock()
	return strings.Join(parts, ";")
}

// RowRef returns the render copy of the typed source reference of a row that
// prints its own observation id: the capture fields in their compact
// spelling, and the stored result, stored summary and query scope left to
// the query record the id names, when that record is the row's own. The
// record itself is never changed.
func (s *AnswerRequestIdentity) RowRef(id string, ref ObservationSourceRef) ObservationSourceRef {
	if s == nil {
		return ref
	}
	out := ref
	s.mu.Lock()
	defer s.mu.Unlock()
	out.Path = s.captureLocked(ref.Path)
	out.CaptureIdentityPath = s.captureLocked(ref.CaptureIdentityPath)
	query := s.queries[answerRequestPublicationOf(id)]
	if query == nil || query.key.stored() != answerRequestStoredRecordOf(ref) {
		return out
	}
	s.leaveToRecordLocked(&out, ref, query)
	return out
}

func (s *AnswerRequestIdentity) leaveToRecordLocked(out *ObservationSourceRef, ref ObservationSourceRef, query *answerRequestQuery) bool {
	uses := s.activeLocked("", query.publication)
	if uses == nil {
		return false
	}
	if ref.PayloadRef != "" || ref.RawRef != "" {
		uses.LocatorFields++
		uses.SavedBytes += len(ref.PayloadRef) + len(ref.RawRef)
	}
	if ref.QueryScopeID != "" {
		uses.ScopeFields++
		uses.SavedBytes += len(ref.QueryScopeID)
	}
	out.PayloadRef, out.RawRef, out.QueryScopeID = "", "", ""
	return true
}

// IdlessRef returns the render copy of the typed source reference of a row
// that prints no observation id, and the publication whose query record the
// row must then name: its stored result, stored summary and query scope are
// left to that record only when the reference is exactly that record and no
// other publication carries the same one.
func (s *AnswerRequestIdentity) IdlessRef(ref ObservationSourceRef) (ObservationSourceRef, string) {
	if s == nil {
		return ref, ""
	}
	out := ref
	s.mu.Lock()
	defer s.mu.Unlock()
	out.Path = s.captureLocked(ref.Path)
	out.CaptureIdentityPath = s.captureLocked(ref.CaptureIdentityPath)
	query := s.idless[answerRequestStoredRecordOf(ref)]
	if query == nil || !s.leaveToRecordLocked(&out, ref, query) {
		return out, ""
	}
	if uses := s.activeLocked("", ""); uses != nil {
		uses.IdlessRows++
	}
	return out, query.publication
}

// AnswerRequestIdlessSourceRef is the JSON render copy of a source reference
// that left its stored record to the query record it names.
type AnswerRequestIdlessSourceRef struct {
	ObservationSourceRef
	QueryRecord string `json:"query_record,omitempty"`
}

// JSONRef returns the value a producer encodes for one source reference of a
// row without an observation id: the reference itself when nothing is
// compacted (its bytes unchanged), else its render copy, which names the
// query record when it left its stored record to it.
func (s *AnswerRequestIdentity) JSONRef(ref ObservationSourceRef) any {
	if s == nil {
		return ref
	}
	out, publication := s.IdlessRef(ref)
	if publication == "" {
		return out
	}
	return AnswerRequestIdlessSourceRef{ObservationSourceRef: out, QueryRecord: publication}
}

// AnswerRequestIdentityStatementHeading is the heading of the one required
// unit that states every trace file and query record the request's rows name
// in a compact spelling.
const AnswerRequestIdentityStatementHeading = "## Trace Files And Query Records"

// answerRequestIdentityStatementTeaching is the unit's one sentence. It names
// only fields its own lines and the rows print.
const answerRequestIdentityStatementTeaching = "- Rows below name a trace file by its file name, and a query by its `query_record` value listed here: a row's observation_id starts with that value, and a row without an observation_id carries it as `query_record`. Each file's full location and each query's stored record are listed once here and hold for every such row. They are locations only and add no fact; the file name and the full location name the same file.\n"

// answerRequestIdentityStatementCapacityTeaching is the unit's second
// sentence, written only when a query line it states carries its call's
// capacity stamp (§391 B2): the one field of a query line that is not a
// location, so it names itself the exception to the first sentence's
// "locations only and add no fact" (prompt red-line R7: no statement left
// that the new field contradicts).
const answerRequestIdentityStatementCapacityTeaching = "- `" + TraceQueryCallCapacityStampNote + "` on a query_record line is the one exception: it is not a location but that query's own note, stated once here, and it holds for every row of that query, also where a row's shown notes leave it out.\n"

// Statement renders the one required unit for the given uses: one line per
// trace file and one per query record they name, in ledger order. It is
// empty when they name none. A query whose call was capacity-truncated
// (typed producer stamp) carries that call-level fact on its own line.
func (s *AnswerRequestIdentity) Statement(uses AnswerRequestIdentityUses) string {
	if s == nil || uses.Empty() {
		return ""
	}
	var b strings.Builder
	b.WriteString(AnswerRequestIdentityStatementHeading + "\n\n")
	b.WriteString(answerRequestIdentityStatementTeaching)
	for _, query := range s.queryOrder {
		if uses.Queries[query.publication] > 0 && query.capacityTruncated {
			b.WriteString(answerRequestIdentityStatementCapacityTeaching)
			break
		}
	}
	for _, capture := range s.labels {
		if uses.Labels[capture.label] > 0 {
			fmt.Fprintf(&b, "- trace_file=`%s`; path=`%s`\n", capture.label, capture.path)
		}
	}
	for _, query := range s.queryOrder {
		if uses.Queries[query.publication] == 0 {
			continue
		}
		fmt.Fprintf(&b, "- query_record=`%s`", query.publication)
		if uses.DisplayPrefixes[query.publication] {
			fmt.Fprintf(&b, "; display_prefix=`%s#`", query.label)
		}
		if query.key.toolCallID != "" {
			fmt.Fprintf(&b, "; tool_call_id=`%s`", query.key.toolCallID)
		}
		if query.key.queryScopeID != "" {
			fmt.Fprintf(&b, "; query_scope=`%s`", query.key.queryScopeID)
		}
		if query.key.payloadRef != "" {
			fmt.Fprintf(&b, "; payload_ref=`%s`", query.key.payloadRef)
		}
		// Both are written whenever they are set, also when they are the same
		// file: a row's record expands to exactly its own two fields.
		if query.key.rawRef != "" {
			fmt.Fprintf(&b, "; raw_ref=`%s`", query.key.rawRef)
		}
		if query.capacityTruncated {
			b.WriteString("; " + TraceQueryCallCapacityStampNote)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// AnswerRequestIdentityReceipt is what an audit reads of the table on the
// first request's byte receipt: counts of the committed units only.
type AnswerRequestIdentityReceipt struct {
	TraceFilesStated         int `json:"trace_files_stated"`
	CapturesKeptByFullPath   int `json:"captures_kept_by_full_path"`
	QueryRecordsStated       int `json:"query_records_stated"`
	QueryRecordsTotal        int `json:"query_records_total"`
	QueryRecordsNotUniform   int `json:"query_records_not_uniform"`
	CompactedFields          int `json:"compacted_fields"`
	IdlessRowsNamingRecord   int `json:"idless_rows_naming_record"`
	CompactedBytesSaved      int `json:"compacted_bytes_saved"`
	StatementBytes           int `json:"statement_bytes"`
	AccountReferenceLines    int `json:"account_reference_lines,omitempty"`
	AccountReferenceBytesCut int `json:"account_reference_bytes_saved,omitempty"`
}

// Receipt counts the table and the given committed uses.
func (s *AnswerRequestIdentity) Receipt(uses AnswerRequestIdentityUses, statementBytes int) *AnswerRequestIdentityReceipt {
	if s == nil {
		return nil
	}
	return &AnswerRequestIdentityReceipt{
		TraceFilesStated: len(uses.Labels), CapturesKeptByFullPath: s.keptFull,
		QueryRecordsStated: len(uses.Queries), QueryRecordsTotal: s.queryTotal, QueryRecordsNotUniform: s.notUniform,
		CompactedFields:        uses.CaptureFields + uses.SelectorFields + uses.LocatorFields + uses.ScopeFields,
		IdlessRowsNamingRecord: uses.IdlessRows, CompactedBytesSaved: uses.SavedBytes, StatementBytes: statementBytes,
		AccountReferenceLines: uses.AccountReferences, AccountReferenceBytesCut: uses.AccountSavedBytes,
	}
}

// FormatObservationSourceRefForRow is FormatObservationSourceRef for a row
// that prints its own observation id, with the dispatch's identity table.
func FormatObservationSourceRefForRow(identity *AnswerRequestIdentity, id string, ref ObservationSourceRef, maxValueLen int) string {
	if identity == nil {
		return FormatObservationSourceRef(ref, maxValueLen)
	}
	return formatObservationSourceRef(identity.RowRef(id, ref), "", maxValueLen)
}

// FormatIdlessObservationSourceRef is FormatObservationSourceRef for a row
// without an observation id, with the dispatch's identity table: the row
// names the query record it left its stored record to.
func FormatIdlessObservationSourceRef(identity *AnswerRequestIdentity, ref ObservationSourceRef, maxValueLen int) string {
	if identity == nil {
		return FormatObservationSourceRef(ref, maxValueLen)
	}
	out, publication := identity.IdlessRef(ref)
	return formatObservationSourceRef(out, publication, maxValueLen)
}

// FormatObservationSpanWithIdentity is FormatObservationSpan with the
// dispatch's identity table: a selector's capture paths are compacted before
// the clamp.
func FormatObservationSpanWithIdentity(identity *AnswerRequestIdentity, span ObservationSpan, maxValueLen int) string {
	if identity != nil && span.Selector != "" {
		span.Selector = identity.Selector(span.Selector)
	}
	return FormatObservationSpan(span, maxValueLen)
}

// MergeAnswerRequestIdentityUses adds up the uses of several renders.
func MergeAnswerRequestIdentityUses(all ...AnswerRequestIdentityUses) AnswerRequestIdentityUses {
	var out AnswerRequestIdentityUses
	for _, uses := range all {
		out.add(uses)
	}
	return out
}

// Pending is what the innermost render in progress has used so far, nothing
// when none is.
func (s *AnswerRequestIdentity) Pending() AnswerRequestIdentityUses {
	if s == nil {
		return AnswerRequestIdentityUses{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out AnswerRequestIdentityUses
	if n := len(s.recorders); n > 0 {
		out.add(*s.recorders[n-1])
	}
	return out
}

// TraceFileNameNamesAnotherFile reports whether root/name, for any of the
// roots (the repository and the work directory), is an existing file other
// than the capture at path: such a name means that file when an answer cites
// it, so it never stands for the capture.
func TraceFileNameNamesAnotherFile(name, capture string, roots ...string) bool {
	captureInfo, captureErr := os.Stat(capture)
	for _, root := range roots {
		if root = strings.TrimSpace(root); root == "" {
			continue
		}
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil || info.IsDir() {
			continue
		}
		if captureErr == nil && os.SameFile(info, captureInfo) {
			continue
		}
		return true
	}
	return false
}
