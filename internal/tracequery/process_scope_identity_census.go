package tracequery

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"

	"github.com/hanchaoqun/codrax/internal/attachment"
)

// process_scope_identity_census.go — NS-COLL-1 whole-artifact identity facts
// (§391 p1e fix-up, critic B1).
//
// Witness (critic winreal probe, 网易云 9.15.20, X2 capture A): pid 1371 is a
// native host process with 17 scheduler/binder rows at 168.10–168.14 and also
// the namespace pid of container host 8924 (2,026 B|1371| rows). The tool
// builds a windowed index for every explicit-window query on a large file;
// resolving identity over that slice made the same pid the container in
// window 165.90–166.00 ("pid 1371 is not a host process id in this trace" —
// false) and the native host in window 168.00–168.20 or on the streamed path.
// The admission gate read a signal that moved with the query window.
//
// Fix: the identity facts are a property of the artifact, collected once per
// artifact generation and never from a loaded slice:
//
//   - a non-windowed index holds every admitted event of its artifacts, so
//     its census is built from its own events (once per Index);
//   - a windowed or relation-pruned index takes the census of a single
//     streaming pass over each causally admitted artifact — the same parser,
//     every parsed row, no window gate, no prune, no event budget — cached per
//     artifact generation (traceAnchorKey) with a singleflight, so one file is
//     scanned at most once however many windows are queried;
//   - the streaming span locator collects the same census inside its own
//     whole-file pass (stream_span_locate.go).
//
// When no whole-artifact census can be obtained (no scannable artifact, an
// admitted perf artifact whose rows pass an identity scrub the raw scan
// cannot mirror, a failed or changed artifact, the defensive fact cap), the
// request fails closed: the pid is matched only as a host TGID and the
// disclosure states that the facts cover only the loaded slice.
//
// The census is pid-independent (every host TGID seen, and per payload pid
// the host processes carrying it from another namespace), so one census
// answers every process-scope pid of the artifact.

// processIdentityCensusEntryCap bounds one census (host TGIDs plus
// payload/host pairs). Real captures hold a few thousand; a pathological
// artifact degrades to the fail-closed identity instead of holding an
// unbounded map. A variable only so tests can exercise the degrade.
var processIdentityCensusEntryCap = 1 << 20

// processIdentityCensusCacheBudgetEntries / MaxItems bound the per-generation
// cache (true LRU on hits).
const (
	processIdentityCensusCacheBudgetEntries = 4 << 20
	processIdentityCensusCacheMaxItems      = 32
)

// Typed reasons a whole-artifact census is unavailable ("" = available).
const (
	processIdentityDegradeNoArtifact   = "no_scannable_artifact"
	processIdentityDegradePerfArtifact = "perf_artifact_present"
	processIdentityDegradeScanFailed   = "artifact_scan_failed"
	processIdentityDegradeOverflow     = "identity_fact_cap_overflow"
	processIdentityDegradeScanStopped  = "scan_stopped_before_end_of_trace"
)

type processIdentityPayloadRows struct {
	rows int
	// emissionPair: at least one B/E/C row — the closed emission-pair action
	// set of LCK-2 (ns_span_derivation.go); async S/F payload subjects never
	// establish a process mapping.
	emissionPair bool
}

// processIdentityCensus is the whole-artifact identity fact set. READ-ONLY
// once cached or memoized.
type processIdentityCensus struct {
	hosts map[int]struct{}
	// payloads: payload pid -> host TGID -> rows, only for trace-mark rows
	// whose payload pid differs from their known host TGID.
	payloads map[int]map[int]*processIdentityPayloadRows
	entries  int
	overflow bool
	lastHost int
}

func newProcessIdentityCensus() *processIdentityCensus {
	return &processIdentityCensus{hosts: map[int]struct{}{}, payloads: map[int]map[int]*processIdentityPayloadRows{}}
}

func (c *processIdentityCensus) observe(ev Event) {
	if c == nil || c.overflow || ev.TGID <= 0 {
		return
	}
	if ev.TGID != c.lastHost {
		if _, ok := c.hosts[ev.TGID]; !ok {
			c.hosts[ev.TGID] = struct{}{}
			c.entries++
		}
		c.lastHost = ev.TGID
	}
	if ev.Type == EventTraceMark && ev.SpanPID > 0 && ev.SpanPID != ev.TGID {
		if ev.SpanAction == "C" {
			// A counter sample carries a process identity only when its owner
			// and value parsed (the same admission LCK-2 applies).
			if sample := parseTraceCounterSample(ev); !sample.identityOK || !sample.numericValid {
				return
			}
		}
		byHost := c.payloads[ev.SpanPID]
		if byHost == nil {
			byHost = map[int]*processIdentityPayloadRows{}
			c.payloads[ev.SpanPID] = byHost
		}
		rows := byHost[ev.TGID]
		if rows == nil {
			rows = &processIdentityPayloadRows{}
			byHost[ev.TGID] = rows
			c.entries++
		}
		rows.rows++
		switch ev.SpanAction {
		case "B", "E", "C":
			rows.emissionPair = true
		}
	}
	if c.entries > processIdentityCensusEntryCap {
		c.overflow = true
		c.hosts, c.payloads = nil, nil
	}
}

// merge folds another artifact's census into c (union of hosts, summed rows).
func (c *processIdentityCensus) merge(o *processIdentityCensus) {
	if c == nil || o == nil || c.overflow {
		return
	}
	if o.overflow {
		c.overflow = true
		c.hosts, c.payloads = nil, nil
		return
	}
	for h := range o.hosts {
		if _, ok := c.hosts[h]; !ok {
			c.hosts[h] = struct{}{}
			c.entries++
		}
	}
	for payload, byHost := range o.payloads {
		dst := c.payloads[payload]
		if dst == nil {
			dst = map[int]*processIdentityPayloadRows{}
			c.payloads[payload] = dst
		}
		for host, rows := range byHost {
			d := dst[host]
			if d == nil {
				d = &processIdentityPayloadRows{}
				dst[host] = d
				c.entries++
			}
			d.rows += rows.rows
			d.emissionPair = d.emissionPair || rows.emissionPair
		}
	}
	if c.entries > processIdentityCensusEntryCap {
		c.overflow = true
		c.hosts, c.payloads = nil, nil
	}
}

// identity resolves one requested pid against the whole-artifact facts.
func (c *processIdentityCensus) identity(pid int) processScopeIdentity {
	id := processScopeIdentityWithoutTrace(pid)
	if c == nil || pid <= 0 {
		return id
	}
	byHost := c.payloads[pid]
	for host, rows := range byHost {
		if rows.emissionPair {
			id.NamespaceHosts = append(id.NamespaceHosts, host)
		}
	}
	sort.Ints(id.NamespaceHosts)
	if _, hostPresent := c.hosts[pid]; !hostPresent {
		switch len(id.NamespaceHosts) {
		case 0:
		case 1:
			id.Basis, id.HostTGID = processScopeBasisNamespacePID, id.NamespaceHosts[0]
		default:
			id.Basis, id.HostTGID = processScopeBasisNamespaceAmbiguous, 0
		}
	}
	for host, rows := range byHost {
		if id.Basis == processScopeBasisNamespacePID && host == id.HostTGID {
			continue
		}
		id.ForeignRows += rows.rows
		if !rows.emissionPair {
			id.NamespaceHosts = append(id.NamespaceHosts, host)
		}
	}
	sort.Ints(id.NamespaceHosts)
	return id
}

// sliceOnlyIdentity is the fail-closed identity: the pid is matched only as a
// host TGID; the facts of the partial census (a loaded slice or a scanned
// prefix) are kept only for the disclosure of foreign rows inside it.
func (c *processIdentityCensus) sliceOnlyIdentity(pid int, reason, scope string) processScopeIdentity {
	id := processScopeIdentityWithoutTrace(pid)
	id.SliceOnly, id.SliceReason, id.SliceRange = true, reason, scope
	if c != nil && !c.overflow && pid > 0 {
		for host, rows := range c.payloads[pid] {
			id.ForeignRows += rows.rows
			id.NamespaceHosts = append(id.NamespaceHosts, host)
		}
		sort.Ints(id.NamespaceHosts)
	}
	return id
}

// resolveProcessScopeIdentity resolves an explicit process-scope pid against
// whole-artifact identity facts; it fails closed to the host basis with a
// slice-only disclosure when no whole-artifact facts are available.
func resolveProcessScopeIdentity(idx *Index, pid int) processScopeIdentity {
	if idx == nil || pid <= 0 {
		return processScopeIdentityWithoutTrace(pid)
	}
	census, degrade := idx.processIdentityFacts()
	if census != nil {
		return census.identity(pid)
	}
	slice := newProcessIdentityCensus()
	for i := range idx.Events {
		slice.observe(idx.Events[i])
	}
	return slice.sliceOnlyIdentity(pid, degrade, processScopeLoadedSliceRange(idx))
}

func processScopeLoadedSliceRange(idx *Index) string {
	return fmt.Sprintf("time %.6f..%.6f seconds, lines %d..%d", idx.IndexTimeStart, idx.IndexTimeEnd, idx.IndexLineStart, idx.IndexLineEnd)
}

// processIdentityFacts returns the memoized whole-artifact census of this
// Index, or nil plus the typed degrade reason.
func (idx *Index) processIdentityFacts() (*processIdentityCensus, string) {
	if idx == nil {
		return nil, processIdentityDegradeNoArtifact
	}
	idx.processIdentityOnce.Do(func() {
		idx.processIdentity, idx.processIdentityDegrade = collectIndexProcessIdentityCensus(idx)
	})
	return idx.processIdentity, idx.processIdentityDegrade
}

func collectIndexProcessIdentityCensus(idx *Index) (*processIdentityCensus, string) {
	if !idx.Windowed && !idx.RelationScoped {
		// A non-windowed build admits every parsed event of its artifacts
		// (a budget overflow is a build denial, never a carve).
		c := newProcessIdentityCensus()
		for i := range idx.Events {
			c.observe(idx.Events[i])
		}
		if c.overflow {
			return nil, processIdentityDegradeOverflow
		}
		return c, ""
	}
	// Roster mirrors the composite merge admission: causally incompatible
	// artifacts never enter Events; an admitted perf artifact's rows pass an
	// identity scrub (perf_bundle_admission.go) a raw scan cannot reproduce.
	var eligible []TraceArtifactSource
	for _, source := range idx.TraceArtifacts {
		if !source.CausalCompatible {
			continue
		}
		if strings.EqualFold(source.Kind, "perftrace") {
			return nil, processIdentityDegradePerfArtifact
		}
		eligible = append(eligible, source)
	}
	if len(eligible) == 0 {
		return nil, processIdentityDegradeNoArtifact
	}
	if len(eligible) == 1 {
		c, err := sideScanArtifactProcessIdentity(eligible[0].SourcePath, eligible[0].sourceIdentity)
		if err != nil {
			return nil, processIdentityDegradeScanFailed
		}
		if c.overflow {
			return nil, processIdentityDegradeOverflow
		}
		return c, ""
	}
	merged := newProcessIdentityCensus()
	for _, source := range eligible {
		c, err := sideScanArtifactProcessIdentity(source.SourcePath, source.sourceIdentity)
		if err != nil {
			return nil, processIdentityDegradeScanFailed
		}
		merged.merge(c)
		if merged.overflow {
			return nil, processIdentityDegradeOverflow
		}
	}
	return merged, ""
}

// ---------------------------------------------------------------------------
// Per-artifact-generation cache (same contract family as freq_side_scan.go:
// one scan per generation, singleflight, LRU, post-open failures cached).

type processIdentityFlight struct {
	done   chan struct{}
	census *processIdentityCensus
	err    error
}

type processIdentityGenerationError struct{ err error }

func (e processIdentityGenerationError) Error() string { return e.err.Error() }
func (e processIdentityGenerationError) Unwrap() error { return e.err }

type processIdentityCensusCache struct {
	mu       sync.Mutex
	items    map[traceAnchorKey]*processIdentityCensus
	order    []traceAnchorKey
	entries  int
	inflight map[traceAnchorKey]*processIdentityFlight
	errItems map[traceAnchorKey]error
	errOrder []traceAnchorKey
	hits     int
	scans    int
}

var processIdentityCache = &processIdentityCensusCache{
	items:    map[traceAnchorKey]*processIdentityCensus{},
	inflight: map[traceAnchorKey]*processIdentityFlight{},
	errItems: map[traceAnchorKey]error{},
}

func (c *processIdentityCensusCache) counters() (scans, hits int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.scans, c.hits
}

func (c *processIdentityCensusCache) touchLocked(key traceAnchorKey) {
	for i, k := range c.order {
		if k == key {
			c.order = append(append(c.order[:i], c.order[i+1:]...), key)
			return
		}
	}
}

func (c *processIdentityCensusCache) storeLocked(key traceAnchorKey, census *processIdentityCensus) {
	if _, exists := c.items[key]; exists {
		c.touchLocked(key)
		return
	}
	evictOldest := func() {
		oldest := c.order[0]
		c.order = c.order[1:]
		if old, ok := c.items[oldest]; ok {
			c.entries -= old.entries
			delete(c.items, oldest)
		}
	}
	for len(c.order) > 0 && c.entries+census.entries > processIdentityCensusCacheBudgetEntries {
		evictOldest()
	}
	c.items[key] = census
	c.order = append(c.order, key)
	c.entries += census.entries
	for len(c.order) > processIdentityCensusCacheMaxItems {
		evictOldest()
	}
}

func (c *processIdentityCensusCache) storeErrLocked(key traceAnchorKey, err error) {
	if _, exists := c.errItems[key]; exists {
		return
	}
	c.errItems[key] = err
	c.errOrder = append(c.errOrder, key)
	for len(c.errOrder) > processIdentityCensusCacheMaxItems {
		oldest := c.errOrder[0]
		c.errOrder = c.errOrder[1:]
		delete(c.errItems, oldest)
	}
}

// sideScanArtifactProcessIdentity returns the census of one artifact
// generation: cache hit, singleflight join, or one streaming pass. expected
// is the queried Index's recorded generation; a different physical file
// fails the scan (never mixed-generation facts).
func sideScanArtifactProcessIdentity(path string, expected traceFileIdentity) (*processIdentityCensus, error) {
	if strings.TrimSpace(path) == "" || !expected.Initialized() {
		return nil, fmt.Errorf("process identity census: artifact path/identity unavailable")
	}
	key := traceAnchorKeyForIdentity(path, expected)
	c := processIdentityCache
	c.mu.Lock()
	if census, ok := c.items[key]; ok {
		c.hits++
		c.touchLocked(key)
		c.mu.Unlock()
		return census, nil
	}
	if cachedErr, ok := c.errItems[key]; ok {
		c.hits++
		c.mu.Unlock()
		return nil, cachedErr
	}
	if fl, ok := c.inflight[key]; ok {
		c.hits++
		c.mu.Unlock()
		<-fl.done
		return fl.census, fl.err
	}
	fl := &processIdentityFlight{done: make(chan struct{})}
	c.inflight[key] = fl
	c.scans++
	c.mu.Unlock()
	census, err := streamProcessIdentityCensus(path, expected)
	fl.census, fl.err = census, err
	c.mu.Lock()
	delete(c.inflight, key)
	if err == nil {
		c.storeLocked(key, census)
	} else {
		var generationErr processIdentityGenerationError
		if errors.As(err, &generationErr) {
			c.storeErrLocked(key, err)
		}
	}
	c.mu.Unlock()
	close(fl.done)
	return census, err
}

// streamProcessIdentityCensus is the single streaming pass over one artifact:
// every physical line through the index parser, every parsed event observed,
// identity validated before and after the read.
func streamProcessIdentityCensus(path string, expected traceFileIdentity) (census *processIdentityCensus, err error) {
	// Bounded by the physical file size and run at most once per artifact
	// generation (singleflight + cache above); the query-lane call sites
	// carry no context, so the scan binds to the background one (the
	// freq_side_scan.go precedent).
	f, openedIdentity, err := openTraceSourceRegularContext(context.Background(), path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil && err == nil {
			census, err = nil, fmt.Errorf("close process identity census source %s: %w", path, closeErr)
		}
	}()
	if !expected.SameVersion(openedIdentity) {
		return nil, processIdentityGenerationError{fmt.Errorf("process identity census: artifact generation differs from the queried index")}
	}
	frozen, err := frozenTraceSectionAtCurrentOffset(f, openedIdentity)
	if err != nil {
		return nil, processIdentityGenerationError{err}
	}
	r := bufio.NewReaderSize(frozen, 256*1024)
	intern := newNonRetainingStringInterner()
	scratch := &Index{}
	census = newProcessIdentityCensus()
	var scan lineScan
	for lineNo := 1; ; lineNo++ {
		line, readErr := readStreamScanPhysicalLine(r, attachment.TracePhysicalLineMaxBytes)
		if len(line) > 0 {
			scan.reset(lineNo, strings.TrimRight(line, "\r\n"))
			if ev, ok := safeParseLineScan(&scan, intern, scratch); ok {
				census.observe(ev)
				if census.overflow {
					break
				}
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return nil, processIdentityGenerationError{readErr}
		}
	}
	if err := validateTraceFileIdentityAfterRead(f, openedIdentity, "process identity census"); err != nil {
		return nil, processIdentityGenerationError{err}
	}
	return census, nil
}
