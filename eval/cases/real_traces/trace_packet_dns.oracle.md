# Attached DNS timing — human audit only

Keep this file and all independent results out of the model request and
scratch repository. Use the unmodified reference fixture
`HarmonyOS_PerfMcpServer-main/tests/fixtures/video_douyin_hcodec/tcpdump_cap_061627.pcap`
(classic SLL2, 3,499,182 bytes, SHA-256
`099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a`).
Check physical identity and digest before and after. Set
`CODRAX_HMC_REAL_DNS_PCAP` to its absolute local path and `CODRAX_BIN` to the
frozen executable. From the project root, run
`bash eval/run.sh eval/cases/real_traces/trace_packet_dns.case 1`. Only the stub repository
is staged. Use the original file attachment, not stdin, a copied capture, a
packet dump, a saved answer or a precomputed report. Keep private logs local;
do not publish addresses, names, payloads or raw capture material.

## Independent checks

Reproduce the [physical pairing audit](../../parallel_selected_summary_hmc_endpoint_pcap_20261203.md)
from original record order, numbering all records from one. Match eligible
single-question UDP DNS requests and responses by interface and network
domain, reversed endpoints, transaction, operation and question identity.
An ID alone is not unique here. Do not use the model's result, a preview,
or the offline product command as ground truth.

* 6,101 records; 228 eligible requests, 226 replies and 226 unique pairs.
  SHA-256 of the compact JSON array of [request record, response record,
  elapsed microseconds] triples in request order, without a trailing newline:
  `f3fe7162972b7bd50b3d6233f4553643e77b2b0c373fc0a40207fad2956c9a77`.
* Nearest-rank P95 over all matched pairs: rank 215 of 226, request #4085
  and response #4093, 31,360 µs (31.360 ms). Their record headers start at
  byte offsets 1,833,804 and 1,837,766. This is a measured capture interval,
  not an interpolated value, server service time or application latency.
* Two requests (#6091 and #6094) have no matched reply in the observed
  population. This proves neither failure, timeout or loss nor success.
  A matched reply alone does not prove successful name resolution either.

## Acceptance

The automatic check only establishes a successful query and nonempty
primary answer. Inspect the actual accepted query arguments and result
for `packet_dns` on this attachment and generation. An inventory, endpoint
grouping or header preview is not this result. Audit the native receipt,
what reached investigation and finalization, and every delivered claim
(including tables and diagrams). Record routing, retries and omissions.
Do not prescribe a tool order. Separate automatic supplementation from a
model-initiated selection; mark any unexercised route NOT_TRIGGERED.

Require the counts, P95 with its two original packet numbers, both unmatched
request numbers and a justified answer about failure. Accept equivalent
units. If a preview omits an ordinal, check for another actual same-source
observation before crediting it; do not fill gaps from this oracle or mark a
partial answer complete. Reject disclosure of private fields, confusing
preview size with totals, or inferring process, scheduler or causal ownership.
Preserve contradictory claims and failed runs even if a later caveat is correct.
