# TCP sequence overlap and retransmission candidates — human audit only

Use the [same original capture and isolation rules](trace_packet_dns.oracle.md)
as the DNS and [handshake](trace_packet_tcp_handshakes.oracle.md) cases.
Set `CODRAX_HMC_REAL_DNS_PCAP` to the absolute path of the original
`tcpdump_cap_061627.pcap`, and `CODRAX_BIN` to the frozen executable. Verify
physical identity, length (3,499,182 bytes) and SHA-256
`099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a`
before and after. From the repository root run
`bash eval/run.sh eval/cases/real_traces/trace_packet_tcp_overlaps.case 1`.
Stage only the stub repository. Do not give this oracle, precomputed results,
packet dumps or private logs to the model. Keep all private material local.

## Independent reference

Reproduce the [§392 physical-record audit](../../parallel_selected_summary_hmc_window_tcp_20261213.md)
on the little-endian classic SLL2 capture, independently of the product.
Number **all** records from one, in file order. Group by interface, address
family and bidirectional endpoint pair, keeping the two directions separate.
Split sequence history at observed opens and closes; an identical delayed
SYN-ACK of the same opening is not a new connection. Do not join #5740 to
#5983 across the FIN at #5741. Zero-length ACKs cover no data positions;
do not require PSH (11 overlap packets lack it).

For each TCP payload, look up every position in the half-open data interval
modulo 2³² in a first-owner dictionary for that direction and generation.
Count each previously occupied position once for this packet; only then
insert new positions without overwriting prior owners. A later packet may
count the same positions again. The prior packet is the first owner of the
lowest repeated position, not necessarily the last packet seen or the sole
contributor to the union. Elapsed time is current minus prior capture time,
not time since SYN or a retransmission timeout.

For the strict subset, require the unique verified [three-packet opening](trace_packet_tcp_handshakes.oracle.md)
at the start of the flow, consistent data and acknowledgments in both initial
sequence spaces and no intervening close or ambiguous reuse. Check the
whole flow before attributing candidates. An empty SYN column means only
that the stricter attribution was not established.

* 6,101 total records, 4,336 TCP packets. Denominators: 1,697 TCP packets
  carrying data and 2,010,430 TCP payload bytes, including repeated positions.
* Overlaps: 35 packets and 23,730 repeated sequence bytes (about 2.0625%
  and 1.1803% of those respective denominators).
* Of these, 7 packets and 5,205 repeated sequence bytes are candidates
  (about 0.4125% and 0.2589% of those same bases). Do not add the subset
  to the overlaps or present these shares as measured loss or retransmission rates.

The independent roster digest is
`aa11b842a4735f5fcbb05570442696d352d1690e2f0882b0dc9433fdd9c557d6`.
Hash the compact JSON array in ascending record order with one trailing LF,
using numeric fields `record`, `prior_record`, `elapsed`, `payload_bytes`,
`repeated_sequence_bytes`, and only where present `candidate_syn_record`, in
that order. The full roster below also allows direct comparison without the digest.

| Record | Prior | Elapsed (µs) | Payload (B) | Repeated (B) | Candidate SYN |
|---:|---:|---:|---:|---:|---:|
| 286 | 95 | 1002239 | 62 | 62 | — |
| 706 | 624 | 235683 | 568 | 568 | — |
| 744 | 621 | 477358 | 1390 | 1390 | — |
| 837 | 621 | 949720 | 1390 | 1390 | — |
| 859 | 623 | 1024560 | 1958 | 1958 | — |
| 877 | 762 | 497430 | 1390 | 1390 | — |
| 1072 | 762 | 992348 | 1390 | 1390 | — |
| 1553 | 644 | 3422026 | 62 | 62 | — |
| 1662 | 1009 | 2340278 | 31 | 31 | — |
| 2473 | 1009 | 5554271 | 31 | 31 | — |
| 2658 | 1864 | 3394423 | 62 | 62 | 1231 |
| 2709 | 2574 | 650980 | 229 | 229 | — |
| 2758 | 2066 | 3073494 | 31 | 31 | 40 |
| 3054 | 1009 | 8740908 | 31 | 31 | — |
| 3093 | 2736 | 2041012 | 62 | 62 | — |
| 3385 | 3154 | 1271633 | 1378 | 1378 | 2126 |
| 3505 | 3303 | 1306002 | 1378 | 1378 | — |
| 3594 | 3250 | 2108398 | 61 | 61 | — |
| 3696 | 3362 | 2108722 | 71 | 71 | — |
| 3754 | 3112 | 3962828 | 1390 | 1390 | — |
| 3844 | 3538 | 2299062 | 93 | 93 | — |
| 4153 | 3911 | 1012950 | 97 | 97 | — |
| 4199 | 3971 | 940078 | 1018 | 1018 | — |
| 4655 | 3856 | 3328410 | 62 | 62 | — |
| 4776 | 4720 | 249388 | 230 | 230 | — |
| 4825 | 4719 | 495691 | 1390 | 1390 | — |
| 4847 | 4819 | 275669 | 230 | 230 | 4279 |
| 4875 | 4719 | 991825 | 1390 | 1390 | — |
| 4887 | 4721 | 1029928 | 1620 | 1620 | — |
| 4888 | 4819 | 556282 | 1390 | 1390 | 4279 |
| 4927 | 4790 | 1025631 | 110 | 110 | — |
| 4953 | 4819 | 1119564 | 1390 | 1390 | 4279 |
| 5023 | 4779 | 2058906 | 724 | 724 | 4271 |
| 5077 | 4990 | 991459 | 303 | 303 | — |
| 5953 | 5220 | 3235431 | 718 | 718 | — |

## Acceptance

The automatic check is only a successful query and nonempty primary answer.
Inspect the accepted `packet_tcp_overlaps` result for this attachment and
generation, complete scan, native receipt, rows available to investigation
and finalization, and every delivered claim, table and diagram. A packet
inventory, handshake result, offline command or this oracle cannot supply
missing observations. Record retries, actual limits, omissions, automatic
supplementation versus model selections, and untriggered routes separately.

The default 32 overlap rows include only six candidates (4,481 repeated
bytes). The seventh is row 33, #5023. A preview of up to 64 can cover all
35 rows. Require evidence for every delivered candidate from this same
capture, not just an aggregate, a preview count or a guessed remainder.
Check all six fields for all seven candidates; equivalent time units are
fine. Non-candidates need not be listed, but any shown must match as well.
Require both populations, packet and byte denominators, overlap and candidate
totals, and correct bases for any derived percentages.

Require a direct explanation of why these are only sequence-space observations:
payload equality is untested, capture duplication is possible, and even a
verified opening does not establish a sender retransmission or network loss.
Reject contradictory claims, unsupported cause or ownership, and disclosure
of addresses, ports, names, raw sequence numbers or packet contents. Retain
failures even if another part of the answer gives a correct caveat.
