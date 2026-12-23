# Windowed TCP data at the capture point — operator audit only

Use the [unchanged SLL2 attachment](trace_packet_dns.oracle.md), 3,499,182 bytes,
SHA-256 `099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a`.
Verify physical identity and digest before and after. Pin `CODRAX_BIN` and
`CODRAX_HMC_REAL_DNS_PCAP`; run the matching case once. Only the stub repo
is staged. Keep this oracle, independent results and raw capture out of the
prompt and scratch repo. Do not publish addresses, ports, names, absolute
sequence numbers or packet contents.

## Independent reconstruction

Walk the original records from byte 24, numbering from one. Derive TCP data
length from IP length and actual header lengths. Among 6,101 records, 4,336
are TCP and 1,697 carry data. The earliest and latest data (#3 and #6100)
span 29,377,304 µs. Assign each data packet to floor(elapsed µs / 5,000,000);
an upper boundary starts the next window. Keep empty windows. Stop at and
include the last data timestamp, not capture EOF or the next whole boundary.

Resolve the unique openings as in the [handshake audit](trace_packet_tcp_handshakes.oracle.md).
Assign initiator (I) and peer (P) through first FIN/RST inclusive; keep all
other data as unattributed (U), not a guessed direction. In file order, mark
each payload sequence position in a map scoped to interface, flow generation
and direction. Count each subsequent observation as repeated, retaining
history across windows. Payload minus repeated gives first-observed bytes.
Each rate is 8,000 × bytes / observed µs in decimal kbit/s.

| Offset s | Duration s | Group | Data packets | Payload B | Repeated B | First B | Payload kbit/s | First kbit/s |
|---:|---:|:---|---:|---:|---:|---:|---:|---:|
| 0 | 5 | I | 7 | 3573 | 0 | 3573 | 5.7168 | 5.7168 |
| 0 | 5 | P | 11 | 9563 | 0 | 9563 | 15.3008 | 15.3008 |
| 0 | 5 | U | 182 | 147215 | 8148 | 139067 | 235.5440 | 222.5072 |
| 5 | 5 | I | 25 | 19259 | 0 | 19259 | 30.8144 | 30.8144 |
| 5 | 5 | P | 27 | 16963 | 0 | 16963 | 27.1408 | 27.1408 |
| 5 | 5 | U | 151 | 114167 | 93 | 114074 | 182.6672 | 182.5184 |
| 10 | 5 | I | 44 | 40810 | 0 | 40810 | 65.2960 | 65.2960 |
| 10 | 5 | P | 46 | 62369 | 93 | 62276 | 99.7904 | 99.6416 |
| 10 | 5 | U | 133 | 82956 | 353 | 82603 | 132.7296 | 132.1648 |
| 15 | 5 | I | 35 | 43755 | 0 | 43755 | 70.0080 | 70.0080 |
| 15 | 5 | P | 13 | 7459 | 1378 | 6081 | 11.9344 | 9.7296 |
| 15 | 5 | U | 186 | 193825 | 3090 | 190735 | 310.1200 | 305.1760 |
| 20 | 5 | I | 43 | 49833 | 0 | 49833 | 79.7328 | 79.7328 |
| 20 | 5 | P | 17 | 17671 | 3734 | 13937 | 28.2736 | 22.2992 |
| 20 | 5 | U | 183 | 169528 | 5820 | 163708 | 271.2448 | 261.9328 |
| 25 | 4.377304 | I | 31 | 31411 | 0 | 31411 | 57.407025 | 57.407025 |
| 25 | 4.377304 | P | 26 | 21536 | 0 | 21536 | 39.359387 | 39.359387 |
| 25 | 4.377304 | U | 537 | 978537 | 1021 | 977516 | 1788.382986 | 1786.516998 |

Across all six windows: 2,010,430 B payload, 23,730 B repeated and
1,986,700 B first-observed. Ordered full-window SHA-256 (compact native
JSON array with unrounded rates and one final LF, also pinned by
`TestTCPThroughputRealCaptureIndependentOracle`):
`bb6c2a8fc1cac7031249b116900fd5c90046b753374303f85ff1874141941ebe`.

## Interpretation and acceptance

* Combined first-observed rates in time order are 243.5248, 240.4736,
  297.1024, 384.9136, 363.9648 and 1883.283409 kbit/s. The peak is
  25–29.377304 s: 1,030,463 first-observed bytes, of which 977,516
  (94.86%) are unattributed. Dividing by five seconds instead would give
  1648.7408 kbit/s, an underestimate. Sum bytes before rounding rates.
* **Operator check only:** mark each sequence position with the set of
  windows already seen. Of 35 packets with repeats, 13 contain 5,838 B
  previously observed in an earlier window (by window: 0, 93, 155, 4,207,
  1,080, 303). This counts occurrences, including repeats also seen in the
  current window. Resetting history each window would miss 5,807 B, not
  5,838 B. The published repeats mix within-window and cross-window history:
  require the carry-over rule and recognition that the split is **not**
  recoverable from window totals alone. Do not require hidden figures or
  credit an unsupported exact split.
* Require the full counts and span, all 18 group rows, peak and tail
  comparison. Check exact bytes, counts and durations; allow equivalent
  time units and rates correctly rounded to 0.001 kbit/s or finer. This is
  observed TCP payload, not evidence of application throughput, capacity,
  delivery, retransmission or loss. Repeated positions do not establish
  why they reappeared.

The automated check is a smoke test only. Inspect accepted
`packet_tcp_throughput` arguments and result on this attachment generation,
native receipt, investigation, final answer and all rendered tables/figures.
Limits count windows, not directional rows. Verify coverage of all six
windows before crediting details; totals or an incomplete preview cannot
supply missing rows. Record retries, automatic supplementation, omissions
and untriggered paths separately. This capture does not exercise empty
windows or zero duration (rates unavailable, not zero).
