package tracequery

import "github.com/hanchaoqun/codrax/internal/types"

const ViewPacketTCPFirstByte = "packet_tcp_first_byte"

const PacketTCPFirstByteTeaching = "For TCP first data use view=packet_tcp_first_byte on classic Linux SLL2 PCAP. No target IP or Trace filters. For each eligible opening, initiator_data anchors the first captured initiator payload, not a pure ACK. first_reverse_after_initiator follows it in physical record order; reverse_stream_start is the first reverse payload at offset zero, possibly earlier, later or missing. unanchored_reverse precedes or lacks the anchor. Only later reverse records have from_initiator in time_unit (microseconds or nanoseconds); zero is a clock tie, missing is not zero. stream_offset_bytes is a position, not packet size. No request, response or application latency inference. Limit bounds shown_openings, not totals. " + types.PacketCutoffBoundary
