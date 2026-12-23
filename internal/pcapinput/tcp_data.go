package pcapinput

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/hanchaoqun/codrax/internal/filegeneration"
)

const maxTCPDataSegments = 1 << 18

var errTCPDataBudget = errors.New("pcap_tcp_data_budget_exceeded")

type tcpSegment struct {
	record, tick uint64
	seq          uint32
	length       uint32
}

const (
	tcpFIN = 1
	tcpSYN = 2
	tcpRST = 4
	tcpACK = 16
)

// Both the ordinary opening and any later witnesses must fit the same
// unambiguous half of the two sequence spaces, including across a wrap.
func (s tcpSegment) consistent(f *handshakeFlow, direction int, ack uint32, flags byte) bool {
	local, peer := f.clientSeq+1, f.serverSeq+1
	if direction != f.direction {
		local, peer = peer, local
	}
	return flags&tcpACK != 0 && uint64(s.seq-local)+uint64(s.length) < 1<<31 && ack-peer < 1<<31
}

// Post-handshake measurements need both SYN sequence spaces and must never
// bridge a close. A generation separates even unattributed data ranges, while
// an opening is eligible only after all packets have been inspected.
type tcpConversation struct {
	first, latest, close uint64
	inconsistent         bool
	generation           uint64
}

func (c *tcpConversation) hasUniqueOpening(f *handshakeFlow) bool {
	return !c.inconsistent && f.stage == observedTriple && f.member.SYNRecord == c.first
}

type tcpDataCapture struct {
	openings                           handshakeCollector
	conversations                      map[*handshakeFlow]*tcpConversation
	visit                              func(*handshakeFlow, *tcpConversation, int, tcpSegment)
	observePacket                      func(*handshakeFlow, *tcpConversation, int, tcpSegment, uint32, byte)
	tcpPackets, dataPackets, dataBytes uint64
	sourceSHA256, unit                 string
	sourceBytes                        int64
	sourceIdentity                     filegeneration.Identity
	packetCount                        uint64
}

func (c *tcpDataCapture) consume(p Packet, d packetDomain, t transportView, scale uint32) error {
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
	c.tcpPackets++
	flags := t.prefix[13]
	length := t.declaredLength - int(t.prefix[12]>>4)*4
	seq := binary.BigEndian.Uint32(t.prefix[4:8])
	ack := binary.BigEndian.Uint32(t.prefix[8:12])
	segment := tcpSegment{p.Ordinal, tick, seq, uint32(length)}
	// A contradictory observation from either direction, even an empty
	// ACK, can defeat attribution of the entire opening. Compare modulo
	// 2^32 only within an unambiguous half-space of both initial numbers.
	if opening.stage == observedTriple && conv.close == 0 && flags&(tcpSYN|tcpRST) == 0 && !segment.consistent(opening, direction, ack, flags) {
		conv.inconsistent = true
	}
	// After openings.consume, a SYN+ACK can retain observedTriple only
	// when the original reply's direction and both numbers match. Such a
	// repeat is not a new opening. Never bridge a close or uncertain tuple.
	sameReply := flags&(tcpSYN|tcpACK) == tcpSYN|tcpACK && conv.close == 0 && conv.hasUniqueOpening(opening)
	if flags&tcpRST != 0 || (flags&tcpSYN != 0 && !sameReply) {
		conv.generation++
	}
	if flags&(tcpFIN|tcpRST) != 0 && conv.close == 0 {
		conv.close = p.Ordinal
	}
	if length > 0 {
		if flags&(tcpSYN|tcpRST|tcpACK) != tcpACK {
			return errHandshakeUnknown
		}
		if c.dataPackets >= maxTCPDataSegments {
			return errTCPDataBudget
		}
		c.visit(opening, conv, direction, segment)
		c.dataPackets++
		c.dataBytes += uint64(length)
	}
	if c.observePacket != nil {
		c.observePacket(opening, conv, direction, segment, ack, flags)
	}
	if flags&tcpFIN != 0 {
		conv.generation++
	}
	return nil
}

func scanTCPData(ctx context.Context, path string, visit func(*handshakeFlow, *tcpConversation, int, tcpSegment)) (tcpDataCapture, error) {
	return tcpDataCapture{visit: visit}.scan(ctx, path)
}

func (c tcpDataCapture) scan(ctx context.Context, path string) (tcpDataCapture, error) {
	c.openings = make(handshakeCollector)
	c.conversations = make(map[*handshakeFlow]*tcpConversation)
	h := sha256.New()
	inv, err := scan(ctx, path, 1, c.consume, h)
	if err != nil {
		for _, safe := range []error{context.Canceled, context.DeadlineExceeded, errHandshakeBudget, errHandshakeDomain, errHandshakeUnknown, errTCPDataBudget} {
			if errors.Is(err, safe) {
				return tcpDataCapture{}, safe
			}
		}
		return tcpDataCapture{}, errors.New("pcap_tcp_source_scan_failed")
	}
	if inv.Status != "complete" {
		return tcpDataCapture{}, errors.New("pcap_tcp_capture_incomplete")
	}
	if inv.Header.LinkType != LinkTypeLinuxSLL2 {
		return tcpDataCapture{}, errHandshakeDomain
	}

	c.visit = nil
	c.observePacket = nil
	c.sourceSHA256, c.sourceBytes, c.sourceIdentity, c.packetCount = fmt.Sprintf("%x", h.Sum(nil)), inv.SourceBytes, inv.sourceIdentity, inv.PacketCount
	c.unit = "microseconds"
	if inv.Header.Resolution == "nanosecond" {
		c.unit = "nanoseconds"
	}
	return c, nil
}

// The caller supplies the complete roster in its own business order.
// Digest before preview. An empty result is an array, never a null roster.
func tcpDataRoster[T any](all []T, limit int) ([]T, string, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if all == nil {
		all = []T{}
	}
	h := sha256.New()
	if err := json.NewEncoder(h).Encode(all); err != nil {
		return nil, "", err
	}
	return append([]T{}, all[:min(len(all), limit, MaxLimit)]...), fmt.Sprintf("%x", h.Sum(nil)), nil
}

func validateTCPSource(payload any, path string, source filegeneration.Identity, digest [sha256.Size]byte) error {
	body, err := json.Marshal(payload)
	if err != nil || !source.Initialized() || sha256.Sum256(body) != digest {
		return errors.New("pcap_tcp_unbound_or_changed_payload")
	}
	identity, err := filegeneration.FromPath(path)
	if err != nil || !source.SameVersion(identity) {
		return errors.New("pcap_tcp_source_changed_or_unavailable")
	}
	return nil
}
