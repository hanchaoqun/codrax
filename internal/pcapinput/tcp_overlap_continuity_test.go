package pcapinput

import (
	"slices"
	"testing"
)

func TestTCPOverlapsLateOpeningResponse(t *testing.T) {
	a := hsPacket{iface: 7, flags: 2, seq: 100}
	b := hsPacket{iface: 7, flags: 0x12, reverse: true, seq: 500, ack: 101}
	data := hsPacket{iface: 7, flags: 0x10, seq: 101, ack: 501, data: 17}
	reverse := hsPacket{iface: 7, flags: 0x10, reverse: true, seq: 501, ack: 118, data: 5}
	wrongSeq, wrongACK, wrongDir := b, b, b
	wrongSeq.seq++
	wrongACK.ack++
	wrongDir.reverse = false
	fin, rst, inconsistent := data, data, data
	fin.flags, fin.data = 0x11, 0
	rst.flags, rst.data = 0x14, 0
	inconsistent.ack, inconsistent.data = 500, 0
	for _, tc := range []struct {
		name   string
		stream []hsPacket
		want   []TCPOverlap
	}{
		{"same_reply", []hsPacket{a, b, data, b, data}, []TCPOverlap{{5, 3, 2, 17, 17, 1}}},
		{"both_directions", []hsPacket{a, b, data, reverse, b, data, reverse}, []TCPOverlap{{6, 3, 3, 17, 17, 1}, {7, 4, 3, 5, 5, 1}}},
		{"changed_sequence", []hsPacket{a, b, data, wrongSeq, data}, nil},
		{"changed_ack", []hsPacket{a, b, data, wrongACK, data}, nil},
		{"changed_direction", []hsPacket{a, b, data, wrongDir, data}, nil},
		{"no_opening", []hsPacket{data, b, data}, nil},
		{"preexisting_tuple", []hsPacket{data, a, b, data, b, data}, nil},
		{"inconsistent_stream", []hsPacket{a, b, data, inconsistent, b, data}, nil},
		{"after_fin", []hsPacket{a, b, data, fin, data, b, data}, nil},
		{"after_rst", []hsPacket{a, b, data, rst, data, b, data}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var frames [][]byte
			for _, p := range tc.stream {
				frames = append(frames, p.frame())
			}
			r, err := StreamTCPOverlaps(t.Context(), putCapture(t, hsCapture(frames...)), 64)
			if err != nil || r.ValidateCurrentSource() != nil || !slices.Equal(r.Members, tc.want) || r.OverlapPackets != uint64(len(tc.want)) || r.CandidatePackets != r.OverlapPackets {
				t.Fatalf("overlaps %+v, want %+v, error %v", r.Members, tc.want, err)
			}
		})
	}
}
