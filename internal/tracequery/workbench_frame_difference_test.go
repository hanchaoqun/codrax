package tracequery

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWorkbenchPairedEvidenceKeepsFileAndWaitIdentities(t *testing.T) {
	raw, err := os.ReadFile("testdata/storage_sync.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(raw), "java.nio.channels.FileChannel.force",
		"monitor contention with owner worker (200) at void java.lang.Object.wait()(Holder.java:100) waiters=1 blocking from void java.lang.Object.wait()(Caller.java:9)")
	text = strings.Replace(text, "     worker-200 (200) [001] .... 5.009000:",
		"     worker-200 (200) [001] .... 5.008000: sched_blocked_reason: pid=100 iowait=0 caller=wait_page+0x4/0x20\n     worker-200 (200) [001] .... 5.009000:", 1)
	for _, tc := range []struct {
		name, body string
		wantIO     bool
	}{
		{"qualified inode", text, true},
		{"no paired issuer evidence", strings.ReplaceAll(text, "f2fs_sync_file_exit:", "f2fs_other_exit:"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pair.ftrace")
			if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			idx, err := BuildIndex(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			side := &types.WorkbenchFrameSide{Path: path, Platform: "android", Frame: &types.TraceFrameAnchor{TID: 100},
				Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 5_000_000_000, EndNS: 5_018_000_000}}}
			got := MeasureWorkbenchPairedEvidence(t.Context(), idx, side, 0)
			if got == nil {
				t.Fatal("paired measurement unavailable")
			}
			for _, want := range []struct {
				mechanism, identity string
				ns                  int64
			}{
				{"lock_contention", "Caller.java:9", 2e6}, {"d_wait", "wait_page", 2e6},
			} {
				n := slices.IndexFunc(got.Contributions, func(r types.WorkbenchFramePairedContribution) bool {
					return r.Mechanism == want.mechanism && r.Identity == want.identity && r.AmountNS == want.ns && len(r.Lines) > 0
				})
				if n < 0 {
					t.Errorf("missing %+v in %+v", want, got.Contributions)
				}
			}
			n := slices.IndexFunc(got.Contributions, func(r types.WorkbenchFramePairedContribution) bool {
				return r.Mechanism == "io_blocking" && r.Identity == "dev 8:0 ino 0x9" && r.AmountNS == 3e6 && len(r.Lines) >= 2
			})
			if (n >= 0) != tc.wantIO {
				t.Errorf("I/O witness got %+v want=%v", got.Contributions, tc.wantIO)
			}
		})
	}
}

func TestWorkbenchPairedSupplyRequiresKnownDeadlineCrossing(t *testing.T) {
	raw, err := os.ReadFile("testdata/storage_sync.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	trace := strings.Replace(string(raw), "     writer-100 (100) [001] .... 5.001000:",
		"     writer-100 (100) [000] .... 5.000000: cpu_frequency: state=2000000 cpu_id=0\n"+
			"     writer-100 (100) [001] .... 5.000100: cpu_frequency: state=500000 cpu_id=1\n"+
			"     writer-100 (100) [001] .... 5.001000:", 1)
	path := filepath.Join(t.TempDir(), "supply.ftrace")
	if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	side := &types.WorkbenchFrameSide{Path: path, Platform: "android", Frame: &types.TraceFrameAnchor{TID: 100},
		Window: &types.WorkbenchFrameWindow{WorkbenchFrameRange: types.WorkbenchFrameRange{StartNS: 5_000_000_000, EndNS: 5_018_000_000}}}
	for _, tc := range []struct {
		deadline int64
		want     bool
	}{{17e6, true}, {0, false}, {10e6, false}, {20e6, false}} {
		got := MeasureWorkbenchPairedEvidence(t.Context(), idx, side, tc.deadline)
		if got == nil {
			t.Fatal("missing scheduler evidence")
		}
		matched := slices.ContainsFunc(got.Contributions, func(r types.WorkbenchFramePairedContribution) bool {
			return r.Mechanism == "cpu_supply" && r.AmountNS > 0 && r.AmountNS < got.States["running"]
		})
		if matched != tc.want {
			t.Errorf("deadline %d, estimated crossing=%v, want %v (%+v)", tc.deadline, matched, tc.want, got.Contributions)
		}
	}
}
