package tracequery

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/attachment"
)

func blockProjectionOptions() BuildOptions {
	return BuildOptions{AllowWindowedParse: true, CollectBlockInFlight: true, TimeStartSet: true, TimeEndSet: true, TimeStart: 1.1, TimeEnd: 1.2}
}

func projectionFixturePath(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "physical.systrace")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestWindowBlockProjectionBoundariesAndAuthority(t *testing.T) {
	const storage = "io-40 (40) [003] .... 1.130000: scsi_dispatch_cmd_start: dev=12,80 op=read bytes=4096\n" +
		"io-40 (40) [003] .... 1.140000: scsi_dispatch_cmd_done: dev=12,80 op=read bytes=4096\n"
	for _, warm := range []bool{false, true} {
		t.Run(fmt.Sprint("cached-full=", warm), func(t *testing.T) {
			// Carry through the complete requested window, plus one interior
			// request not on the same physical key; no window-only matcher
			// can see the first pair.
			body := ioInflightPublicRQ(ioInflightPublicPair{1, 1.3}, ioInflightPublicPair{1.11, 1.16}) + storage
			path := projectionFixturePath(t, body)
			ctx := context.Background()
			if warm {
				if _, err := BuildIndexWithOptions(ctx, path, BuildOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			idx, err := BuildIndexWithOptions(ctx, path, blockProjectionOptions())
			if err != nil || idx == nil || idx.blockInFlightProjection == nil {
				t.Fatalf("missing bounded proof: %v", err)
			}
			if completePhysicalPairingTopology(idx) || idx.blockInFlightProjection.index == idx || len(idx.blockInFlightProjection.index.Events) != 4 {
				t.Fatal("wrong physical endpoint projection")
			}
			res := Run(idx, Query{View: "window_stats", TimeStartSet: true, TimeEndSet: true, TimeStart: 1.1, TimeEnd: 1.2})
			s := res.WindowStats.IOInFlight
			if len(s.Groups) != 1 || len(res.WindowStats.IOLatencies) != 0 || res.RootCauseRank != nil || s.Coverage[1].TopologyComplete {
				t.Fatalf("block census donated authority to another face: %+v", s)
			}
			g := s.Groups[0]
			if g.AcceptedPairCount != 2 || g.IssueCount != 1 || len(g.Members) != 2 || g.Values == nil ||
				g.Values.PeakRequests != 2 || math.Abs(g.Values.MeanRequests-1.5) > 1e-6 || math.Abs(g.Values.BusyMs-100) > 1e-6 || math.Abs(g.Values.RequestMs-150) > 1e-6 {
				t.Fatalf("lost physical member, clipping or half-open starts: %+v", g)
			}
			if cost := traceIndexCacheCost(idx); cost < idx.blockInFlightProjection.retainedBytes || idx.blockInFlightProjection.retainedBytes < int64(4)*eventSizeBytes {
				t.Fatal("projection event/text memory was not charged")
			}
		})
	}
}

func TestWindowBlockProjectionRawBarrierAndReplayBudget(t *testing.T) {
	ctx := context.Background()
	q := Query{View: "window_stats", TimeStartSet: true, TimeEndSet: true, TimeStart: 1.1, TimeEnd: 1.2}
	body := ioInflightPublicRQ(ioInflightPublicPair{1, 1.3}, ioInflightPublicPair{1.12, 1.15})
	// Unparseable emitter outside the time window still taints its physical
	// key, not the clean neighboring key. A remap is not a BIO queue.
	bad := "io-x (40) [003] .... 1.400000: block_rq_issue: 8,0 R 4096 () 0 + 8 [io]\n"
	path := projectionFixturePath(t, body+bad)
	idx, err := BuildIndexWithOptions(ctx, path, blockProjectionOptions())
	if err != nil {
		t.Fatal(err)
	}
	s := Run(idx, q).WindowStats.IOInFlight
	if len(s.Groups) != 1 || s.Groups[0].AcceptedPairCount != 1 || len(s.Groups[0].Members) != 1 || s.Coverage[0].Status != IOInFlightCoveragePartial {
		t.Fatalf("rejected physical endpoint did not quarantine its lane: %+v", s)
	}
	// A cropped window stays usable when a full replay exceeds its own
	// endpoint budget. No prefix may mint a partial number or zero.
	path = projectionFixturePath(t, body+strings.Repeat("io-40 (40) [003] .... 1.400000: block_rq_issue: 8,0 R 4096 () 80 + 8 [io]\n", blockProjectionMaxRows))
	idx, err = BuildIndexWithOptions(ctx, path, blockProjectionOptions())
	if err != nil || idx == nil || idx.blockInFlightProjection != nil {
		t.Fatalf("optional projection budget denied window or published prefix: %v", err)
	}
	s = Run(idx, q).WindowStats.IOInFlight
	if s.Coverage[0].Status != IOInFlightCoverageUnavailable || len(s.Groups) != 0 {
		t.Fatalf("budget exhaustion became measurement: %+v", s)
	}
}

func TestWindowBlockProjectionOptionalBoundsButNotStaleGeneration(t *testing.T) {
	opts := blockProjectionOptions()
	if opts.collectWindowBlockTopology(blockProjectionSourceBytes + 1) {
		t.Fatal("unbounded physical scan")
	}
	// Simulate a successful cropped view whose optional replay encounters
	// an overlong physical line outside that crop. Only the probe declines:
	// the selected window is not lost, and the prefix is not a receipt.
	path := projectionFixturePath(t, ioInflightPublicRQ(ioInflightPublicPair{1, 1.3})+strings.Repeat("x", attachment.TracePhysicalLineMaxBytes+1))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	gen := traceFileIdentityFromInfo(info)
	idx := &Index{Path: path, Size: info.Size(), Windowed: true, TraceArtifacts: []TraceArtifactSource{singleTraceArtifactSourceWithIdentity(path, gen, 1, 1)}}
	selected := &traceIndexSelection{indexIdentity: gen}
	if err := attachWindowBlockProjection(context.Background(), selected, idx, opts); err != nil || idx.blockInFlightProjection != nil || len(idx.Caveats) == 0 {
		t.Fatalf("failed optional probe damaged the base answer or certified a prefix: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := attachWindowBlockProjection(ctx, selected, idx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation cannot be an optional degrade: %v", err)
	}
	if err := os.WriteFile(path, []byte(ioInflightPublicRQ(ioInflightPublicPair{1, 1.3})), 0600); err != nil {
		t.Fatal(err)
	}
	if err := attachWindowBlockProjection(context.Background(), selected, idx, opts); err == nil || idx.blockInFlightProjection != nil {
		t.Fatalf("changed selected source is not a partial success: %v", err)
	}
}
