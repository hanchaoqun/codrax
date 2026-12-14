package pcapinput

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sort"

	"github.com/hanchaoqun/codrax/internal/filegeneration"
)

// TCPLateStart is a capture-order witness. The data interval starts at
// offset zero and ends at or before the FIN, not necessarily adjacent to it.
type TCPLateStart struct {
	SYNRecord               uint64 `json:"syn_record"`
	SYNACKRecord            uint64 `json:"syn_ack_record"`
	ThirdACKRecord          uint64 `json:"third_ack_record"`
	InitiatorRecord         uint64 `json:"initiator_record"`
	InitiatorOffset         uint32 `json:"initiator_offset_bytes"`
	InitiatorBytes          uint32 `json:"initiator_payload_bytes"`
	ReverseFINRecord        uint64 `json:"reverse_fin_record"`
	ReverseFINOffset        uint32 `json:"reverse_fin_offset_bytes"`
	InitiatorToFIN          uint64 `json:"initiator_to_fin"`
	ReverseStartRecord      uint64 `json:"reverse_stream_start_record"`
	ReverseStartOffset      uint32 `json:"reverse_stream_offset_bytes"`
	ReverseBytes            uint32 `json:"reverse_payload_bytes"`
	InitiatorToStart        uint64 `json:"initiator_to_stream_start"`
	ConfirmationRecord      uint64 `json:"confirmation_record"`
	ConfirmationOffset      uint32 `json:"confirmation_ack_offset_bytes"`
	InitiatorToConfirmation uint64 `json:"initiator_to_confirmation"`
}

type TCPLateStartsResult struct {
	View                  string         `json:"view"`
	Status                string         `json:"status"`
	Scope                 string         `json:"scope"`
	TimeUnit              string         `json:"time_unit"`
	SourceSHA256          string         `json:"source_sha256"`
	SourceBytes           int64          `json:"source_bytes"`
	PacketCount           uint64         `json:"packet_count"`
	TCPPackets            uint64         `json:"tcp_packets"`
	DataPackets           uint64         `json:"data_packets"`
	TripleCount           uint64         `json:"triple_count"`
	ExcludedTriples       uint64         `json:"excluded_triples"`
	EligibleOpenings      uint64         `json:"eligible_openings"`
	OrderedOpeningsSHA256 string         `json:"ordered_openings_sha256"`
	LateStartCount        uint64         `json:"late_start_count"`
	Shown                 uint64         `json:"shown_late_starts"`
	Omitted               uint64         `json:"omitted_late_starts"`
	OrderedSHA256         string         `json:"ordered_late_starts_sha256"`
	Members               []TCPLateStart `json:"members"`
	sourcePath            string
	sourceIdentity        filegeneration.Identity
	payloadHash           [sha256.Size]byte
}

func (r TCPLateStartsResult) ValidateCurrentSource() error {
	return validateTCPSource(r, r.sourcePath, r.sourceIdentity, r.payloadHash)
}

type lateStartWitness struct {
	row                          TCPLateStart
	anchor                       uint64
	maxReverseEnd, maxReverseACK uint32
	rejected                     bool
}

type lateStartCollector map[*handshakeFlow]*lateStartWitness

func (c lateStartCollector) observe(f *handshakeFlow, conv *tcpConversation, direction int, s tcpSegment, ack uint32, flags byte) {
	if !conv.hasUniqueOpening(f) {
		return
	}
	w := c[f]
	if w == nil {
		w = &lateStartWitness{}
		c[f] = w
	}
	r := &w.row
	if w.rejected || r.ConfirmationRecord != 0 {
		return
	}
	if conv.close == 0 {
		// A repeated matching SYN+ACK is not data or a stream position.
		if flags&tcpSYN != 0 {
			return
		}
		if direction == f.direction {
			w.maxReverseACK = max(w.maxReverseACK, ack-(f.serverSeq+1))
			if s.length > 0 && r.InitiatorRecord == 0 {
				r.InitiatorRecord, r.InitiatorOffset, r.InitiatorBytes = s.record, s.seq-(f.clientSeq+1), s.length
				w.anchor = s.tick
			}
		} else if s.length > 0 {
			offset := s.seq - (f.serverSeq + 1)
			w.rejected = offset == 0 // even before the initiator's first data
			w.maxReverseEnd = max(w.maxReverseEnd, offset+s.length)
		}
		return
	}
	if flags&(tcpRST|tcpSYN) != 0 || !s.consistent(f, direction, ack, flags) {
		w.rejected = true
		return
	}
	if s.record == conv.close {
		offset := s.seq - (f.serverSeq + 1)
		if direction == f.direction || flags&tcpFIN == 0 || s.length != 0 || r.InitiatorRecord == 0 ||
			offset == 0 || offset < w.maxReverseEnd || offset+1 < w.maxReverseACK {
			w.rejected = true
			return
		}
		r.ReverseFINRecord, r.ReverseFINOffset, r.InitiatorToFIN = s.record, offset, s.tick-w.anchor
		return
	}
	if direction == f.direction {
		offset := ack - (f.serverSeq + 1)
		// Intermediate ACKs can lag the FIN. An ACK past FIN+1 contradicts it.
		if offset > r.ReverseFINOffset+1 {
			w.rejected = true
		} else if r.ReverseStartRecord != 0 && offset == r.ReverseFINOffset+1 {
			r.ConfirmationRecord, r.ConfirmationOffset, r.InitiatorToConfirmation = s.record, offset, s.tick-w.anchor
		}
		return
	}
	offset := s.seq - (f.serverSeq + 1)
	if flags&tcpFIN != 0 {
		w.rejected = offset != r.ReverseFINOffset || s.length != 0
	} else if s.length == 0 {
		w.rejected = offset > r.ReverseFINOffset+1
	} else if offset+s.length > r.ReverseFINOffset {
		w.rejected = true
	} else if offset == 0 && r.ReverseStartRecord == 0 {
		r.ReverseStartRecord, r.ReverseStartOffset, r.ReverseBytes = s.record, offset, s.length
		r.InitiatorToStart = s.tick - w.anchor
	}
}

// StreamTCPLateStarts derives both rosters from a single scan. Only the
// independent witness collector follows packets beyond the original close.
func StreamTCPLateStarts(ctx context.Context, path string, limit int) (TCPLateStartsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	openings, late := make(firstDataCollector), make(lateStartCollector)
	c, err := (tcpDataCapture{visit: openings.observe, observePacket: late.observe}).scan(ctx, path)
	if err != nil {
		return TCPLateStartsResult{}, err
	}
	base, err := openings.result(ctx, path, limit, c)
	if err != nil {
		return TCPLateStartsResult{}, err
	}
	out := TCPLateStartsResult{
		View: "tcp_late_stream_starts", Status: "complete", TimeUnit: c.unit,
		Scope: "Separate from the first-FIN opening roster. In capture record order, including clock ties: first initiator data, payload-free reverse FIN, " +
			"first observed reverse data at stream offset zero wholly before the FIN in sequence space, then initiator ACK exactly at FIN+1. " +
			"Offsets are bytes from stream starts. These observations do not establish send order, retransmission, causality or application latency.",
		SourceSHA256: c.sourceSHA256, SourceBytes: c.sourceBytes, PacketCount: c.packetCount,
		TCPPackets: c.tcpPackets, DataPackets: c.dataPackets, sourcePath: path, sourceIdentity: c.sourceIdentity,
		TripleCount: base.TripleCount, ExcludedTriples: base.ExcludedTriples, EligibleOpenings: base.EligibleOpenings,
		OrderedOpeningsSHA256: base.OrderedSHA256,
	}
	for f, w := range late {
		// A later RST cannot undo an already observed ACK, but a reopened
		// tuple retracts the opening itself, even at the final record.
		if !c.conversations[f].hasUniqueOpening(f) || w.rejected || w.row.ConfirmationRecord == 0 {
			continue
		}
		row := w.row
		row.SYNRecord, row.SYNACKRecord, row.ThirdACKRecord = f.member.SYNRecord, f.member.SYNACKRecord, f.member.ThirdACKRecord
		out.Members = append(out.Members, row)
	}
	sort.Slice(out.Members, func(i, j int) bool { return out.Members[i].SYNRecord < out.Members[j].SYNRecord })
	out.LateStartCount = uint64(len(out.Members))
	out.Members, out.OrderedSHA256, err = tcpDataRoster(out.Members, limit)
	if err != nil {
		return TCPLateStartsResult{}, err
	}
	out.Shown = uint64(len(out.Members))
	out.Omitted = out.LateStartCount - out.Shown
	body, err := json.Marshal(out)
	if err != nil {
		return TCPLateStartsResult{}, err
	}
	out.payloadHash = sha256.Sum256(body)
	if err := ctx.Err(); err != nil {
		return TCPLateStartsResult{}, err
	}
	return out, nil
}
