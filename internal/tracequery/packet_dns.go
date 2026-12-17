package tracequery

const ViewPacketDNS = "packet_dns"

const PacketDNSTeaching = "For classic PCAP DNS request/reply timing use view=packet_dns with source/path and optional limit only. Match eligible UDP/53 single questions by nonzero interface index, endpoints, direction, DNS ID and question. Physical packet numbers start at 1. Elapsed uses the capture unit (capture_us or capture_ns). Only unique observed pairs enter percentiles; limit clips the pair and unanswered previews independently. Missing replies do not prove failure. No application/server time, process, Trace clock or causal inference."
