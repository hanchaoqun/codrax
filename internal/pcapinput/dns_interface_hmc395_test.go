package pcapinput

import (
	"encoding/binary"
	"testing"
)

func TestDNSZeroInterfaceCannotProvePair(t *testing.T) {
	zero := func(reply bool) []byte {
		f := dnsTestFrame(reply, 4)
		binary.BigEndian.PutUint32(f[4:8], 0)
		return f
	}
	q, r := dnsTestFrame(false, 4), dnsTestFrame(true, 4)
	for _, tc := range []struct {
		name                               string
		frames                             [][]byte
		excluded, pairs, unmatched, orphan uint64
	}{
		{"both", [][]byte{zero(false), zero(true)}, 2, 0, 0, 0},
		{"question", [][]byte{zero(false), r}, 1, 0, 0, 1},
		{"response", [][]byte{q, zero(true)}, 1, 0, 1, 0},
		{"interleaved", [][]byte{zero(false), q, zero(true), r}, 2, 1, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := putCapture(t, captureBytes(binary.LittleEndian, false, 276, 65535, tc.frames...))
			d, err := StreamDNS(t.Context(), path, 1, nil)
			if err != nil || d.CaptureRecords != uint64(len(tc.frames)) || d.UnsupportedDNSRecords != tc.excluded ||
				d.UniquePairs != tc.pairs || d.UnansweredRequestCount != tc.unmatched || d.OrphanResponses != tc.orphan ||
				d.RequestRecords != tc.pairs+tc.unmatched || d.ResponseRecords != tc.pairs+tc.orphan ||
				(len(d.Percentiles) == 0) != (tc.pairs == 0) {
				t.Fatalf("interface scope mismatch: %+v, %v", d, err)
			}
			for _, p := range d.Percentiles {
				if p.RequestRecord != 2 || p.ResponseRecord != 4 {
					t.Fatalf("wrong physical pair: %+v", p)
				}
			}
		})
	}
}
