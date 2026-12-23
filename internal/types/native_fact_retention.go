package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sync"
	"time"
)

// This is an encoded native-core budget, not a Go heap limit. It is shared by
// all explorer branches in one source epoch; visible handles remain local to
// each branch until an explicit merge. Session history keeps its own budgets.
const (
	nativeFactRetentionQueryLimit = 128
	nativeFactRetentionByteLimit  = 16 << 20
)

// NativeFactRetentionStatus describes retention, never query execution or
// completeness. A bounded last-omission receipt is deliberately not a roster
// or a count of unique omitted queries.
type NativeFactRetentionStatus struct {
	RetainedQueries  int    `json:"retained_queries"`
	EncodedBytes     int    `json:"encoded_bytes"`
	QueryLimit       int    `json:"query_limit"`
	EncodedByteLimit int    `json:"encoded_byte_limit"`
	CapacityOmitted  bool   `json:"capacity_omitted"`
	LastSource       string `json:"last_source,omitempty"`
	LastQuery        string `json:"last_query,omitempty"`
}

type nativeFactRetentionPool struct {
	mu      sync.Mutex
	entries map[string]*retainedNativeFact
	queries int
	bytes   int
}

// Only this package creates a frozen native core. The JSON string is not a
// persistence/import format: unexported producer witnesses travel separately
// and can neither be decoded from JSON nor signed by a consumer.
type retainedNativeFact struct {
	key        string
	encoded    string
	queries    int
	witness    nativeFactWitness
	generation *traceSourceReadGeneration
}

// nativeFactWire carries every typed in-process identity a live row carries:
// OwnWorkAccounts (HMC377 R-377-12 ⑥) is carried exactly as RankSubjects and
// PriorityOverlaps are, so a retained copy names the same own-work account
// parts as its live publication and every consumer decides the same way.
type nativeFactWire struct {
	Result                 ToolResult
	IOEndpoints            []*TraceIORequestEndpoints
	IOTargets              []traceIOProjectionTarget
	RankSubjects           map[int]TraceRankSubjects            `json:",omitempty"`
	PriorityOverlaps       map[int]TraceRunnablePriorityOverlap `json:",omitempty"`
	OwnWorkAccounts        map[int]TraceOwnWorkAccountRef       `json:",omitempty"`
	Frame                  *nativeFactFrame                     `json:",omitempty"`
	BundleWindowStats      []int                                `json:",omitempty"`
	BusinessSpans          []TraceBusinessSpanCandidate
	BusinessRefData        []TraceBusinessSpanCandidate
	BusinessSources        []nativeFactSourceVersion
	PairReport             string
	Source                 nativeFactSourceVersion
	Replay                 nativeFactReplayVersion
	Statistics             nativeFactReplayVersion
	StatisticsAvailability string
	StatisticsSource       string
	PairReplay             [2]nativeFactReplayVersion
	PairMaterial           [2]string
}

// Frame comparison consumes these private producer facts after checking the
// publication seal. Keep them in the same digest and byte budget as the rows,
// without retaining the review text, selection or a second live result.
type nativeFactFrame struct {
	CoveredViews []string                 `json:",omitempty"`
	Samples      []TraceFrameSpanSample   `json:",omitempty"`
	LockWork     []nativeFactLockWork     `json:",omitempty"`
	Wait         *TraceFrameWaitEvidence  `json:",omitempty"`
	Delay        []TraceFrameDelaySection `json:",omitempty"`
}

type nativeFactLockWork struct {
	Window TraceLockWorkWindow
	Work   []TraceLockWorkInstance // Window.Work is deliberately omitted from public JSON.
}

type nativeFactSourceVersion struct{ Path, PhysicalSource, Version string }
type nativeFactNavigationVersion struct {
	QueryPath, Views, Params, Material string
	Source                             nativeFactSourceVersion
}
type nativeFactReplayVersion struct {
	Source           nativeFactSourceVersion
	Params           string
	Native, Prepared *nativeFactNavigationVersion
}

func nativeFactSourceVersionOf(source TraceQuerySourceReadRef) nativeFactSourceVersion {
	return nativeFactSourceVersion{source.path, source.physicalSource, source.identity.CacheToken()}
}

func nativeFactNavigationVersionOf(nav *traceIntervalNavigation) *nativeFactNavigationVersion {
	if nav == nil {
		return nil
	}
	return &nativeFactNavigationVersion{QueryPath: nav.queryPath, Views: nav.views, Params: nav.params,
		Material: nav.material.GenerationCacheKey(), Source: nativeFactSourceVersionOf(nav.source)}
}

func nativeFactReplayVersionOf(replay TraceQueryWindowReplayRef) nativeFactReplayVersion {
	return nativeFactReplayVersion{Source: nativeFactSourceVersionOf(replay.source), Params: replay.params,
		Native: nativeFactNavigationVersionOf(replay.nativeNavigation), Prepared: nativeFactNavigationVersionOf(replay.preparedSource)}
}

type nativeFactWitness struct {
	sourceRead   TraceQuerySourceReadRef
	replay       TraceQueryWindowReplayRef
	selection    TraceEventSelectionAcquisitionRef
	statistics   TraceStatisticsRef
	pair         RuntimeMeasurementPairRef
	businessRefs []TraceBusinessSpanRef
	rows         []nativeFactRowWitness
}

type nativeFactRowWitness struct {
	dispatchNoteIndex int // 1-based link into this immutable encoded row; zero = no private live mint
	raw               *runtimeRawMeasurementWitness
	measurement       *runtimeMeasurementFactWitness
	aggregate         AnswerAggregateKind
	sampling          *runtimeSamplingPublicationWitness
	resource          *runtimeResourcePublicationWitness
	ioIdentity        *traceIORequestIdentity
	ioTarget          traceIOProjectionTarget
	caveats           []TraceIntegrityCaveatForm
	windowTable       *traceWindowTableWitness // §391 T1: the live row's typed window-table identity
	callStampAt       int                      // §391 B2: the live row's typed call capacity stamp position
}

func nativeFactWireValue(result ToolResult) nativeFactWire {
	// Do not retain the tool's explanatory summary, generic handoff, repair
	// advice or model-owned investigation closure. These are not native facts.
	wire := nativeFactWire{Result: ToolResult{
		ToolName: result.ToolName, RawRef: result.RawRef, Observations: result.Observations,
		TraceEvidenceAuthority: result.TraceEvidenceAuthority, EnumerationAuthority: result.EnumerationAuthority,
		Success: result.Success, Timestamp: result.Timestamp,
	}, BusinessSpans: result.TraceBusinessSpanCandidates, PairReport: result.RuntimeMeasurementPair.report}
	if len(result.TraceFrameBundleCoveredViews) != 0 || len(result.TraceFrameSpanSamples) != 0 ||
		len(result.TraceFrameLockWork) != 0 || result.TraceFrameWaitEvidence != nil || len(result.TraceFrameDelay) != 0 {
		wire.Frame = &nativeFactFrame{
			CoveredViews: result.TraceFrameBundleCoveredViews, Samples: result.TraceFrameSpanSamples,
			Wait: result.TraceFrameWaitEvidence, Delay: result.TraceFrameDelay,
			LockWork: make([]nativeFactLockWork, len(result.TraceFrameLockWork)),
		}
		for i, window := range result.TraceFrameLockWork {
			wire.Frame.LockWork[i] = nativeFactLockWork{Window: window, Work: window.Work}
		}
	}
	wire.Source, wire.Replay = nativeFactSourceVersionOf(result.TraceQuerySourceRead), nativeFactReplayVersionOf(result.TraceQueryWindowReplay)
	wire.Statistics = nativeFactReplayVersionOf(result.TraceStatistics.replay)
	wire.StatisticsAvailability, wire.StatisticsSource = result.TraceStatistics.availability, result.TraceStatistics.physicalSource
	for i := range result.RuntimeMeasurementPair.replay {
		wire.PairReplay[i] = nativeFactReplayVersionOf(result.RuntimeMeasurementPair.replay[i])
		wire.PairMaterial[i] = result.RuntimeMeasurementPair.material[i].GenerationCacheKey()
	}
	for _, ref := range result.TraceBusinessSpanRefs {
		wire.BusinessRefData = append(wire.BusinessRefData, ref.data)
		wire.BusinessSources = append(wire.BusinessSources, nativeFactSourceVersionOf(ref.source))
	}
	for i, row := range result.Observations {
		if row.TraceBundleWindowStat {
			wire.BundleWindowStats = append(wire.BundleWindowStats, i)
		}
		wire.IOEndpoints = append(wire.IOEndpoints, row.IORequestEndpoints)
		target := traceIOProjectionTarget{}
		if row.IORequestEndpoints != nil {
			target = row.IORequestEndpoints.projectionTarget
		}
		wire.IOTargets = append(wire.IOTargets, target)
		if row.TraceRankSubjects != nil {
			if wire.RankSubjects == nil {
				wire.RankSubjects = make(map[int]TraceRankSubjects)
			}
			wire.RankSubjects[i] = *row.TraceRankSubjects
		}
		if row.TracePriorityOverlap != nil {
			if wire.PriorityOverlaps == nil {
				wire.PriorityOverlaps = make(map[int]TraceRunnablePriorityOverlap)
			}
			wire.PriorityOverlaps[i] = *row.TracePriorityOverlap
		}
		if row.TraceOwnWorkAccount != nil {
			if wire.OwnWorkAccounts == nil {
				wire.OwnWorkAccounts = make(map[int]TraceOwnWorkAccountRef)
			}
			wire.OwnWorkAccounts[i] = *row.TraceOwnWorkAccount
		}
	}
	return wire
}

func nativeFactCoreDigest(result ToolResult) ([32]byte, bool) {
	// A scoped ledger projection still carries its parent's census. It may
	// display window rows, but cannot replace or re-publish the full bundle.
	if result.frameWindowStatsOnly {
		return [32]byte{}, false
	}
	data, err := json.Marshal(nativeFactWireValue(result))
	if err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256(data), true
}

func nativeFactCurrentPublication(m *MutableState, result ToolResult) (*runtimeCurrentQueryCensus, bool) {
	census := result.TraceQueryWindowReplay.currentRows
	if m == nil || census == nil || census.generation == nil || census.generation.nativeFactsRetired.Load() ||
		!result.Success || CanonicalToolName(result.ToolName) != "trace_query" || result.ReusedFromRunMemo || result.TraceViewCancellation != nil || len(census.populations) == 0 {
		return nil, false
	}
	m.mu.RLock()
	current := m.traceSourceReadGeneration == census.generation
	m.mu.RUnlock()
	digest, ok := nativeFactCoreDigest(result)
	if !current || !ok || digest != census.nativeCoreDigest {
		return nil, false
	}
	input := ObservationLedgerInput{runtimeMeasurementPairConsumer: m}
	checked := make(map[runtimeDisplayQueryKey]bool)
	for _, population := range census.populations {
		if population.ambiguous || len(population.rows) == 0 {
			return nil, false
		}
	}
	for _, row := range result.Observations {
		key := runtimeDisplayKey(row.SourceRef)
		population, exists := census.populations[key]
		if key == "" || !exists {
			return nil, false
		}
		if !checked[key] {
			if runtimeMeasurementOriginalSource(input, population.result, row.SourceRef) == "" {
				return nil, false
			}
			checked[key] = true
		}
	}
	return census, true
}

// CurrentNativeTracePublication checks that a query still owns its exact
// producer rows and physical source in this investigation.
func (m *MutableState) CurrentNativeTracePublication(result ToolResult) bool {
	_, current := nativeFactCurrentPublication(m, result)
	return current
}

// CurrentNativeTraceQueryMemo reuses a sealed query from the current
// investigation only while its producer rows and physical source are current.
func (m *MutableState) CurrentNativeTraceQueryMemo(tool, key string) (ToolResult, bool) {
	result, ok := m.ToolResultMemo(tool, key)
	if !ok {
		return ToolResult{}, false
	}
	if _, current := nativeFactCurrentPublication(m, result); !current {
		return ToolResult{}, false
	}
	return result, true
}

func freezeNativeFact(result ToolResult, census *runtimeCurrentQueryCensus) *retainedNativeFact {
	wire := nativeFactWireValue(result)
	encoded, err := json.Marshal(wire)
	if err != nil {
		return nil
	}
	// Identity excludes only observation capture time. The complete rows,
	// sources, query/payload identities, windows and native authority remain.
	// A repeated physical query does not consume another retention slot.
	identity := wire
	identity.Result.Timestamp = time.Time{}
	identity.Result.Observations = append([]ObservationRecord(nil), wire.Result.Observations...)
	for i := range identity.Result.Observations {
		identity.Result.Observations[i].ObservedAt = ""
	}
	identityBytes, err := json.Marshal(identity)
	if err != nil {
		return nil
	}
	digest := sha256.Sum256(identityBytes)
	witness := nativeFactWitness{
		sourceRead: result.TraceQuerySourceRead, replay: result.TraceQueryWindowReplay,
		selection: result.TraceEventSelectionAcquisition, statistics: result.TraceStatistics,
		pair:         result.RuntimeMeasurementPair,
		businessRefs: append([]TraceBusinessSpanRef(nil), result.TraceBusinessSpanRefs...),
	}
	for _, row := range result.Observations {
		private := nativeFactRowWitness{
			raw: row.runtimeRawMeasurementPublication, measurement: row.runtimeMeasurementFactIdentity,
			aggregate: row.aggregateKind, sampling: row.runtimeSamplingPublication,
			resource: row.runtimeResourcePublication, ioIdentity: row.ioRequestIdentity,
			caveats:     cloneTraceIntegrityCaveatForms(row.TraceIntegrityCaveatForms),
			windowTable: row.traceWindowTable,
			callStampAt: row.traceQueryCallCapacityStampAt,
		}
		if row.IORequestEndpoints != nil {
			private.ioTarget = row.IORequestEndpoints.projectionTarget
		}
		if row.traceWakeupDispatchMint != "" {
			for i, note := range row.RichNotes {
				if note == row.traceWakeupDispatchMint {
					private.dispatchNoteIndex = i + 1
					break
				}
			}
		}
		witness.rows = append(witness.rows, private)
	}
	return &retainedNativeFact{key: hex.EncodeToString(digest[:]), encoded: string(encoded),
		queries: len(census.populations), witness: witness, generation: census.generation}
}

func (f *retainedNativeFact) result() (ToolResult, bool) {
	var wire nativeFactWire
	if f == nil || json.Unmarshal([]byte(f.encoded), &wire) != nil || len(wire.Result.Observations) != len(f.witness.rows) || len(wire.IOEndpoints) != len(f.witness.rows) {
		return ToolResult{}, false
	}
	r := wire.Result
	if frame := wire.Frame; frame != nil {
		r.TraceFrameBundleCoveredViews, r.TraceFrameSpanSamples = frame.CoveredViews, frame.Samples
		r.TraceFrameWaitEvidence, r.TraceFrameDelay = frame.Wait, frame.Delay
		for _, lock := range frame.LockWork {
			lock.Window.Work = lock.Work
			r.TraceFrameLockWork = append(r.TraceFrameLockWork, lock.Window)
		}
	}
	for _, i := range wire.BundleWindowStats {
		if i < 0 || i >= len(r.Observations) {
			return ToolResult{}, false
		}
		r.Observations[i].TraceBundleWindowStat = true
	}
	r.TraceQuerySourceRead, r.TraceQueryWindowReplay = f.witness.sourceRead, f.witness.replay
	r.TraceEventSelectionAcquisition, r.TraceStatistics = f.witness.selection, f.witness.statistics
	r.RuntimeMeasurementPair = f.witness.pair
	r.TraceBusinessSpanCandidates = wire.BusinessSpans
	r.TraceBusinessSpanRefs = append([]TraceBusinessSpanRef(nil), f.witness.businessRefs...)
	for i := range r.Observations {
		row, private := &r.Observations[i], f.witness.rows[i]
		if i := private.dispatchNoteIndex; i > 0 && i <= len(row.RichNotes) {
			row.traceWakeupDispatchMint = row.RichNotes[i-1]
		}
		row.runtimeRawMeasurementPublication, row.runtimeMeasurementFactIdentity = private.raw, private.measurement
		row.aggregateKind, row.runtimeSamplingPublication, row.runtimeResourcePublication = private.aggregate, private.sampling, private.resource
		row.ioRequestIdentity, row.IORequestEndpoints = private.ioIdentity, wire.IOEndpoints[i]
		row.TraceIntegrityCaveatForms = cloneTraceIntegrityCaveatForms(private.caveats)
		row.traceWindowTable = private.windowTable
		row.traceQueryCallCapacityStampAt = private.callStampAt
		if row.IORequestEndpoints != nil {
			row.IORequestEndpoints.projectionTarget = private.ioTarget
		}
		if subjects, ok := wire.RankSubjects[i]; ok {
			row.TraceRankSubjects = &subjects
		}
		if overlap, ok := wire.PriorityOverlaps[i]; ok {
			row.TracePriorityOverlap = &overlap
		}
		if account, ok := wire.OwnWorkAccounts[i]; ok {
			row.TraceOwnWorkAccount = &account
		}
	}
	return r, true
}

// Called only by AppendDispatchToolResult, while no MutableState lock is held.
func (m *MutableState) retainNativeFact(result ToolResult, replacement *turnAReplacementToken) {
	census, valid := nativeFactCurrentPublication(m, result)
	if !valid {
		return
	}
	frozen := freezeNativeFact(result, census)
	if frozen == nil {
		return
	}
	m.completeNativeFactAdmission(census.generation, replacement, frozen,
		result.Observations[0].SourceRef.Path, result.Observations[0].SourceRef.QueryScopeID)
}

// Finish an already validated admission. The collection token is captured
// before validation/encoding. Check it before touching shared capacity, then
// publish capacity and visibility in one critical section. Lock order is
// m.mu -> pool.mu; pool.admit has no callbacks and never acquires m.mu.
func (m *MutableState) completeNativeFactAdmission(generation *traceSourceReadGeneration, replacement *turnAReplacementToken, frozen *retainedNativeFact, source, query string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if generation == nil || m.turnAReplacementToken != replacement || m.traceSourceReadGeneration != generation || generation.nativeFactsRetired.Load() {
		return
	}
	if frozen == nil || frozen.generation != generation {
		return
	}
	stored, omitted := generation.nativeFacts.admit(frozen)
	if omitted {
		m.nativeFactRetentionOmission = NativeFactRetentionStatus{CapacityOmitted: true,
			LastSource: source, LastQuery: query}
		return
	}
	if stored == nil {
		return
	}
	if m.nativeFactRetentionHandles == nil {
		m.nativeFactRetentionHandles = make(map[string]*retainedNativeFact)
	}
	if _, exists := m.nativeFactRetentionHandles[stored.key]; !exists {
		m.nativeFactRetentionHandles[stored.key] = stored
		m.nativeFactRetentionOrder = append(m.nativeFactRetentionOrder, stored.key)
	}
}

// Replacement only intersects existing registrations. A complete private
// producer census and its exact core digest are necessary, but never create a
// new retention admission here. Current physical-source checks still run when
// the retained publication is consumed.
func nativeFactReplacementKeys(results []ToolResult) map[string]*traceSourceReadGeneration {
	keys := make(map[string]*traceSourceReadGeneration)
	for _, result := range results {
		census := result.TraceQueryWindowReplay.currentRows
		if census == nil || census.generation == nil || census.generation.nativeFactsRetired.Load() ||
			!result.Success || CanonicalToolName(result.ToolName) != "trace_query" || result.ReusedFromRunMemo || result.TraceViewCancellation != nil {
			continue
		}
		digest, ok := nativeFactCoreDigest(result)
		if !ok || digest != census.nativeCoreDigest {
			continue
		}
		if frozen := freezeNativeFact(result, census); frozen != nil {
			keys[frozen.key] = census.generation
		}
	}
	return keys
}

func (m *MutableState) reconcileNativeFactHandlesLocked(keys map[string]*traceSourceReadGeneration) {
	kept := make(map[string]*retainedNativeFact)
	var order []string
	for _, key := range m.nativeFactRetentionOrder {
		fact := m.nativeFactRetentionHandles[key]
		if fact != nil && keys[key] == fact.generation && fact.generation == m.traceSourceReadGeneration && !fact.generation.nativeFactsRetired.Load() {
			kept[key] = fact
			order = append(order, key)
		}
	}
	m.nativeFactRetentionHandles, m.nativeFactRetentionOrder = kept, order
	// An old omission is not an omission from the new explicit collection.
	// Shared pool capacity remains unchanged and is not reclaimed by replacement.
	m.nativeFactRetentionOmission = NativeFactRetentionStatus{}
}

// Admission is all-or-nothing; no row or table is clipped to fit the budget.
func (pool *nativeFactRetentionPool) admit(frozen *retainedNativeFact) (*retainedNativeFact, bool) {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	stored := pool.entries[frozen.key]
	omitted := false
	if stored == nil {
		if pool.queries+frozen.queries > nativeFactRetentionQueryLimit || pool.bytes+len(frozen.encoded) > nativeFactRetentionByteLimit {
			omitted = true
		} else {
			if pool.entries == nil {
				pool.entries = make(map[string]*retainedNativeFact)
			}
			pool.entries[frozen.key] = frozen
			pool.queries += frozen.queries
			pool.bytes += len(frozen.encoded)
			stored = frozen
		}
	}
	return stored, omitted
}

func cloneNativeFactHandles(in map[string]*retainedNativeFact) map[string]*retainedNativeFact {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]*retainedNativeFact, len(in))
	for key, fact := range in {
		out[key] = fact // frozen value, never mutated after insertion
	}
	return out
}

// Caller holds m.mu; snapshot was obtained under the fork's RLock. The merge
// is independent of historical ToolResult positions and their truncation.
func (m *MutableState) mergeNativeFactHandlesLocked(generation *traceSourceReadGeneration, handles map[string]*retainedNativeFact, order []string, omission NativeFactRetentionStatus) bool {
	if generation == nil || generation != m.traceSourceReadGeneration || generation.nativeFactsRetired.Load() {
		return false
	}
	changed := false
	for _, key := range order {
		fact := handles[key]
		if fact == nil || fact.generation != generation || m.nativeFactRetentionHandles[key] != nil {
			continue
		}
		if m.nativeFactRetentionHandles == nil {
			m.nativeFactRetentionHandles = make(map[string]*retainedNativeFact)
		}
		m.nativeFactRetentionHandles[key] = fact
		m.nativeFactRetentionOrder = append(m.nativeFactRetentionOrder, key)
		if result, ok := fact.result(); ok {
			for _, ref := range traceQueryPublishedBlobRefsFromToolResult(result) {
				m.registerTraceQueryBlobRefLocked(ref)
			}
			m.registerTraceQuerySourceReadLocked(result)
			m.registerTraceBusinessSpanRefsLocked(result)
		}
		changed = true
	}
	if omission.CapacityOmitted && m.nativeFactRetentionOmission != omission {
		m.nativeFactRetentionOmission = omission
		changed = true
	}
	return changed
}

func (m *MutableState) NativeFactRetentionStatus() NativeFactRetentionStatus {
	status := NativeFactRetentionStatus{QueryLimit: nativeFactRetentionQueryLimit, EncodedByteLimit: nativeFactRetentionByteLimit}
	if m == nil {
		return status
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.traceSourceReadGeneration == nil || m.traceSourceReadGeneration.nativeFactsRetired.Load() {
		return status
	}
	status.CapacityOmitted, status.LastSource, status.LastQuery = m.nativeFactRetentionOmission.CapacityOmitted, m.nativeFactRetentionOmission.LastSource, m.nativeFactRetentionOmission.LastQuery
	for _, fact := range m.nativeFactRetentionHandles {
		status.RetainedQueries += fact.queries
		status.EncodedBytes += len(fact.encoded)
	}
	return status
}

func (m *MutableState) observationLedgerNativeToolResults(base []ToolResult) []ToolResult {
	if m == nil {
		return base
	}
	// Preflight runs before tool dispatch. Keep its paired receipt available to
	// both the native table contract and the comparison catalog, even when the
	// dispatch history omits it. Consumers still revalidate each source.
	if prepared, ok := m.ToolResultMemo(PreparedFrameMeasurementMemo, "window_stats"); ok {
		pair := prepared.RuntimeMeasurementPair
		present := false
		for _, result := range base {
			if result.RuntimeMeasurementPair.comparisonResults == pair.comparisonResults {
				present = true
				break
			}
		}
		if !present && pair.report != "" {
			base = append(base, prepared)
		}
	}
	m.mu.RLock()
	order := append([]string(nil), m.nativeFactRetentionOrder...)
	handles := cloneNativeFactHandles(m.nativeFactRetentionHandles)
	m.mu.RUnlock()
	// This repairs absent whole results, not damaged current results. A copied
	// producer census suppresses recovery even when its current rows changed:
	// the original validators must still reject that current representation.
	// Different producer incarnations remain independent; a broad query scope
	// must not hide another window or turn a conflicting row into a valid one.
	seen := make(map[*runtimeCurrentQueryCensus]bool)
	for _, result := range base {
		if census := result.TraceQueryWindowReplay.currentRows; census != nil && result.Success && !result.ReusedFromRunMemo && result.TraceViewCancellation == nil {
			seen[census] = true
		}
	}
	// result() restores this same census pointer from the immutable witness.
	// Skip already-present queries before decoding rows or hashing the base.
	order = slices.DeleteFunc(order, func(key string) bool {
		return seen[handles[key].witness.replay.currentRows]
	})
	if len(order) == 0 {
		return base
	}
	exact := make(map[string]bool)
	for _, result := range base {
		if census, ok := nativeFactCurrentPublication(m, result); ok {
			if frozen := freezeNativeFact(result, census); frozen != nil {
				exact[frozen.key] = true
			}
		}
	}
	out := append([]ToolResult(nil), base...)
	for _, key := range order {
		if exact[key] {
			continue
		}
		result, ok := handles[key].result()
		if !ok {
			continue
		}
		census, valid := nativeFactCurrentPublication(m, result)
		if !valid {
			continue
		}
		if seen[census] {
			continue // indivisible native query population, never partial injection
		}
		out = append(out, result)
		seen[census], exact[key] = true, true
	}
	return out
}
