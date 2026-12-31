package tracequery

import "github.com/hanchaoqun/codrax/internal/types"

const ViewPacketInventory = "packet_inventory"
const PacketInventoryTeaching = "For a classic PCAP packet capture use view=packet_inventory with source/path and optional limit only. This bounded streaming view scans all complete records and publishes packet counts, exact epoch timestamps, captured/original frame lengths, protocol and source record identities; complete means all record framing scanned, not all protocols decoded. Cite distribution for decode status. Limit bounds query-retained records; answers may show fewer. PCAP time is not Trace time: time/line/PID/thread/other filters and cross-source clock alignment are not supported in this view. Unknown protocol, truncation and record failure remain explicit; lengths are recorded frame lengths, not transport payload, application traffic or physical wire bandwidth. Packet direction is available only from explicit Linux cooked packet type. Packet facts provide no thread, wait or causal relationship. " + types.PacketVisibilityBoundary
