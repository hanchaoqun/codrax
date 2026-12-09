package tracequery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

// launch_instances_exec.go — HMC-04.3 slice 5: execution of the
// launch_instances view. The whole-capture launch build is memoized per
// physical source generation (the trace cache's source key), the protocol
// table version and the parse flavor hint: built once and projected for
// every window, never rebuilt per window. Both public entries (Run over an
// index and the streamed tool lane) read the same memo.

type launchLedgerKey struct {
	anchor  traceAnchorKey
	version string
	flavor  TraceFlavor
}

type launchLedgerFlight struct {
	done   chan struct{}
	ledger *launchLedger
	err    error
	// leaderEnded: the building call's own context had ended when its build
	// returned, so a failure may be that call's cancellation, not the
	// source's; a waiter whose context is live builds again.
	leaderEnded bool
}

// finish records the building call's result and whether that call's own
// context had ended by then.
func (fl *launchLedgerFlight) finish(ctx context.Context, l *launchLedger, err error) {
	fl.ledger, fl.err, fl.leaderEnded = l, err, ctx.Err() != nil
}

const launchLedgerCacheMaxItems = 8

type launchLedgerCache struct {
	mu       sync.Mutex
	items    map[launchLedgerKey]*launchLedger
	order    []launchLedgerKey
	inflight map[launchLedgerKey]*launchLedgerFlight
	scans    int
	hits     int
}

var launchLedgerMemo = &launchLedgerCache{items: map[launchLedgerKey]*launchLedger{}, inflight: map[launchLedgerKey]*launchLedgerFlight{}}

func (c *launchLedgerCache) counters() (scans, hits int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.scans, c.hits
}

// launchLedgerFor returns the memoized build of one source generation, or
// builds it once (concurrent callers of one key share one build).
func launchLedgerFor(ctx context.Context, path string, expected traceFileIdentity, flavor TraceFlavor) (*launchLedger, error) {
	if strings.TrimSpace(path) == "" || !expected.Initialized() {
		return nil, fmt.Errorf("launch_instances: source path/identity unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	key := launchLedgerKey{anchor: traceAnchorKeyForIdentity(path, expected), version: launchTokenTableVersion, flavor: flavor}
	c := launchLedgerMemo
	for {
		c.mu.Lock()
		if l, ok := c.items[key]; ok {
			c.hits++
			for i, k := range c.order {
				if k == key {
					c.order = append(append(c.order[:i:i], c.order[i+1:]...), key)
					break
				}
			}
			c.mu.Unlock()
			return l, nil
		}
		fl, ok := c.inflight[key]
		if !ok {
			break
		}
		c.hits++
		c.mu.Unlock()
		select {
		case <-fl.done:
			if fl.err != nil && fl.leaderEnded && ctx.Err() == nil {
				// The leader's own cancellation is not this call's answer.
				continue
			}
			return fl.ledger, fl.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	fl := &launchLedgerFlight{done: make(chan struct{})}
	c.inflight[key] = fl
	c.scans++
	c.mu.Unlock()
	return c.lead(ctx, key, fl, path, expected, flavor)
}

// lead builds the ledger of a flight this call registered, ends the flight
// with this call's result and context, and keeps a built ledger.
func (c *launchLedgerCache) lead(ctx context.Context, key launchLedgerKey, fl *launchLedgerFlight, path string, expected traceFileIdentity, flavor TraceFlavor) (*launchLedger, error) {
	l, err := buildLaunchLedgerHeld(ctx, path, expected, flavor)
	fl.finish(ctx, l, err)
	c.mu.Lock()
	delete(c.inflight, key)
	if err == nil {
		c.items[key] = l
		c.order = append(c.order, key)
		for len(c.order) > launchLedgerCacheMaxItems {
			delete(c.items, c.order[0])
			c.order = c.order[1:]
		}
	}
	c.mu.Unlock()
	close(fl.done)
	return l, err
}

// buildLaunchLedgerHeld is buildLaunchLedger over one held physical
// generation: no sibling discovery, identity checked before and after the
// read (the parser loop and the builder are the same).
func buildLaunchLedgerHeld(ctx context.Context, path string, expected traceFileIdentity, flavor TraceFlavor) (*launchLedger, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	f, opened, err := openTraceSourceRegularContext(ctx, path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if !expected.SameVersion(opened) {
		return nil, fmt.Errorf("launch_instances: source generation differs from the queried source")
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	b := newLaunchLedgerBuilder()
	idx, err := streamScanReader(ctx, path, info, io.NewSectionReader(f, 0, opened.Size()), flavor, func(ev Event) bool {
		b.observe(ev)
		return true
	}, nil, false, 0, false)
	if err != nil {
		return nil, traceReadErrorAfterIdentity(f, opened, "launch_instances physical read", err)
	}
	if err := validateTraceFileIdentityAfterRead(f, opened, "launch_instances"); err != nil {
		return nil, err
	}
	l := b.finish()
	l.scan = launchScanCensus{lines: idx.LineCount, scanned: idx.ScannedLineCount, events: idx.ParsedKnown, unparsed: idx.UnparsedLines, panics: idx.ParseLinePanics, regressions: idx.ClockRegressions}
	return l, nil
}

// launchInstancesWindow is the projection window: the query's normalized
// time bounds, or the bounds of every captured row's timestamp where the
// caller set none (rows need not be in time order).
func launchInstancesWindowFor(q Query, l *launchLedger) launchWindow {
	w := launchWindow{Start: q.TimeStart, End: q.TimeEnd}
	if !q.TimeStartSet && (q.timeStartBackfilled || q.TimeStart == 0) && l != nil {
		w.Start = l.tsMin
	}
	if !q.TimeEndSet && (q.timeEndBackfilled || q.TimeEnd == 0) && l != nil {
		w.End = l.tsMax
	}
	return w
}

// launchInstancesFace keys the launch face from the inputs the projection
// reads: the source generation, the protocol table version, the flavor
// hint, the pid, the effective window, the published source path and the
// resolved process scope (whose census depends on the queried index). Every
// other query field is unread (TestLaunchInstancesReadsOnlyItsFaceInputs).
func launchInstancesFace(anchor traceAnchorKey, flavor TraceFlavor, pid int, w launchWindow, sourcePath string, scope launchInstancesScope) string {
	return windowFaceDigest("launch_instances", anchor.path, anchor.size, anchor.modUnix, anchor.identity, anchor.version, launchTokenTableVersion, flavor, pid, w,
		sourcePath, scope.all, scope.host, scope.identity)
}

// launchInstancesScopeFor resolves the pid through the process-scope
// identity of the queried index only (NS-COLL-1); no second identity rule.
func launchInstancesScopeFor(idx *Index, pid int) launchInstancesScope {
	if pid <= 0 {
		return launchInstancesScope{all: true}
	}
	return launchInstancesScopeOf(resolveProcessScopeIdentity(idx, pid), pid)
}

// launchInstancesScopeOf is the one rule from a resolved identity to the
// listed host: a host pid (also when only the loaded slice was checked)
// lists itself, a container pid of exactly one host lists that host, and an
// ambiguous container pid lists no process (host 0).
func launchInstancesScopeOf(id processScopeIdentity, pid int) launchInstancesScope {
	scope := launchInstancesScope{identity: id}
	switch {
	case id.SliceOnly, id.Basis == processScopeBasisHostTGID:
		scope.host = pid
	case id.Basis == processScopeBasisNamespacePID:
		scope.host = id.HostTGID
	}
	return scope
}

// launchInstancesSource selects the one physical trace source of an index:
// the causally compatible, non-sampling artifact. Several such artifacts
// are not joined.
func launchInstancesSource(idx *Index) (TraceArtifactSource, string) {
	var eligible []TraceArtifactSource
	for _, s := range idx.TraceArtifacts {
		if !s.CausalCompatible || strings.EqualFold(s.Kind, "perftrace") {
			continue
		}
		eligible = append(eligible, s)
	}
	switch {
	case len(eligible) == 1 && eligible[0].sourceIdentity.Initialized():
		return eligible[0], ""
	case len(eligible) > 1:
		return TraceArtifactSource{}, fmt.Sprintf("launch_instances_multi_artifact=true; artifacts=%d; launch instances are built per physical capture and artifacts are not joined; query one capture's own path", len(eligible))
	default:
		return TraceArtifactSource{}, "launch_instances_source_unavailable=true; no single identified trace source was found for this query"
	}
}

// buildLaunchInstances is the Run (indexed) entry of the view.
func buildLaunchInstances(idx *Index, q Query) (*LaunchInstancesResult, string) {
	ctx := context.Background()
	if q.runCancel != nil && q.runCancel.ctx != nil {
		ctx = q.runCancel.ctx
	}
	source, reason := launchInstancesSource(idx)
	if reason != "" {
		p := launchInstancesUnavailable(idx.Path, launchInstancesWindowFor(q, nil), q.PID, reason)
		return &p, ""
	}
	l, err := launchLedgerFor(ctx, source.SourcePath, source.sourceIdentity, q.TraceFlavorHint)
	if err != nil {
		p := launchInstancesUnavailable(idx.Path, launchInstancesWindowFor(q, nil), q.PID, "launch_instances_build_failed=true; the capture could not be read completely")
		return &p, ""
	}
	w := launchInstancesWindowFor(q, l)
	scope := launchInstancesScopeFor(idx, q.PID)
	p := projectLaunchInstances(l, idx.Path, w, q.PID, scope)
	return &p, launchInstancesFace(traceAnchorKeyForIdentity(source.SourcePath, source.sourceIdentity), q.TraceFlavorHint, q.PID, w, idx.Path, scope)
}

// launchStreamBeforeValidateHook runs (tests only) after the projection and
// before the source universe is validated.
var launchStreamBeforeValidateHook func()

// StreamLaunchInstances is the streamed entry of the view (single physical
// source, no event index).
func StreamLaunchInstances(ctx context.Context, path string, q Query) (Result, error) {
	if CanonicalViewName(q.View) != ViewLaunchInstances {
		return Result{}, fmt.Errorf("launch instance stream requires view=%s", ViewLaunchInstances)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	selection, err := resolveTraceIndexSelection(ctx, path)
	if err != nil {
		return Result{}, err
	}
	defer selection.close()
	physical, source, err := resourceStackStreamSource(selection)
	if err != nil {
		return Result{}, fmt.Errorf("launch_instances source selection: %w", err)
	}
	l, err := launchLedgerFor(ctx, physical, source.sourceIdentity, q.TraceFlavorHint)
	if err != nil {
		return Result{}, err
	}
	// A shell index for window normalization and the process identity: its
	// census reads the same physical generation (whole artifact).
	idx := &Index{Path: selection.indexPath, Size: selection.universe.totalBytes, Windowed: true, FirstTs: l.tsMin, LastTs: l.tsMax,
		TraceArtifacts: []TraceArtifactSource{source}}
	idx.timestampBoundsSeen = l.CaptureFirst.Line > 0
	idx.Caveats = append(idx.Caveats, selection.caveats...)
	if selection.bundleSet {
		idx.Caveats = append(idx.Caveats, traceBundleCaveats(selection.bundle)...)
	}
	q = normalizeQuery(idx, q).WithRunContext(ctx)
	w := launchInstancesWindowFor(q, l)
	scope := launchInstancesScopeFor(idx, q.PID)
	p := projectLaunchInstances(l, idx.Path, w, q.PID, scope)
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if launchStreamBeforeValidateHook != nil {
		launchStreamBeforeValidateHook()
	}
	if err := errors.Join(selection.validate(ctx)); err != nil {
		return Result{}, err
	}
	if err := selection.close(); err != nil {
		return Result{}, err
	}
	source.LocalLineCount, source.EventCount = l.scan.lines, l.scan.events
	res := Result{View: ViewLaunchInstances, SourcePath: idx.Path, TimeUnit: "seconds", TimeStart: w.Start, TimeEnd: w.End, TargetScope: q.TargetScope,
		LineCount: l.scan.lines, ScannedLineCount: l.scan.scanned, EventCount: l.scan.events, UnparsedLineCount: l.scan.unparsed,
		ParseLinePanics: l.scan.panics, ClockRegressions: l.scan.regressions,
		TraceArtifacts: []TraceArtifactSource{source}, LaunchInstances: &p, Caveats: append(idx.Caveats, p.Caveats...)}
	res.windowFaces.Launch = launchInstancesFace(traceAnchorKeyForIdentity(physical, source.sourceIdentity), q.TraceFlavorHint, q.PID, w, idx.Path, scope)
	return res, nil
}
