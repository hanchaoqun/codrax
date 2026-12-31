package pcapinput

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sort"

	"github.com/hanchaoqun/codrax/internal/filegeneration"
)

// TCPDataPoint addresses captured data, not receipt by an application.
// The optional interval is present only after a captured initiator anchor;
// zero is meaningful when records share a timestamp.
type TCPDataPoint struct {
	Record        uint64  `json:"record"`
	StreamOffset  uint32  `json:"stream_offset_bytes"`
	FromInitiator *uint64 `json:"from_initiator,omitempty"`
}

// TCPFirstByte is one eligible opening, including those with missing evidence.
// The first data in capture order may not carry position zero. A peer can
// also speak first: observing its position zero again is not a new start.
type TCPFirstByte struct {
	SYNRecord          uint64        `json:"syn_record"`
	SYNACKRecord       uint64        `json:"syn_ack_record"`
	ThirdACKRecord     uint64        `json:"third_ack_record"`
	CloseRecord        uint64        `json:"close_record,omitempty"`
	InitiatorData      *TCPDataPoint `json:"initiator_data,omitempty"`
	UnanchoredReverse  *TCPDataPoint `json:"unanchored_reverse,omitempty"`
	FirstReverse       *TCPDataPoint `json:"first_reverse_after_initiator,omitempty"`
	ReverseStreamStart *TCPDataPoint `json:"reverse_stream_start,omitempty"`
}

type TCPFirstByteResult struct {
	View              string         `json:"view"`
	Status            string         `json:"status"`
	Scope             string         `json:"scope"`
	TimeUnit          string         `json:"time_unit"`
	SourceSHA256      string         `json:"source_sha256"`
	SourceBytes       int64          `json:"source_bytes"`
	PacketCount       uint64         `json:"packet_count"`
	TCPPackets        uint64         `json:"tcp_packets"`
	DataPackets       uint64         `json:"data_packets"`
	TripleCount       uint64         `json:"triple_count"`
	ExcludedTriples   uint64         `json:"excluded_triples"`
	EligibleOpenings  uint64         `json:"eligible_openings"`
	WithInitiatorData uint64         `json:"with_initiator_data"`
	WithFirstReverse  uint64         `json:"with_reverse_after_initiator"`
	WithReverseStart  uint64         `json:"with_reverse_stream_start_after_initiator"`
	StartSeenLater    uint64         `json:"stream_start_in_later_record"`
	Shown             uint64         `json:"shown_openings"`
	Omitted           uint64         `json:"omitted_openings"`
	OrderedSHA256     string         `json:"ordered_openings_sha256"`
	Members           []TCPFirstByte `json:"members"`
	firstReverse      IntervalRange
	streamStart       IntervalRange
	sourcePath        string
	sourceIdentity    filegeneration.Identity
	payloadHash       [sha256.Size]byte
}

func (r TCPFirstByteResult) ValidateCurrentSource() error {
	return validateTCPSource(r, r.sourcePath, r.sourceIdentity, r.payloadHash)
}

type firstDataWitness struct {
	row    TCPFirstByte
	anchor uint64
}

type firstDataCollector map[*handshakeFlow]*firstDataWitness

func (c firstDataCollector) observe(f *handshakeFlow, conv *tcpConversation, direction int, s tcpSegment) {
	if !conv.hasUniqueOpening(f) || (conv.close != 0 && s.record > conv.close) {
		return
	}
	w := c[f]
	if w == nil {
		w = &firstDataWitness{}
		c[f] = w
	}
	r := &w.row
	if direction == f.direction {
		if r.InitiatorData == nil {
			r.InitiatorData = &TCPDataPoint{Record: s.record, StreamOffset: s.seq - (f.clientSeq + 1)}
			w.anchor = s.tick
		}
		return
	}
	offset := s.seq - (f.serverSeq + 1)
	origin := offset == 0 && r.ReverseStreamStart == nil
	anchored := r.InitiatorData != nil
	if !origin && ((anchored && r.FirstReverse != nil) || (!anchored && r.UnanchoredReverse != nil)) {
		return
	}
	point := &TCPDataPoint{Record: s.record, StreamOffset: offset}
	if anchored {
		elapsed := s.tick - w.anchor
		point.FromInitiator = &elapsed
		if r.FirstReverse == nil {
			r.FirstReverse = point
		}
	} else if r.UnanchoredReverse == nil {
		r.UnanchoredReverse = point
	}
	if origin {
		r.ReverseStreamStart = point
	}
}

// StreamTCPFirstByte uses capture order per unique opening, not packet flags
// such as PSH or any pure ACK as a proxy for the start of a request.
func StreamTCPFirstByte(ctx context.Context, path string, limit int) (TCPFirstByteResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	witnesses := make(firstDataCollector)
	c, err := scanTCPData(ctx, path, witnesses.observe)
	if err != nil {
		return TCPFirstByteResult{}, err
	}
	return witnesses.result(ctx, path, limit, c)
}

func (witnesses firstDataCollector) result(ctx context.Context, path string, limit int, c tcpDataCapture) (TCPFirstByteResult, error) {
	out := TCPFirstByteResult{
		View: "tcp_first_byte", Status: "complete", TimeUnit: c.unit,
		Scope: "One row per unique TCP opening with no earlier tuple traffic and consistent sequence spaces. Stop at the first FIN (including its data) or RST. " +
			"Offsets are bytes from each stream start. First reverse data after the first captured initiator data uses record order, including clock ties. " +
			"Unanchored reverse data precedes or lacks that anchor. Reverse stream start is the first observed peer data at offset zero. " +
			"Only later peer records have from_initiator. Missing evidence is not failure or zero. These observations do not establish a request, response, causality or application latency.",
		SourceSHA256: c.sourceSHA256, SourceBytes: c.sourceBytes, PacketCount: c.packetCount,
		TCPPackets: c.tcpPackets, DataPackets: c.dataPackets, sourcePath: path, sourceIdentity: c.sourceIdentity,
	}
	for f, conv := range c.conversations {
		if f.stage != observedTriple {
			continue
		}
		out.TripleCount++
		// A reused tuple or a late contradiction can retract earlier witnesses.
		if !conv.hasUniqueOpening(f) {
			out.ExcludedTriples++
			continue
		}
		var row TCPFirstByte
		if w := witnesses[f]; w != nil {
			row = w.row
		}
		row.SYNRecord, row.SYNACKRecord, row.ThirdACKRecord = f.member.SYNRecord, f.member.SYNACKRecord, f.member.ThirdACKRecord
		row.CloseRecord = conv.close
		if row.InitiatorData != nil {
			out.WithInitiatorData++
		}
		if row.FirstReverse != nil {
			out.WithFirstReverse++
		}
		if origin := row.ReverseStreamStart; origin != nil && origin.FromInitiator != nil {
			out.WithReverseStart++
			if origin.Record > row.FirstReverse.Record {
				out.StartSeenLater++
			}
		}
		out.Members = append(out.Members, row)
	}
	sort.Slice(out.Members, func(i, j int) bool { return out.Members[i].SYNRecord < out.Members[j].SYNRecord })
	for i, m := range out.Members {
		if first := m.FirstReverse; first != nil && first.FromInitiator != nil {
			out.firstReverse.observe(i, m.SYNRecord, *first.FromInitiator)
		}
		if start := m.ReverseStreamStart; start != nil && start.FromInitiator != nil {
			out.streamStart.observe(i, m.SYNRecord, *start.FromInitiator)
		}
	}
	out.EligibleOpenings = uint64(len(out.Members))
	var err error
	out.Members, out.OrderedSHA256, err = tcpDataRoster(out.Members, limit)
	if err != nil {
		return TCPFirstByteResult{}, err
	}
	out.Shown = uint64(len(out.Members))
	out.Omitted = out.EligibleOpenings - out.Shown
	body, err := json.Marshal(out)
	if err != nil {
		return TCPFirstByteResult{}, err
	}
	out.payloadHash = sha256.Sum256(body)
	if err := ctx.Err(); err != nil {
		return TCPFirstByteResult{}, err
	}
	return out, nil
}
