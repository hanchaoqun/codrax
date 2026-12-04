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

// DNSPair identifies physical capture records (one-based), not rows of a
// filtered table. Elapsed is in the native integer capture unit in DNSResult.
type DNSPair struct {
	RequestRecord  uint64 `json:"request_record"`
	ResponseRecord uint64 `json:"response_record"`
	Elapsed        uint64 `json:"elapsed"`
}

type DNSPercentile struct {
	Percentile int `json:"percentile"`
	Rank       int `json:"rank"`
	DNSPair
}

// The entire JSON surface is safe to forward: no source path, wall clock,
// private matching operands, DNS message, or packet-inventory DTO is embedded.
type DNSResult struct {
	View                     string          `json:"view"`
	Status                   string          `json:"status"`
	Scope                    string          `json:"scope"`
	PCAPSHA256               string          `json:"pcap_sha256"`
	CaptureRecords           uint64          `json:"capture_records"`
	RequestRecords           uint64          `json:"request_records"`
	ResponseRecords          uint64          `json:"response_records"`
	UniquePairs              uint64          `json:"unique_pairs"`
	UnansweredRequestCount   uint64          `json:"unanswered_request_count"`
	UnansweredRequestRecords []uint64        `json:"unanswered_request_records"`
	OrphanResponses          uint64          `json:"orphan_responses"`
	AmbiguousRequests        uint64          `json:"ambiguous_requests"`
	AmbiguousResponses       uint64          `json:"ambiguous_responses"`
	InvalidTimePairs         uint64          `json:"invalid_time_pairs"`
	UnsupportedDNSRecords    uint64          `json:"unsupported_dns_records"`
	PercentileRule           string          `json:"percentile_rule"`
	Unit                     string          `json:"unit"`
	Percentiles              []DNSPercentile `json:"percentiles"`
	Members                  []DNSPair       `json:"members"`
	SelectedPairs            []DNSPair       `json:"selected_pairs"`
	PairRosterSHA256         string          `json:"pair_roster_sha256"`
	sourceIdentity           filegeneration.Identity
	sourcePath               string
	payloadHash              [sha256.Size]byte
}

func (r DNSResult) SourceVersionToken() string { return r.sourceIdentity.CacheToken() }
func (r DNSResult) ValidateCurrentSource() error {
	body, err := json.Marshal(r)
	if err != nil || !r.sourceIdentity.Initialized() || sha256.Sum256(body) != r.payloadHash {
		return errors.New("pcap_dns_unbound_or_changed_payload")
	}
	identity, err := filegeneration.FromPath(r.sourcePath)
	if err != nil || !r.sourceIdentity.SameVersion(identity) {
		return errors.New("pcap_dns_source_changed_or_unavailable")
	}
	return nil
}

// Bound analysis state, independently of preview size. Never evict a pending
// query (which would turn later ambiguous matches into falsely unique ones).
const maxDNSOperands = 65536

var errDNSBudget = errors.New("pcap_dns_operand_budget_exceeded")

type dnsKey struct {
	flow             flowKey
	clientDirection  int
	id, qtype, class uint16
	opcode           uint8
	name             string // lower-case ASCII DNS wire labels incl. lengths; local only
}

// Only a complete, single, uncompressed question in a complete bounded UDP
// datagram is eligible. Do not guess names from printable bytes, follow
// pointer chains, concatenate labels, or inspect answer/resource data.
func dnsQuestion(msg []byte) (key dnsKey, response bool, ok bool) {
	if len(msg) < 12 || binary.BigEndian.Uint16(msg[4:6]) != 1 {
		return
	}
	flags := binary.BigEndian.Uint16(msg[2:4])
	key.id, key.opcode = binary.BigEndian.Uint16(msg[:2]), uint8(flags>>11&15)
	response = flags&0x8000 != 0
	var labels [255]byte
	j := 12
	for {
		if j >= len(msg) || j-12 >= len(labels) {
			return
		}
		n := int(msg[j])
		labels[j-12] = byte(n)
		j++
		if n == 0 {
			break
		}
		if n > 63 || n > len(msg)-j || j-12+n >= len(labels) {
			return
		}
		for _, c := range msg[j : j+n] {
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			labels[j-12] = c
			j++
		}
	}
	if len(msg)-j < 4 {
		return
	}
	key.name, key.qtype, key.class = string(labels[:j-12]), binary.BigEndian.Uint16(msg[j:j+2]), binary.BigEndian.Uint16(msg[j+2:j+4])
	return key, response, true
}

type dnsObservation struct{ record, tick uint64 }
type dnsPending struct {
	queries []dnsObservation
	// Once overlapping requests have observed a reply, another reply can
	// still belong to that set. Do not recycle the key into a false match.
	ambiguous bool
}
type dnsCollector struct {
	out     DNSResult
	pending map[dnsKey]*dnsPending
	pairs   []DNSPair
}

func (c *dnsCollector) consume(p Packet, d packetDomain, transport transportView, scale uint32) error {
	udp := transport.prefix
	if p.IPProtocol == nil || *p.IPProtocol != 17 || p.SourcePort == nil || p.DestinationPort == nil ||
		(*p.SourcePort != 53 && *p.DestinationPort != 53) {
		return nil
	}
	if len(udp) < 8 {
		c.out.UnsupportedDNSRecords++
		return nil
	}
	n := int(binary.BigEndian.Uint16(udp[4:6]))
	if n < 8 || n > len(udp) {
		c.out.UnsupportedDNSRecords++
		return nil
	}
	key, response, ok := dnsQuestion(udp[8:n])
	if !ok {
		c.out.UnsupportedDNSRecords++
		return nil
	}
	flow, dir, reason := packetFlowKey(p, d)
	// A classic capture with no per-record interface index does not prove
	// that identical reversed tuples were seen on the same interface.
	if reason != "" || dir == 0 || !flow.interfaceKnown {
		c.out.UnsupportedDNSRecords++
		return nil
	}
	if response {
		dir = -dir
	}
	key.flow, key.clientDirection = flow, dir
	if c.out.RequestRecords+c.out.ResponseRecords >= maxDNSOperands {
		return errDNSBudget
	}
	op := dnsObservation{p.Ordinal, uint64(p.Timestamp.Seconds)*uint64(scale) + uint64(p.Timestamp.Fraction)}
	old := c.pending[key]
	if !response {
		c.out.RequestRecords++
		if old == nil {
			old = &dnsPending{}
			c.pending[key] = old
		}
		if old.ambiguous {
			c.out.AmbiguousRequests++
		} else {
			old.queries = append(old.queries, op)
		}
		return nil
	}
	c.out.ResponseRecords++
	switch {
	case old == nil:
		c.out.OrphanResponses++
	case old.ambiguous || len(old.queries) != 1:
		c.out.AmbiguousResponses++
		c.out.AmbiguousRequests += uint64(len(old.queries))
		old.queries, old.ambiguous = nil, true
	default:
		q := old.queries[0]
		delete(c.pending, key)
		if op.tick < q.tick {
			c.out.InvalidTimePairs++
		} else {
			c.pairs = append(c.pairs, DNSPair{q.record, op.record, op.tick - q.tick})
		}
	}
	return nil
}

// StreamDNS scans one held classic-PCAP generation. Requested original
// response ordinals are selected from the complete eligible population,
// independently of the first-N preview. Partial scans never publish a
// complete roster, unanswered claim, percentile or source fingerprint.
func StreamDNS(ctx context.Context, path string, limit int, responseRecords []uint64) (DNSResult, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	if len(responseRecords) > MaxLimit {
		return DNSResult{}, errors.New("pcap_dns_response_selection_limit")
	}
	want := make(map[uint64]bool, len(responseRecords))
	for _, n := range responseRecords {
		if n == 0 {
			return DNSResult{}, errors.New("pcap_dns_record_numbers_are_one_based")
		}
		want[n] = true
	}
	c := dnsCollector{pending: make(map[dnsKey]*dnsPending)}
	h := sha256.New()
	inv, err := scan(ctx, path, 1, c.consume, h)
	if err != nil {
		for _, safe := range []error{context.Canceled, context.DeadlineExceeded, errDNSBudget} {
			if errors.Is(err, safe) {
				return DNSResult{}, safe
			}
		}
		return DNSResult{}, errors.New("pcap_dns_source_scan_failed")
	}
	if inv.Status != "complete" {
		return DNSResult{}, errors.New("pcap_dns_capture_incomplete")
	}
	out := c.out
	out.sourcePath, out.sourceIdentity = path, inv.sourceIdentity
	out.View, out.Status = "dns_transactions", "complete"
	out.Scope = "complete scan of eligible unfragmented UDP/53 datagrams with a recorded interface and one uncompressed question; " +
		"only uniquely matched observed endpoints yield capture-clock intervals, not server or application time; " +
		"no matching response in this scope does not establish failure; unsupported_dns_records counts only recognized candidate datagrams excluded during decoding"
	out.PCAPSHA256, out.CaptureRecords = fmt.Sprintf("%x", h.Sum(nil)), inv.PacketCount
	out.PercentileRule, out.Unit = "nearest_rank", "capture_us"
	if inv.Header.Resolution == "nanosecond" {
		out.Unit = "capture_ns"
	}
	unanswered := []uint64{}
	for _, s := range c.pending {
		for _, q := range s.queries {
			unanswered = append(unanswered, q.record)
		}
	}
	sort.Slice(unanswered, func(i, j int) bool { return unanswered[i] < unanswered[j] })
	out.UnansweredRequestCount = uint64(len(unanswered))
	out.UnansweredRequestRecords = append([]uint64{}, unanswered[:min(len(unanswered), limit)]...)
	sort.Slice(c.pairs, func(i, j int) bool { return c.pairs[i].RequestRecord < c.pairs[j].RequestRecord })
	out.UniquePairs, out.Members = uint64(len(c.pairs)), append([]DNSPair{}, c.pairs[:min(len(c.pairs), limit)]...)
	// Canonical compact JSON triples of physical ordinals and elapsed native
	// ticks. This hashes no private matching operands or request names.
	h.Reset()
	h.Write([]byte{'['})
	out.SelectedPairs = []DNSPair{}
	for i, pair := range c.pairs {
		if i > 0 {
			h.Write([]byte{','})
		}
		fmt.Fprintf(h, "[%d,%d,%d]", pair.RequestRecord, pair.ResponseRecord, pair.Elapsed)
		if want[pair.ResponseRecord] {
			out.SelectedPairs = append(out.SelectedPairs, pair)
		}
	}
	h.Write([]byte{']'})
	out.PairRosterSHA256 = fmt.Sprintf("%x", h.Sum(nil))
	sort.SliceStable(c.pairs, func(i, j int) bool { return c.pairs[i].Elapsed < c.pairs[j].Elapsed })
	out.Percentiles = []DNSPercentile{}
	if n := len(c.pairs); n != 0 {
		for _, p := range []int{0, 50, 90, 95, 99, 100} {
			rank := max(1, (n*p+99)/100)
			out.Percentiles = append(out.Percentiles, DNSPercentile{p, rank, c.pairs[rank-1]})
		}
	}
	body, err := json.Marshal(out)
	if err != nil {
		return DNSResult{}, err
	}
	out.payloadHash = sha256.Sum256(body)
	return out, nil
}
