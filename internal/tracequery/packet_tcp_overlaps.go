package tracequery

const ViewPacketTCPOverlaps = "packet_tcp_overlaps"

const PacketTCPOverlapsTeaching = "For TCP sequence overlap and retransmission candidates use view=packet_tcp_overlaps on classic Linux SLL2 PCAP with source/path and optional limit. No target IP or Trace filters. Each data packet counts sequence bytes already covered by earlier data in the same flow, direction and interface, split at observed opens and closes. Only overlaps with candidate_syn_record (unique verified opening) are retransmission candidates, a subset, not proof of retransmission or packet loss. Capture duplication is possible; neither payload equality nor peer receipt is established. Physical records start at 1. prior_record first covered the lowest repeated position; elapsed uses time_unit (microseconds or nanoseconds), not RTT. Limit bounds shown_overlaps, not totals; tool text and answers may show fewer rows."
