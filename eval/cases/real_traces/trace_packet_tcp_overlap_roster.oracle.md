# Complete TCP overlap roster — human audit

Use the original attachment, isolation, field definitions, denominators, counts,
independent digest and all 35 tuples in the [overlap oracle](trace_packet_tcp_overlaps.oracle.md).
Run the sibling `trace_packet_tcp_overlap_roster.case` once. Do not pass the oracle to the model.

Require a successful native scan and **all** tuples once each in ascending
physical order, with no opening attribution outside the seven candidates.
Verify counts and repeated bytes separately for the population and its
subset. Inspect both the primary answer and rendered tables. Sequence reuse
does not establish payload equality, actual retransmission or loss. No
addresses, ports, domain names, raw sequence numbers or payloads.

Report segmentation separately: trace the same published view and row IDs
through investigation submission, accepted disjoint segments, actual
finalizer input and rendered output. No segment may exceed the per-reference
limit. A complete table via another route is not a segmented handoff.
Preserve untriggered paths, truncation, rejected attempts and omissions.
