# Attached TCP three-way handshakes — human audit only

Use the [same original capture and isolation rules](trace_packet_dns.oracle.md)
as the DNS audit. Verify physical identity, size (3,499,182 bytes) and SHA-256
`099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a`
before and after. Set `CODRAX_HMC_REAL_DNS_PCAP` to the absolute path of
`tcpdump_cap_061627.pcap` and `CODRAX_BIN` to the frozen executable. Run
`bash eval/run.sh eval/cases/real_traces/trace_packet_tcp_handshakes.case 1`
from the project root. Stage only the stub repository. Keep this oracle and
independent results out of the request and scratch repository. Attach the
original file, not a dump or report. Keep private logs local.

## Independent checks

Reproduce the [three-packet audit](../../parallel_selected_summary_hmc_relation_registration_tcp_20261204.md)
from the little-endian classic SLL2 capture. Number all physical records from
one. Group TCP records by interface and bidirectional IP/port pair. Require
a single initiating SYN, reverse SYN-ACK and forward ACK in consecutive
positions **within that flow**, not necessarily in the file. Require complete
headers, nondecreasing timestamps, no FIN or RST in the triple and no data
in the first two packets. For initial sequence numbers C and S, check that
the SYN-ACK acknowledges C+1 and the third packet has sequence C+1 and
acknowledgment S+1 (modulo 2³²). Check the entire flow for reuse before counting.
Eight qualifying flows repeat the same SYN-ACK after completion; neither
double-count nor discard those handshakes.

* 6,101 physical records; 23 qualifying complete handshakes. In ascending
  SYN record order, SHA-256 of the compact JSON array of
  `[SYN record, SYN-ACK record, third ACK record, first leg µs, total µs]`
  rows, with no trailing newline:
  `f71a80622cec6d4e924d09abe17077b3f5545209d7b68d16692c33ad98d140b6`.
* First qualifying SYN #40, SYN-ACK #41, third ACK #208. Record headers
  start at byte offsets 37,936, 38,032 and 115,120. The first interval is
  4,051 µs (4.051 ms); the second is longer at 1,005,528 µs (1,005.528 ms).
  Total SYN to third ACK: 1,009,579 µs (1,009.579 ms).

## Acceptance

Automatic checks establish only a successful query and nonempty primary
answer. Inspect the accepted `packet_tcp_handshakes` query on this attachment
and generation, complete scan, native receipt, investigation and finalization
inputs, and all delivered text, tables and diagrams. Inventory, endpoint
grouping, two-packet timing or an offline report cannot substitute for the
native result. Record retries, automatic supplementation versus model choice,
omissions and untriggered routes separately. Preserve failed runs and
contradictions even if a later caveat is correct.

Require both counts with their distinct scopes, all three packet numbers,
both intervals, their comparison and the total. Accept equivalent units.
Do not confuse preview length with the full count or the first interval
with the entire handshake. Require separate answers to both inference
questions: capture-point intervals cannot isolate server processing time;
an unobserved or ineligible triple does not prove a failed connection.
Neither record count nor preview omissions supply a failure denominator.
Reject claims of application latency, process or scheduler ownership, and
disclosure of addresses, domain names or packet contents.
