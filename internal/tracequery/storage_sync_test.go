package tracequery

import (
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestStorageSyncMeasuresCallerWaitOnly(t *testing.T) {
	data, err := os.ReadFile("testdata/storage_sync.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	trace := string(data)
	without := func(text, term string) string {
		var kept strings.Builder
		for _, line := range strings.SplitAfter(text, "\n") {
			if !strings.Contains(line, term) {
				kept.WriteString(line)
			}
		}
		return kept.String()
	}
	markerOnly := without(trace, "f2fs_sync_file_")
	pairOnly := without(trace, "tracing_mark_write:")
	ext4Pair := strings.NewReplacer(
		"f2fs_sync_file_enter: dev=8:0 ino=0x9 pino=0x1 i_mode=0x81a4 i_size=4096 i_nlink=1 i_blocks=8 i_advise=0x0", "ext4_sync_file_enter: dev 8,0 ino 9 parent 1 datasync 1",
		"f2fs_sync_file_exit: dev=8:0 ino=0x9 cp_reason=0 datasync=1 ret=0", "ext4_sync_file_exit: dev 8,0 ino 9 ret 0",
	).Replace(pairOnly)
	ordinaryWritePair := strings.NewReplacer(
		"ext4_sync_file_enter: dev 8,0 ino 9 parent 1 datasync 1", "ext4_da_write_begin: dev 8,0 ino 9 pos 0 len 4096 flags 0",
		"ext4_sync_file_exit: dev 8,0 ino 9 ret 0", "ext4_da_write_end: dev 8,0 ino 9 pos 0 len 4096 copied 4096",
	).Replace(ext4Pair)
	const worker = "     worker-200 (200) [001] .... "
	foreignPair := without(pairOnly, "f2fs_sync_file_")
	foreignPair = strings.Replace(foreignPair, worker+"5.005000: sched_wakeup", worker+"5.004000: f2fs_sync_file_enter: "+f2fsSyncEnterBody+"\n"+worker+"5.005000: sched_wakeup", 1)
	foreignPair = strings.Replace(foreignPair, worker+"5.015000: sched_wakeup", worker+"5.014500: f2fs_sync_file_exit: "+f2fsSyncExitBody+"\n"+worker+"5.015000: sched_wakeup", 1)
	for _, tc := range []struct {
		name, input, operations string
		start, end              float64
		sleep, d, io            float64
		calls                   int
	}{
		{"markers and paired F2FS overlap without double-counting", trace, "FileChannel.force, f2fs_sync_file, fsync", 5, 5.020, 2, 2, 3, 3},
		{"closed userspace markers without storage events", markerOnly, "FileChannel.force, fsync", 5, 5.020, 2, 2, 3, 2},
		{"closed F2FS endpoints without userspace marker", pairOnly, "f2fs_sync_file", 5, 5.020, 2, 2, 3, 1},
		{"closed ext4 endpoints without userspace marker", ext4Pair, "ext4_sync_file", 5, 5.020, 2, 2, 3, 1},
		{"guest marker uses physical scheduler TID", strings.NewReplacer("B|100|libc::fsync", "B|3420|H:libc::fdatasync", "B|100|java", "B|3420|java").Replace(markerOnly), "FileChannel.force, fdatasync", 5, 5.020, 2, 2, 3, 2},
		{"query clipping retains only observed wait", trace, "FileChannel.force, f2fs_sync_file, fsync", 5.003, 5.004, 1, 0, 0, 3},
		{"below one millisecond", trace, "", 5.003, 5.003999, 0, 0, 0, 0},
		{"closed call with only Running", trace, "", 5.001, 5.003, 0, 0, 0, 0},
		{"closed call with only Runnable", trace, "", 5.005, 5.006, 0, 0, 0, 0},
		{"ordinary read and write markers", strings.NewReplacer("libc::fsync", "read", "FileChannel.force", "FileChannel.write").Replace(markerOnly), "", 5, 5.020, 0, 0, 0, 0},
		{"ordinary paired write alongside target waits", ordinaryWritePair, "", 5, 5.020, 0, 0, 0, 0},
		{"wrappers merely naming fsync or force", strings.NewReplacer("libc::fsync", "log fsync", "FileChannel.force", "FileChannel.forceRead").Replace(markerOnly), "", 5, 5.020, 0, 0, 0, 0},
		{"unclosed markers", without(markerOnly, "tracing_mark_write: E"), "", 5, 5.020, 0, 0, 0, 0},
		{"unpaired F2FS entry", without(pairOnly, "f2fs_sync_file_exit:"), "", 5, 5.020, 0, 0, 0, 0},
		{"other thread's F2FS pair overlaps waits", foreignPair, "", 5, 5.020, 0, 0, 0, 0},
		{"no scheduler state evidence", without(trace, "sched_"), "", 5, 5.020, 0, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := buildTraceIndex(t, "storage-sync.ftrace", tc.input)
			q := normalizeQuery(idx, Query{View: "root_cause_rank", PID: 100, TimeStart: tc.start, TimeEnd: tc.end, TimeStartSet: true, TimeEndSet: true})
			stats := ComputeWindowStats(idx, q)
			if tc.input == ordinaryWritePair || tc.input == foreignPair {
				var paired bool
				if stats.IOInFlight != nil {
					for _, group := range stats.IOInFlight.Groups {
						paired = paired || len(group.Members) > 0
					}
				}
				if !paired {
					t.Fatalf("negative fixture must retain real paired storage evidence: %+v", stats.StorageLatencyByLayer)
				}
			}
			target := ThreadRef{PID: 100, TGID: 100, Comm: "writer"}
			item, ok := measureStorageSync(idx, q, target, stats, newChainQueryCache(idx, q.runCancel))
			if tc.calls == 0 {
				if ok {
					t.Fatalf("unexpected storage sync: %+v", item)
				}
				return
			}
			if !ok || item.Type != types.TraceStorageSync || item.Thread.PID != 100 || item.SpanName != tc.operations ||
				item.OnChainBasis != RootCauseOnChainBasisSelfWallClockInterval || len(item.MemberLineRanges) != tc.calls ||
				item.SleepMs != tc.sleep || item.DStateMs != tc.d || item.IOWaitMs != tc.io ||
				RootCauseRankItemEffectiveImpactMs(item) != tc.sleep+tc.d+tc.io {
				t.Fatalf("incorrect storage sync wait or evidence: ok=%v item=%+v", ok, item)
			}
		})
	}
}

func TestStorageSyncRanksIndependently(t *testing.T) {
	trace, err := os.ReadFile("testdata/storage_sync.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	idx := buildTraceIndex(t, "storage-sync-rank.ftrace", string(trace))
	rank := BuildRootCauseRank(idx, Query{PID: 100, TimeStart: 5, TimeEnd: 5.020, TimeStartSet: true, TimeEndSet: true, Limit: 12})
	var matches []RootCauseRankItem
	for _, item := range rank.Items {
		if item.Type == types.TraceStorageSync {
			matches = append(matches, item)
		}
	}
	if len(matches) != 1 || matches[0].Rank <= 0 || matches[0].ChainRelevance != "on_chain" ||
		RootCauseRankItemEffectiveImpactMs(matches[0]) != 7 {
		t.Fatalf("expected one independently ranked 7 ms storage sync cause, got %+v", matches)
	}
}
