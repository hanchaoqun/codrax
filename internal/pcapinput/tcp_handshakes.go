package pcapinput

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/hanchaoqun/codrax/internal/filegeneration"
)

// Physical (one-based) record numbers and capture-clock differences. This is
// evidence at one capture point, not application response time.
type TCPHandshake struct {
	SYNRecord        uint64 `json:"syn_record"`
	SYNACKRecord     uint64 `json:"syn_ack_record"`
	ThirdACKRecord   uint64 `json:"third_ack_record"`
	SYNToSYNACK      uint64 `json:"syn_to_syn_ack"`
	SYNACKToThirdACK uint64 `json:"syn_ack_to_third_ack"`
	SYNToThirdACK    uint64 `json:"syn_to_third_ack"`
}

type TCPHandshakesResult struct {
	View                  string         `json:"view"`
	Status                string         `json:"status"`
	Scope                 string         `json:"scope"`
	TimeUnit              string         `json:"time_unit"`
	SourceSHA256          string         `json:"source_sha256"`
	SourceBytes           int64          `json:"source_bytes"`
	PacketCount           uint64         `json:"packet_count"`
	TripleCount           uint64         `json:"triple_count"`
	ShownTriples          uint64         `json:"shown_triples"`
	OmittedTriples        uint64         `json:"omitted_triples"`
	OrderedTripletsSHA256 string         `json:"ordered_triplets_sha256"`
	Members               []TCPHandshake `json:"members"`
	synToReply            IntervalRange
	replyToAck            IntervalRange
	total                 IntervalRange
	sourcePath            string
	sourceIdentity        filegeneration.Identity
	payloadHash           [sha256.Size]byte
}

func (r TCPHandshakesResult) ValidateCurrentSource() error {
	body, err := json.Marshal(r)
	if err != nil || !r.sourceIdentity.Initialized() || sha256.Sum256(body) != r.payloadHash {
		return errors.New("pcap_tcp_unbound_or_changed_payload")
	}
	identity, err := filegeneration.FromPath(r.sourcePath)
	if err != nil || !r.sourceIdentity.SameVersion(identity) {
		return errors.New("pcap_tcp_source_changed_or_unavailable")
	}
	return nil
}

var (
	errHandshakeBudget  = errors.New("pcap_tcp_flow_budget_exceeded")
	errHandshakeDomain  = errors.New("pcap_tcp_recorded_interface_required")
	errHandshakeUnknown = errors.New("pcap_tcp_unattributable_record")
)

type handshakeStage uint8

const (
	noSYN handshakeStage = iota
	wantSYNACK
	wantThirdACK
	observedTriple
	ineligibleFlow
)

type handshakeFlow struct {
	stage                           handshakeStage
	direction                       int
	clientSeq, serverSeq            uint32
	synTime, middleTime, latestTime uint64
	member                          TCPHandshake
}
type handshakeCollector map[flowKey]*handshakeFlow

func (rows handshakeCollector) consume(p Packet, d packetDomain, t transportView, scale uint32) error {
	if !hasPairingInterface(p) {
		return errHandshakeDomain
	}
	if p.IPProtocol == nil {
		// Known non-IP EtherTypes cannot contribute a top-level TCP header.
		if p.LinkProtocol != nil && *p.LinkProtocol != 0x800 && *p.LinkProtocol != 0x86dd {
			return nil
		}
		return errHandshakeUnknown
	}
	if *p.IPProtocol != 6 {
		// The fragment's next header can be another IPv6 extension rather
		// than a terminal protocol. Its transport identity is not known.
		if d.ipVersion == 6 && p.Fragmented {
			switch *p.IPProtocol {
			case 0, 43, 44, 51, 60:
				return errHandshakeUnknown
			}
		}
		return nil
	}
	if !d.source.IsValid() || !d.target.IsValid() || len(t.prefix) < 4 {
		return errHandshakeUnknown
	}
	key, direction := bidirectionalFlowKey(p, d, binary.BigEndian.Uint16(t.prefix[:2]), binary.BigEndian.Uint16(t.prefix[2:4]))
	if direction == 0 {
		return nil
	} // indistinguishable forward and reverse
	s := rows[key]
	if s == nil {
		if len(rows) >= MaxFlowGroups {
			return errHandshakeBudget
		}
		s = &handshakeFlow{}
		rows[key] = s
	}
	if s.stage == ineligibleFlow {
		return nil
	}
	tick := uint64(p.Timestamp.Seconds)*uint64(scale) + uint64(p.Timestamp.Fraction)
	if p.Truncated || !t.datagramCaptured || p.DecodeStatus != "transport_header_decoded" || tick < s.latestTime {
		// This record belongs to the flow but cannot establish an eligible
		// step, or exclude another opening. Never bridge across it.
		s.stage = ineligibleFlow
		return nil
	}
	s.latestTime = tick
	flags := t.prefix[13]
	seq, ack := binary.BigEndian.Uint32(t.prefix[4:8]), binary.BigEndian.Uint32(t.prefix[8:12])
	noData := t.declaredLength == int(t.prefix[12]>>4)*4
	const fin, syn, rst, ackBit = 1, 2, 4, 16
	bits := flags & (syn | ackBit)
	clean := flags&(fin|rst) == 0
	if bits == syn {
		if s.stage != noSYN || !clean || !noData {
			s.stage = ineligibleFlow
			return nil
		}
		s.stage, s.direction, s.clientSeq, s.synTime = wantSYNACK, direction, seq, tick
		s.member.SYNRecord = p.Ordinal
		return nil
	}
	switch s.stage {
	case wantSYNACK:
		if bits != syn|ackBit || !clean || !noData || direction != -s.direction || ack != s.clientSeq+1 {
			s.stage = ineligibleFlow
			return nil
		}
		s.stage, s.serverSeq, s.middleTime = wantThirdACK, seq, tick
		s.member.SYNACKRecord, s.member.SYNToSYNACK = p.Ordinal, tick-s.synTime
	case wantThirdACK:
		if bits != ackBit || !clean || direction != s.direction || seq != s.clientSeq+1 || ack != s.serverSeq+1 {
			s.stage = ineligibleFlow
			return nil
		}
		s.stage = observedTriple
		s.member.ThirdACKRecord, s.member.SYNACKToThirdACK, s.member.SYNToThirdACK = p.Ordinal, tick-s.middleTime, tick-s.synTime
	case observedTriple:
		// A later repetition of the same response does not create another
		// interval. An inconsistent new opening response defeats uniqueness.
		if bits == syn|ackBit && (!clean || !noData || direction != -s.direction || seq != s.serverSeq || ack != s.clientSeq+1) {
			s.stage = ineligibleFlow
		}
	}
	return nil
}

// StreamTCPHandshakes reads an entire classic SLL2 capture once. The complete
// roster is finalized after EOF so a reused tuple can retract an earlier
// apparent triple. No addresses, absolute timestamps or payload leave scope.
func StreamTCPHandshakes(ctx context.Context, path string, limit int) (TCPHandshakesResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	rows := make(handshakeCollector)
	h := sha256.New()
	inv, err := scan(ctx, path, 1, rows.consume, h)
	if err != nil {
		for _, safe := range []error{context.Canceled, context.DeadlineExceeded, errHandshakeBudget, errHandshakeDomain, errHandshakeUnknown} {
			if errors.Is(err, safe) {
				return TCPHandshakesResult{}, safe
			}
		}
		return TCPHandshakesResult{}, errors.New("pcap_tcp_source_scan_failed")
	}
	if inv.Status != "complete" {
		return TCPHandshakesResult{}, errors.New("pcap_tcp_capture_incomplete")
	}
	if inv.Header.LinkType != LinkTypeLinuxSLL2 {
		return TCPHandshakesResult{}, errHandshakeDomain
	}
	out := TCPHandshakesResult{View: "tcp_handshakes", Status: "complete", Scope: "single_initial_syn_adjacent_tcp_handshake_at_capture_point", TimeUnit: "microseconds", SourceSHA256: fmt.Sprintf("%x", h.Sum(nil)), SourceBytes: inv.SourceBytes, PacketCount: inv.PacketCount, sourcePath: path, sourceIdentity: inv.sourceIdentity}
	if inv.Header.Resolution == "nanosecond" {
		out.TimeUnit = "nanoseconds"
	}
	var full []TCPHandshake
	for _, flow := range rows {
		if flow.stage == observedTriple {
			full = append(full, flow.member)
		}
	}
	sort.Slice(full, func(i, j int) bool { return full[i].SYNRecord < full[j].SYNRecord })
	out.Members = append([]TCPHandshake{}, full[:min(len(full), limit)]...)
	out.TripleCount, out.ShownTriples = uint64(len(full)), uint64(len(out.Members))
	out.OmittedTriples = out.TripleCount - out.ShownTriples
	// Canonical ordered five-tuples of physical ordinals and two offsets
	// from the opening, including qualifying members outside the preview.
	h.Reset()
	h.Write([]byte{'['})
	for i, m := range full {
		if err := ctx.Err(); err != nil {
			return TCPHandshakesResult{}, err
		}
		out.synToReply.observe(i, m.SYNRecord, m.SYNToSYNACK)
		out.replyToAck.observe(i, m.SYNRecord, m.SYNACKToThirdACK)
		out.total.observe(i, m.SYNRecord, m.SYNToThirdACK)
		if i != 0 {
			h.Write([]byte{','})
		}
		fmt.Fprintf(h, "[%d,%d,%d,%d,%d]", m.SYNRecord, m.SYNACKRecord, m.ThirdACKRecord, m.SYNToSYNACK, m.SYNToThirdACK)
	}
	h.Write([]byte{']'})
	out.OrderedTripletsSHA256 = fmt.Sprintf("%x", h.Sum(nil))
	body, err := json.Marshal(out)
	if err != nil {
		return TCPHandshakesResult{}, err
	}
	out.payloadHash = sha256.Sum256(body)
	if err := ctx.Err(); err != nil {
		return TCPHandshakesResult{}, err
	}
	return out, nil
}
