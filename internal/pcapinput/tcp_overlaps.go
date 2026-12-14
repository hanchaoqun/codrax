package pcapinput

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/hanchaoqun/codrax/internal/filegeneration"
)

// TCPOverlap measures sequence space, not content equality. The prior record
// witnesses the lowest repeated position in this segment. Other positions
// may have different owners: RepeatedBytes is against their union.
type TCPOverlap struct {
	Record        uint64 `json:"record"`
	PriorRecord   uint64 `json:"prior_record"`
	Elapsed       uint64 `json:"elapsed"`
	PayloadBytes  uint64 `json:"payload_bytes"`
	RepeatedBytes uint64 `json:"repeated_sequence_bytes"`
	// Absent for observations without an unambiguous connection opening.
	SYNRecord uint64 `json:"candidate_syn_record,omitempty"`
}

type TCPOverlapsResult struct {
	View             string       `json:"view"`
	Status           string       `json:"status"`
	Scope            string       `json:"scope"`
	TimeUnit         string       `json:"time_unit"`
	SourceSHA256     string       `json:"source_sha256"`
	SourceBytes      int64        `json:"source_bytes"`
	PacketCount      uint64       `json:"packet_count"`
	TCPPackets       uint64       `json:"tcp_packets"`
	DataPackets      uint64       `json:"data_packets"`
	DataBytes        uint64       `json:"data_bytes"`
	OverlapPackets   uint64       `json:"overlap_packets"`
	RepeatedBytes    uint64       `json:"repeated_sequence_bytes"`
	CandidatePackets uint64       `json:"retransmission_candidate_packets"`
	CandidateBytes   uint64       `json:"candidate_repeated_sequence_bytes"`
	Shown            uint64       `json:"shown_overlaps"`
	Omitted          uint64       `json:"omitted_overlaps"`
	OrderedSHA256    string       `json:"ordered_overlaps_sha256"`
	Members          []TCPOverlap `json:"members"`
	sourcePath       string
	sourceIdentity   filegeneration.Identity
	payloadHash      [sha256.Size]byte
}

func (r TCPOverlapsResult) ValidateCurrentSource() error {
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

// Space depends on packet count, not on advertised sequence gaps or payload
// sizes. The work guard also bounds adversarial nested retransmissions.
const (
	maxTCPDataSegments = 1 << 18
	maxTCPRangeVisits  = 1 << 24
)

var (
	errOverlapBudget   = errors.New("pcap_tcp_overlap_budget_exceeded")
	errOverlapSequence = errors.New("pcap_tcp_sequence_span_ambiguous")
)

type tcpSegment struct {
	record, tick uint64
	seq          uint32
	length       uint32
}

type tcpDirection struct {
	flow     *handshakeFlow
	segments []tcpSegment
}

type tcpConversation struct {
	first, latest, close uint64
	inconsistent         bool
	current              [2]*tcpDirection
}

func (c *tcpConversation) hasUniqueOpening(f *handshakeFlow) bool {
	return !c.inconsistent && f.stage == observedTriple && f.member.SYNRecord == c.first
}

type overlapCollector struct {
	openings      handshakeCollector
	conversations map[*handshakeFlow]*tcpConversation
	streams       []*tcpDirection
	result        TCPOverlapsResult
}

func (c *overlapCollector) consume(p Packet, d packetDomain, t transportView, scale uint32) error {
	// Share the exact interface/domain and opening checks. A later reused
	// tuple can withdraw candidate status, so decide that only after EOF.
	if err := c.openings.consume(p, d, t, scale); err != nil {
		return err
	}
	if p.IPProtocol == nil || *p.IPProtocol != 6 {
		return nil
	}
	if p.Truncated || !t.datagramCaptured || p.DecodeStatus != "transport_header_decoded" {
		return errHandshakeUnknown
	}
	key, direction := bidirectionalFlowKey(p, d, *p.SourcePort, *p.DestinationPort)
	if direction == 0 {
		return errHandshakeUnknown
	}
	opening := c.openings[key]
	conv := c.conversations[opening]
	if conv == nil {
		conv = &tcpConversation{first: p.Ordinal}
		c.conversations[opening] = conv
	}
	tick := uint64(p.Timestamp.Seconds)*uint64(scale) + uint64(p.Timestamp.Fraction)
	if tick < conv.latest {
		return errHandshakeUnknown
	}
	conv.latest = tick
	c.result.TCPPackets++
	flags := t.prefix[13]
	length := t.declaredLength - int(t.prefix[12]>>4)*4
	seq := binary.BigEndian.Uint32(t.prefix[4:8])
	const fin, syn, rst, ack = 1, 2, 4, 16
	// A contradictory observation from either direction, even an empty
	// ACK, can defeat attribution of the entire opening. Compare modulo
	// 2^32 only within an unambiguous half-space of both initial numbers.
	if opening.stage == observedTriple && conv.close == 0 && flags&(syn|rst) == 0 {
		local, peer := opening.clientSeq+1, opening.serverSeq+1
		if direction != opening.direction {
			local, peer = peer, local
		}
		if flags&ack == 0 || uint64(seq-local)+uint64(length) >= 1<<31 || binary.BigEndian.Uint32(t.prefix[8:12])-peer >= 1<<31 {
			conv.inconsistent = true
		}
	}
	// After openings.consume, a SYN+ACK can retain observedTriple only
	// when the original reply's direction and both numbers match. Such a
	// repeat is not a new opening. Never bridge a close or uncertain tuple.
	sameReply := flags&(syn|ack) == syn|ack && conv.close == 0 && conv.hasUniqueOpening(opening)
	if flags&rst != 0 || (flags&syn != 0 && !sameReply) {
		conv.current = [2]*tcpDirection{}
	}
	if flags&(fin|rst) != 0 && conv.close == 0 {
		conv.close = p.Ordinal
	}
	if length > 0 {
		if flags&(syn|rst|ack) != ack {
			return errHandshakeUnknown
		}
		if c.result.DataPackets >= maxTCPDataSegments {
			return errOverlapBudget
		}
		i := (direction + 1) / 2
		if conv.current[i] == nil {
			conv.current[i] = &tcpDirection{flow: opening}
			c.streams = append(c.streams, conv.current[i])
		}
		stream := conv.current[i]
		stream.segments = append(stream.segments, tcpSegment{p.Ordinal, tick, seq, uint32(length)})
		c.result.DataPackets++
		c.result.DataBytes += uint64(length)
	}
	if flags&fin != 0 {
		conv.current = [2]*tcpDirection{}
	}
	return nil
}

// candidateOpening is deliberately stricter than a repeated range. Both
// directions must refer to the opening's sequence spaces, not a connection
// already underway when capture began, an earlier incarnation or a close.
func (s tcpDirection) candidateOpening(conv *tcpConversation) uint64 {
	f := s.flow
	if !conv.hasUniqueOpening(f) ||
		s.segments[0].record < f.member.ThirdACKRecord || (conv.close != 0 && s.segments[0].record > conv.close) {
		return 0
	}
	return f.member.SYNRecord
}

// Split at all segment boundaries, not into individual bytes. A previously
// occupied cell contributes only once to a later segment, even if it was
// observed repeatedly or the new packet bridges several earlier segments.
func (s tcpDirection) collect(ctx context.Context, conv *tcpConversation, visits *int, out *TCPOverlapsResult) error {
	if len(s.segments) < 2 {
		return nil
	}
	anchor := s.segments[0].seq
	edges := make([]int64, 0, 2*len(s.segments))
	for _, p := range s.segments {
		x := int64(int32(p.seq - anchor))
		edges = append(edges, x, x+int64(p.length))
	}
	slices.Sort(edges)
	edges = slices.Compact(edges)
	if edges[len(edges)-1]-edges[0] >= 1<<31 {
		return errOverlapSequence
	}
	first := make([]*tcpSegment, len(edges)-1)
	opening := s.candidateOpening(conv)
	for i := range s.segments {
		if err := ctx.Err(); err != nil {
			return err
		}
		p := &s.segments[i]
		x := int64(int32(p.seq - anchor))
		start, _ := slices.BinarySearch(edges, x)
		end, _ := slices.BinarySearch(edges, x+int64(p.length))
		*visits -= end - start
		if *visits < 0 {
			return errOverlapBudget
		}
		row := TCPOverlap{Record: p.record, PayloadBytes: uint64(p.length), SYNRecord: opening}
		for j := start; j < end; j++ {
			if prior := first[j]; prior != nil {
				if row.PriorRecord == 0 {
					row.PriorRecord = prior.record
					row.Elapsed = p.tick - prior.tick
				}
				row.RepeatedBytes += uint64(edges[j+1] - edges[j])
			} else {
				first[j] = p
			}
		}
		if row.RepeatedBytes == 0 {
			continue
		}
		out.Members = append(out.Members, row)
		out.RepeatedBytes += row.RepeatedBytes
		if opening != 0 {
			out.CandidatePackets++
			out.CandidateBytes += row.RepeatedBytes
		}
	}
	return nil
}

// StreamTCPOverlaps returns an offline receipt for sequence-space coverage.
// No packet payloads, addresses, absolute clocks or sequence numbers escape.
func StreamTCPOverlaps(ctx context.Context, path string, limit int) (TCPOverlapsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	c := overlapCollector{openings: make(handshakeCollector), conversations: make(map[*handshakeFlow]*tcpConversation)}
	h := sha256.New()
	inv, err := scan(ctx, path, 1, c.consume, h)
	if err != nil {
		for _, safe := range []error{context.Canceled, context.DeadlineExceeded, errHandshakeBudget, errHandshakeDomain, errHandshakeUnknown, errOverlapBudget} {
			if errors.Is(err, safe) {
				return TCPOverlapsResult{}, safe
			}
		}
		return TCPOverlapsResult{}, errors.New("pcap_tcp_source_scan_failed")
	}
	if inv.Status != "complete" {
		return TCPOverlapsResult{}, errors.New("pcap_tcp_capture_incomplete")
	}
	if inv.Header.LinkType != 276 {
		return TCPOverlapsResult{}, errHandshakeDomain
	}
	out := c.result
	out.View, out.Status = "tcp_overlaps", "complete"
	out.Scope = "Each data packet counts positions covered by the union of earlier data in the same direction and interface, split at observed opens and closes. " +
		"Only a unique verified opening permits a retransmission candidate. Capture duplication is possible; neither payload equality, retransmission nor packet loss is proven. " +
		"Prior record and elapsed refer to the first owner of the lowest repeated position."
	out.SourceSHA256 = fmt.Sprintf("%x", h.Sum(nil))
	out.SourceBytes, out.PacketCount = inv.SourceBytes, inv.PacketCount
	out.sourcePath, out.sourceIdentity = path, inv.sourceIdentity
	out.TimeUnit = "microseconds"
	if inv.Header.Resolution == "nanosecond" {
		out.TimeUnit = "nanoseconds"
	}
	visits := maxTCPRangeVisits
	for _, s := range c.streams {
		if err := s.collect(ctx, c.conversations[s.flow], &visits, &out); err != nil {
			return TCPOverlapsResult{}, err
		}
	}
	sort.Slice(out.Members, func(i, j int) bool { return out.Members[i].Record < out.Members[j].Record })
	if out.Members == nil {
		out.Members = []TCPOverlap{}
	}
	h.Reset()
	if err := json.NewEncoder(h).Encode(out.Members); err != nil {
		return TCPOverlapsResult{}, err
	}
	out.OrderedSHA256 = fmt.Sprintf("%x", h.Sum(nil))
	out.OverlapPackets = uint64(len(out.Members))
	out.Members = append([]TCPOverlap{}, out.Members[:min(len(out.Members), limit)]...)
	out.Shown = uint64(len(out.Members))
	out.Omitted = out.OverlapPackets - out.Shown
	body, err := json.Marshal(out)
	if err != nil {
		return TCPOverlapsResult{}, err
	}
	out.payloadHash = sha256.Sum256(body)
	if err := ctx.Err(); err != nil {
		return TCPOverlapsResult{}, err
	}
	return out, nil
}
