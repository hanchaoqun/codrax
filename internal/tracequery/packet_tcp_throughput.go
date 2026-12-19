package tracequery

const ViewPacketTCPThroughput = "packet_tcp_throughput"

const PacketTCPThroughputTeaching = "For TCP payload volume and rates use view=packet_tcp_throughput on classic Linux SLL2 PCAP with source/path and optional window count limit only. From earliest data, five-second buckets include empty windows; observed_duration ends at final data. Divide by observed duration, not nominal width; zero duration means null rates. Initiator, peer and unattributed partition each window. Distinct sequence bytes count first observations across windows. Not app throughput, link capacity, delivery or retransmission proof."
