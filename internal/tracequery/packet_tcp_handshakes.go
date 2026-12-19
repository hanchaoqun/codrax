package tracequery

const ViewPacketTCPHandshakes = "packet_tcp_handshakes"

const PacketTCPHandshakesTeaching = "For observed TCP three-way handshakes use view=packet_tcp_handshakes on a classic Linux SLL2 PCAP with source/path and optional limit only. Count only complete SYN, reverse SYN-ACK and final ACK triples with matching interface, flow, sequence and acknowledgment numbers. Physical records start at 1. Raw ticks use time_unit (microseconds or nanoseconds); quote each table's labeled units for both legs and the total. The first leg alone is not a complete handshake. Limit bounds query retention (shown_triples), not the count. Tool text and answers may show fewer rows. No target IP, Trace filters, application latency or causal inference. No attribution to a link or host. Missing triples do not prove failed connections or absence of other packet types."
