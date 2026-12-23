package pcapinput

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"

	"github.com/hanchaoqun/codrax/internal/filegeneration"
)

// Bound empty windows as well as occupied ones. Two small records can span
// the entire range of a uint32 clock; reject before expanding such a gap.
const maxTCPThroughputWindows = 1 << 14

var errThroughputBudget = errors.New("pcap_tcp_window_budget_exceeded")

// TCPDataRate is a contribution to a common observation window. New sequence
// positions belong only to the window of first observation. Bytes are exact;
// a rate is unavailable (JSON null) when the observation has no duration.
type TCPDataRate struct {
	DataPackets   uint64   `json:"data_packets"`
	DataBytes     uint64   `json:"data_bytes"`
	RepeatedBytes uint64   `json:"repeated_sequence_bytes"`
	DistinctBytes uint64   `json:"distinct_sequence_bytes"`
	PayloadKbps   *float64 `json:"payload_kbps"`
	DistinctKbps  *float64 `json:"distinct_kbps"`
}

type TCPThroughputWindow struct {
	StartOffset      uint64      `json:"start_offset"`
	ObservedDuration uint64      `json:"observed_duration"`
	Initiator        TCPDataRate `json:"initiator"`
	Peer             TCPDataRate `json:"peer"`
	Unattributed     TCPDataRate `json:"unattributed"`
}

type TCPThroughputResult struct {
	View           string                `json:"view"`
	Status         string                `json:"status"`
	Scope          string                `json:"scope"`
	TimeUnit       string                `json:"time_unit"`
	SourceSHA256   string                `json:"source_sha256"`
	SourceBytes    int64                 `json:"source_bytes"`
	PacketCount    uint64                `json:"packet_count"`
	TCPPackets     uint64                `json:"tcp_packets"`
	DataPackets    uint64                `json:"data_packets"`
	DataBytes      uint64                `json:"data_bytes"`
	RepeatedBytes  uint64                `json:"repeated_sequence_bytes"`
	DistinctBytes  uint64                `json:"distinct_sequence_bytes"`
	WindowWidth    uint64                `json:"window_width"`
	ObservedSpan   uint64                `json:"observed_span"`
	WindowCount    uint64                `json:"window_count"`
	Shown          uint64                `json:"shown_windows"`
	Omitted        uint64                `json:"omitted_windows"`
	OrderedSHA256  string                `json:"ordered_windows_sha256"`
	Members        []TCPThroughputWindow `json:"members"`
	sourcePath     string
	sourceIdentity filegeneration.Identity
	payloadHash    [sha256.Size]byte
}

func (r TCPThroughputResult) ValidateCurrentSource() error {
	return validateTCPSource(r, r.sourcePath, r.sourceIdentity, r.payloadHash)
}

func (r *TCPDataRate) rates(duration, ticksPerMillisecond uint64) {
	r.DistinctBytes = r.DataBytes - r.RepeatedBytes
	if duration > 0 {
		raw := float64(r.DataBytes) * 8 * float64(ticksPerMillisecond) / float64(duration)
		distinct := float64(r.DistinctBytes) * 8 * float64(ticksPerMillisecond) / float64(duration)
		r.PayloadKbps, r.DistinctKbps = &raw, &distinct
	}
}

func throughputTicksPerMillisecond(unit string) uint64 {
	if unit == "nanoseconds" {
		return 1_000_000
	}
	return 1000
}

// Total combines a single complete window, never a preview of the capture.
// Recompute rates from integer counts using the same clock as each direction.
func (w TCPThroughputWindow) Total(timeUnit string) TCPDataRate {
	var total TCPDataRate
	for _, d := range [...]TCPDataRate{w.Initiator, w.Peer, w.Unattributed} {
		total.DataPackets += d.DataPackets
		total.DataBytes += d.DataBytes
		total.RepeatedBytes += d.RepeatedBytes
	}
	total.rates(w.ObservedDuration, throughputTicksPerMillisecond(timeUnit))
	return total
}

func (r *TCPThroughputResult) windows(ctx context.Context, streams []*tcpDirection, c tcpDataCapture) error {
	ticksPerMillisecond := throughputTicksPerMillisecond(c.unit)
	r.WindowWidth = 5000 * ticksPerMillisecond
	if len(streams) == 0 {
		return nil
	}
	// The scanner rejects a clock reversal within one flow. Distinct flows
	// may be interleaved out of time order, so compare their actual bounds.
	start, end := streams[0].segments[0].tick, uint64(0)
	for _, s := range streams {
		start = min(start, s.segments[0].tick)
		end = max(end, s.segments[len(s.segments)-1].tick)
	}
	r.ObservedSpan = end - start
	r.WindowCount = r.ObservedSpan/r.WindowWidth + 1
	if r.WindowCount > maxTCPThroughputWindows {
		return errThroughputBudget
	}
	r.Members = make([]TCPThroughputWindow, r.WindowCount)
	visits := maxTCPRangeVisits
	for _, s := range streams {
		err := s.coverage(ctx, c.conversations[s.flow], &visits, func(p tcpSegment, row TCPOverlap) {
			w := &r.Members[(p.tick-start)/r.WindowWidth]
			group := &w.Unattributed
			if row.SYNRecord != 0 {
				group = &w.Peer
				if s.direction == s.flow.direction {
					group = &w.Initiator
				}
			}
			group.DataPackets++
			group.DataBytes += row.PayloadBytes
			group.RepeatedBytes += row.RepeatedBytes
			r.RepeatedBytes += row.RepeatedBytes
		})
		if err != nil {
			return err
		}
	}
	r.DistinctBytes = r.DataBytes - r.RepeatedBytes
	for i := range r.Members {
		w := &r.Members[i]
		w.StartOffset = uint64(i) * r.WindowWidth
		w.ObservedDuration = min(r.WindowWidth, r.ObservedSpan-w.StartOffset)
		w.Initiator.rates(w.ObservedDuration, ticksPerMillisecond)
		w.Peer.rates(w.ObservedDuration, ticksPerMillisecond)
		w.Unattributed.rates(w.ObservedDuration, ticksPerMillisecond)
	}
	return ctx.Err()
}

// StreamTCPThroughput measures data observed at the capture point, not
// end-to-end delivery. Scan and reconcile all sequence ranges before preview.
func StreamTCPThroughput(ctx context.Context, path string, limit int) (TCPThroughputResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	observations := overlapCollector{current: make(map[*handshakeFlow]*overlapDirections)}
	c, err := scanTCPData(ctx, path, observations.observe)
	if err != nil {
		return TCPThroughputResult{}, err
	}
	out := TCPThroughputResult{
		View: "tcp_throughput", Status: "complete", TimeUnit: c.unit,
		Scope: "All captured TCP data, in five-second windows from the earliest data timestamp. Each upper boundary belongs to the next window. " +
			"The last window includes the final data timestamp and stops there. Decimal kbit/s uses observed_duration, with null rates for zero duration. " +
			"Initiator and peer require a unique opening through the first FIN (including its data) or RST. Other data is unattributed. " +
			"Distinct counts first observations of sequence positions per interface, flow generation and direction, including across windows. " +
			"Empty windows mean no observed data, not a proven idle link. No inference of application throughput, delivery, retransmission or loss.",
		SourceSHA256: c.sourceSHA256, SourceBytes: c.sourceBytes, PacketCount: c.packetCount,
		TCPPackets: c.tcpPackets, DataPackets: c.dataPackets, DataBytes: c.dataBytes, sourcePath: path, sourceIdentity: c.sourceIdentity,
	}
	if err := out.windows(ctx, observations.streams, c); err != nil {
		return TCPThroughputResult{}, err
	}
	out.Members, out.OrderedSHA256, err = tcpDataRoster(out.Members, limit)
	if err != nil {
		return TCPThroughputResult{}, err
	}
	out.Shown = uint64(len(out.Members))
	out.Omitted = out.WindowCount - out.Shown
	body, err := json.Marshal(out)
	if err != nil {
		return TCPThroughputResult{}, err
	}
	out.payloadHash = sha256.Sum256(body)
	if err := ctx.Err(); err != nil {
		return TCPThroughputResult{}, err
	}
	return out, nil
}
