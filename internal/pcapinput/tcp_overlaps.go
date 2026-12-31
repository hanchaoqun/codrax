package pcapinput

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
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
	elapsed          IntervalRange
	sourcePath       string
	sourceIdentity   filegeneration.Identity
	payloadHash      [sha256.Size]byte
}

func (r TCPOverlapsResult) ValidateCurrentSource() error {
	return validateTCPSource(r, r.sourcePath, r.sourceIdentity, r.payloadHash)
}

// Space depends on packet count, not on advertised sequence gaps or payload
// sizes. The work guard also bounds adversarial nested retransmissions.
const maxTCPRangeVisits = 1 << 24

var (
	errOverlapBudget   = errors.New("pcap_tcp_overlap_budget_exceeded")
	errOverlapSequence = errors.New("pcap_tcp_sequence_span_ambiguous")
)

type tcpDirection struct {
	flow      *handshakeFlow
	direction int
	segments  []tcpSegment
}

// Keep the same physical scan order for range work and failure reporting.
type overlapCollector struct {
	streams []*tcpDirection
	current map[*handshakeFlow]*overlapDirections
}

type overlapDirections struct {
	generation uint64
	direction  [2]*tcpDirection
}

func (c *overlapCollector) observe(f *handshakeFlow, conv *tcpConversation, direction int, seg tcpSegment) {
	pair := c.current[f]
	if pair == nil || pair.generation != conv.generation {
		pair = &overlapDirections{generation: conv.generation}
		c.current[f] = pair
	}
	i := (direction + 1) / 2
	if pair.direction[i] == nil {
		pair.direction[i] = &tcpDirection{flow: f, direction: direction}
		c.streams = append(c.streams, pair.direction[i])
	}
	stream := pair.direction[i]
	stream.segments = append(stream.segments, seg)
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

func (s tcpDirection) collect(ctx context.Context, conv *tcpConversation, visits *int, out *TCPOverlapsResult) error {
	if len(s.segments) < 2 {
		return nil
	}
	return s.coverage(ctx, conv, visits, func(_ tcpSegment, row TCPOverlap) {
		if row.RepeatedBytes == 0 {
			return
		}
		out.Members = append(out.Members, row)
		out.RepeatedBytes += row.RepeatedBytes
		if row.SYNRecord != 0 {
			out.CandidatePackets++
			out.CandidateBytes += row.RepeatedBytes
		}
	})
}

// Visit all segments in this direction, including those with zero overlap.
// Split at segment boundaries, not into individual bytes. Each occupied cell
// contributes once to a later packet, even across measurement windows.
func (s tcpDirection) coverage(ctx context.Context, conv *tcpConversation, visits *int, visit func(tcpSegment, TCPOverlap)) error {
	if len(s.segments) == 1 {
		p := s.segments[0]
		visit(p, TCPOverlap{Record: p.record, PayloadBytes: uint64(p.length), SYNRecord: s.candidateOpening(conv)})
		return ctx.Err()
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
		visit(*p, row)
	}
	return nil
}

// StreamTCPOverlaps returns an offline receipt for sequence-space coverage.
// No packet payloads, addresses, absolute clocks or sequence numbers escape.
func StreamTCPOverlaps(ctx context.Context, path string, limit int) (TCPOverlapsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	observations := overlapCollector{current: make(map[*handshakeFlow]*overlapDirections)}
	c, err := scanTCPData(ctx, path, observations.observe)
	if errors.Is(err, errTCPDataBudget) {
		return TCPOverlapsResult{}, errOverlapBudget // Preserve the public overlap error.
	}
	if err != nil {
		return TCPOverlapsResult{}, err
	}
	out := TCPOverlapsResult{TCPPackets: c.tcpPackets, DataPackets: c.dataPackets, DataBytes: c.dataBytes}
	out.View, out.Status = "tcp_overlaps", "complete"
	out.Scope = "Each data packet counts positions covered by the union of earlier data in the same direction and interface, split at observed opens and closes. " +
		"Only a unique verified opening permits a retransmission candidate. Capture duplication is possible; neither payload equality, retransmission nor packet loss is proven. " +
		"Prior record and elapsed refer to the first owner of the lowest repeated position."
	out.SourceSHA256, out.SourceBytes, out.PacketCount = c.sourceSHA256, c.sourceBytes, c.packetCount
	out.sourcePath, out.sourceIdentity, out.TimeUnit = path, c.sourceIdentity, c.unit
	visits := maxTCPRangeVisits
	for _, s := range observations.streams {
		if err := s.collect(ctx, c.conversations[s.flow], &visits, &out); err != nil {
			return TCPOverlapsResult{}, err
		}
	}
	sort.Slice(out.Members, func(i, j int) bool { return out.Members[i].Record < out.Members[j].Record })
	for i, m := range out.Members {
		out.elapsed.observe(i, m.Record, m.Elapsed)
	}
	out.OverlapPackets = uint64(len(out.Members))
	out.Members, out.OrderedSHA256, err = tcpDataRoster(out.Members, limit)
	if err != nil {
		return TCPOverlapsResult{}, err
	}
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
