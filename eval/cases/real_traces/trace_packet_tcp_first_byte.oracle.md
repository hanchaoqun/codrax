# TCP data after a unique opening — operator audit only

Use the [unchanged SLL2 capture](trace_packet_dns.oracle.md), SHA-256
`099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a`,
checking before and after. Keep raw capture, independent results and oracle
outside the scratch repository and prompts. Pin CODRAX_BIN and
CODRAX_HMC_REAL_DNS_PCAP, run the matching case once. A successful tool
call and non-empty answer alone are not acceptance.

Independently walk records from byte 24 (one-based ordinals). Scope each
bidirectional tuple to its interface and unique SYN, matching SYN-ACK and
third ACK. Resolve reuse before counting. Within each eligible opening in
file order, stop at its close (inclusive) or capture end. Mark the first
initiator payload, first peer payload after it, and first peer data at
relative sequence offset 0 (relative to peer SYN + 1). A peer that spoke
before the anchor is unanchored; never turn its earlier start or a duplicate
into the start of a reply. Compare physical record numbers, not equal ticks.
Subtract the initiator timestamp in integer native units only for anchored
points. Keep zero distinct from unavailable.

Independent §393 scan, 23 rows in SYN order, also pinned by
TestTCPFirstByteRealCaptureIndependentOracle. Of 6,101 records, 4,336 TCP,
1,697 with data; 23 triples, 0 excluded, 23 eligible. All 23 have initiator
data (offset 0), 21 have a subsequent peer payload and 21 an anchored peer
stream start: 20 same record, 1 different, 2 missing. All exceptions:

| SYN | Initiator data | First reverse (offset B) | Reverse start (offset B) | Elapsed ms respectively | Close if missing |
|---:|---:|---|---|---|---|
| 1259 | 1566 | 1570 (2780) | 1571 (0) | 12.174 / 12.174 | — |
| 2194 | 2545 | missing | missing | unknown / unknown | 2553 |
| 4218 | 4681 | missing | missing | unknown / unknown | 4686 |

Check accepted attached generation and `packet_tcp_first_byte` call,
full population before preview, retained coverage and member addresses
(6, 13, 16 zero-based on the full roster), investigation, answer and all
rendered tables/diagrams. No extrapolation from a prefix. No PSH, same-way
ACK or unscoped packet inventory substitute. No application response,
timeout, causal, packet loss or RTT inference; never expose addresses,
ports, names, absolute sequence numbers or packet contents. Record retries,
scope gaps, missing execution and untriggered paths separately.
