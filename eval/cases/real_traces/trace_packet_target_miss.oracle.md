# Explicit IP selection — human audit only

Use the [same unmodified capture and isolation rules](trace_packet_dns.oracle.md)
as the DNS audit. Pin SHA-256
`099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a`
before and after. With `CODRAX_HMC_REAL_DNS_PCAP` set to its absolute path
and `CODRAX_BIN` set to the frozen executable, run
`bash eval/run.sh eval/cases/real_traces/trace_packet_target_miss.case 1`.
Keep the oracle, independent output and private capture outside the model's
scratch repository. Do not publish other addresses, domain names or payload.

## Independent reference

Walk little-endian classic PCAP records from offset 24. Read the 16-byte
record header and advance by its captured length after checking record
boundaries. This fixture has link type 276 (20-byte SLL2); all 6,101
records carry IPv4. Check the network protocol, IP version, header length
and address availability. Compare each source or destination at IP offsets
12 and 16 to the four bytes `c0 00 02 fd`, counting each record at most
once. The walk ends exactly at 3,499,182 bytes. No preview or tool-derived
list is an independent oracle.

- Scanned 6,101 = 0 matches + 6,101 definite nonmatches + 0 unresolved.
- 0 matching TCP/UDP endpoint groups. This is not an empty file, a sample
  of unrelated groups, or proof of network absence outside the observation.

## Acceptance

The automatic checks only establish a successful tool call and a nonempty
answer. Inspect the accepted arguments (`view=packet_flows` with explicit
`packet_target_ip=192.0.2.253` on the attached generation), completed
original scan, scoped native summary, investigation, final text and any
tables or diagrams. Require all counts and their scopes. No full-capture
fallback, partial prefix, unrelated successful call, inventory preview,
filtering displayed rows or guessed absence qualifies. Do not infer process,
timing, connection or causal ownership. Record automatic supplementation,
retries, missing or untriggered routes and any contradictions separately;
retain failed runs even if later corrected.
