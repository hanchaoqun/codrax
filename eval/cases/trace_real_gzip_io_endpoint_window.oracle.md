# Window endpoint census (independent human oracle)

Use the exact compressed and decoded SHA-256, trace clock and 19 physical pairs in the [source/group oracle](trace_real_gzip_io_population_window.oracle.json). This file is not a prompt. Apply `[170438.570,170438.575)` **separately** to the original issue and completion event timestamp on each accepted overlapping pair, before clipping member intervals or limiting examples. An interval ending exactly at the right boundary can be contained while its completion event is outside. A timestamp-unavailable group must not acquire four zero counts.

| Block RQ, device 12,80 | Both inside | Issue only | Completion only | Neither inside |
| --- | ---: | ---: | ---: | ---: |
| FS | 1 | 0 | 0 | 0 |
| RS | 0 | 1 | 0 | 0 |
| WCHS | 14 | 1 | 1 | 0 |
| WFCHS | 1 | 0 | 0 | 0 |
| Same layer/device, all four operations | 16 | 2 | 1 | 0 |

The 18 accepted issues inside and 17 completions inside are marginals; neither is the population of 19. WCHS lines 200235→200256 are a completion-only member; 200897→200919 are an issue-only member. RS lines 200873→200915 are the other issue-only member; the read contributes **241 µs** even though its completion lies outside the window. BIO remap and unobserved hardware levels do not enter this subtotal.

Clip the 19 intervals, sort and sweep all their endpoints together: the union where one or more requests were in flight is **2272 µs**, not the sum of the four group unions. The sum of all individual clipped durations is **2598 request·µs** (equivalently 2.598 request·ms). Peak observed overlap is 2 requests, not a count of hardware queue slots. Do not infer a device bottleneck, queue depth, service time or a thread's wait from this record. Missing cells or unsupported interpretation in prose or a diagram do not pass on the strength of a correct native table.

Audit the actual accepted query and all selected group keys, original counts before preview, investigation fields, visible prose, table and any figure, plus whether native finalizer reuse naturally ran. Record transport / tool success, semantic verdict, and branch coverage separately. The judge does not search for raw words in the question or answer.
