package pcapinput

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// Two packets confirm the first leg, not a three-packet observation. Replay
// actual capture endings, including the long gap before the verified third
// packet. libpcap selects complete physical records independently of our
// parser; it reads a file, never a live interface. No endpoints are logged.
func TestTCPHandshakeRealCapturePrefixBoundary(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original")
	}
	original, err := StreamTCPHandshakes(t.Context(), path, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := TCPHandshake{40, 41, 208, 4051, 1005528, 1009579}
	if original.SourceSHA256 != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" ||
		original.TimeUnit != "microseconds" || len(original.Members) != 1 || original.Members[0] != want {
		t.Fatal("expected the independently decoded capture and first physical triple")
	}
	dir := t.TempDir()
	var preceding []TCPHandshake
	for _, last := range []uint64{want.SYNACKRecord, want.ThirdACKRecord - 1, want.ThirdACKRecord} {
		count := strconv.FormatUint(last, 10)
		prefix := filepath.Join(dir, count+".pcap")
		if err := exec.CommandContext(t.Context(), "tcpdump", "-r", path, "-c", count, "-w", prefix).Run(); err != nil {
			t.Fatalf("offline prefix %d: %v", last, err)
		}
		r, err := StreamTCPHandshakes(t.Context(), prefix, 64)
		if err != nil {
			t.Fatalf("read prefix %d: %v", last, err)
		}
		if r.Status != "complete" || r.PacketCount != last || r.OmittedTriples != 0 ||
			r.TripleCount != uint64(len(r.Members)) || r.TimeUnit != original.TimeUnit || r.ValidateCurrentSource() != nil {
			t.Fatalf("prefix %d did not deliver its whole roster", last)
		}
		found := 0
		var others []TCPHandshake
		for _, row := range r.Members {
			if row.SYNRecord == want.SYNRecord {
				if row != want {
					t.Fatalf("prefix %d substituted a different completion or time", last)
				}
				found++
			} else {
				others = append(others, row)
			}
		}
		switch last {
		case want.ThirdACKRecord:
			if found != 1 || !slices.Equal(others, preceding) {
				t.Fatal("adding the verified third packet must add exactly its own triple")
			}
		default:
			if found != 0 {
				t.Fatalf("prefix %d granted completion before the third packet", last)
			}
			preceding = others
		}
	}
	if err := original.ValidateCurrentSource(); err != nil {
		t.Fatal("original capture changed during offline replay")
	}
}
