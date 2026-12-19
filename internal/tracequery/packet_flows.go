package tracequery

const ViewPacketFlows = "packet_flows"

const PacketFlowsTeaching = "For classic PCAP use view=packet_flows. For one IP set packet_target_ip to the exact address: source OR destination, once per record. Omit only for all traffic. Report matches separately from definite misses and undecodable addresses; zero matches never falls back to all traffic. Group matching TCP/UDP records before previewing by captured frame bytes (limit); missing ports or fragments stay ungrouped. Identity includes source generation, link/interface/VLAN, IP family, protocol and canonical endpoint pair. A-to-B/B-to-A/same-endpoint are independent from Linux incoming/outgoing. Exceeding 4096 groups or malformed input gives partial facts, not a census or global Top N. Captured/original frame bytes are not payload. Native epoch bounds are not latency. No session, process, causality, Trace time/line/thread filters or clock alignment."

// IsPacketView is an exact operation-family contract, never a filename or
// request-text heuristic. Packet observations cannot inherit Trace coordinates.
func IsPacketView(view string) bool {
	switch CanonicalViewName(view) {
	case ViewPacketInventory, ViewPacketFlows, ViewPacketDNS, ViewPacketTCPHandshakes, ViewPacketTCPOverlaps, ViewPacketTCPFirstByte, ViewPacketTCPThroughput:
		return true
	}
	return false
}
