package tracequery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"unsafe"

	"github.com/hanchaoqun/codrax/internal/attachment"
)

// Independent limits on work and retention. Do not raise the full event-index
// or pairing-replay budgets just because the caller supplied a narrow window.
const (
	blockProjectionSourceBytes = 64 << 20
	blockProjectionMaxRows     = 8192
	blockProjectionMaxBytes    = 8 << 20
)

type blockInFlightProjection struct {
	index         *Index
	retainedBytes int64
}

func (opts BuildOptions) collectWindowBlockTopology(size int64) bool {
	return opts.CollectBlockInFlight && opts.windowed() && !opts.relationScoped() &&
		opts.TimeStartSet && opts.TimeEndSet && opts.TimeEnd > opts.TimeStart &&
		opts.LineStart == 0 && opts.LineEnd == 0 && size > 0 && size <= blockProjectionSourceBytes
}

// An optional projection must not deny other window facts when its own scan
// budget is exhausted. Cancellation and source generation changes still
// invalidate the entire request. Cold and warm-derived windows both take
// this bounded path: no derived window retains a pointer to its full parent.
func attachWindowBlockProjection(ctx context.Context, selection *traceIndexSelection, idx *Index, opts BuildOptions) (err error) {
	if idx == nil || !opts.collectWindowBlockTopology(idx.Size) || selection.bundleSet || len(selection.artifactSpecs) > 0 {
		return nil
	}
	// A bundle requires a separate permission check for every source/clock.
	// Do not import raw block endpoints from a perf companion.
	if len(idx.TraceArtifacts) != 1 || idx.TraceArtifacts[0].Kind == "perftrace" {
		return nil
	}
	f, generation, err := openTraceSourceRegularContext(ctx, idx.Path)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		idx.Caveats = append(idx.Caveats, "block_inflight_projection_unavailable=source_open; no complete endpoint census")
		return nil // the normal outer selection still revalidates the path
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			idx.blockInFlightProjection = nil
			if err != nil {
				err = errors.Join(err, closeErr)
			} else {
				idx.Caveats = append(idx.Caveats, "block_inflight_projection_unavailable=probe_close; no complete endpoint census")
			}
		}
	}()
	if !selection.indexIdentity.SameVersion(generation) {
		return fmt.Errorf("block endpoint census source changed before replay")
	}
	projected, scanErr := scanBlockInFlightProjection(ctx, f, generation, idx.Path)
	if err := validateTraceFileIdentityAfterRead(f, generation, "block endpoint census"); err != nil {
		return errors.Join(err, scanErr)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if scanErr != nil || projected == nil {
		idx.Caveats = append(idx.Caveats, "block_inflight_projection_unavailable=bounded_replay_incomplete; no complete endpoint census")
		return nil
	}
	idx.blockInFlightProjection = projected
	return nil
}

// The window parser may have sought into the file or stopped at its tail.
// Replay from physical byte zero on the *same source generation*. Only exact block
// endpoints enter the private census; rejected physical rows share the
// native matcher’s lane/source quarantine rather than disappearing.
func scanBlockInFlightProjection(ctx context.Context, f *os.File, generation traceFileIdentity, path string) (*blockInFlightProjection, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	projected := &Index{Path: path, Size: generation.Size(), ModTime: info.ModTime()}
	retainedBytes := int64(unsafe.Sizeof(Index{})+unsafe.Sizeof(blockInFlightProjection{})+unsafe.Sizeof(TraceArtifactSource{})) + int64(len(path))
	var rawBytes, rows, lastChargedLine int
	denied := false
	charge := func(line int, bytes int64) bool {
		if lastChargedLine != line {
			rows++
			lastChargedLine = line
		}
		retainedBytes += bytes
		denied = rows > blockProjectionMaxRows || retainedBytes > blockProjectionMaxBytes
		return !denied
	}
	observe := func(row HeldLineObservation) {
		if row.ParsePanicked {
			denied = true
		}
		if denied {
			return
		}
		rawBytes = len(row.Text)
		if row.Parsed && durationExactEndpointFamily(row.EventName) != durationOrderBlockIO {
			return
		}
		// Parsed rows can still have a rejected outer header scalar, and
		// non-Events can still be an exact, malformed endpoint.
		var scan lineScan
		scan.reset(row.Line, row.Text)
		failure := durationEndpointRawValidationFailureScan(&scan)
		if failure == nil && !row.Parsed {
			failure = durationEndpointRejectedRowFailureScan(&scan)
		}
		if failure != nil && failure.Family == durationOrderBlockIO {
			// Names/fields retained by a quarantine witness can themselves
			// reference the physical line, even when no Event was admitted.
			if !charge(row.Line, int64(2*rawBytes)+eventSizeBytes) {
				return
			}
			failure.SourcePath = path
			appendDurationOrderFailure(projected, *failure)
		}
	}
	meta, err := streamScanReader(ctx, path, info, io.NewSectionReader(f, 0, generation.Size()), TraceFlavorAuto, func(ev Event) bool {
		if denied {
			return false
		}
		if _, _, endpoint := blockLatencyEndpoint(ev); !endpoint {
			return true
		}
		// Reserve slice growth as well as the Event body, typed side tables
		// and the string backing a parser slice can keep alive.
		if !charge(ev.Line, 2*eventSizeBytes+eventSideTableBytes(&ev)+2*int64(rawBytes)) {
			return false
		}
		projected.Events = append(projected.Events, ev)
		return true
	}, observe, false, attachment.TracePhysicalLineMaxBytes, false)
	if err != nil || denied {
		return nil, err
	}
	projected.LineCount = meta.LineCount
	projected.FirstTs, projected.LastTs = meta.FirstTs, meta.LastTs
	projected.TraceArtifacts = []TraceArtifactSource{singleTraceArtifactSourceWithIdentity(path, generation, meta.LineCount, len(projected.Events))}
	return &blockInFlightProjection{projected, retainedBytes}, nil
}
