package tracequery

import (
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Published measurement families, not a promise that every input carries them.
// Paths are checked against the corresponding serialized output type.
func capabilityMetricDescriptors() []MetricCapability {
	o := func(section, fields, unit, caliber string) CapabilityOutput {
		return CapabilityOutput{section, strings.Fields(fields), unit, caliber}
	}
	r := func(all string, alternatives [][]string, optional, conditions string) CapabilityRequirements {
		return CapabilityRequirements{strings.Fields(all), alternatives, strings.Fields(optional), []string{conditions}}
	}
	m := func(id, summary string, outputs []CapabilityOutput, requirements CapabilityRequirements, limit string) MetricCapability {
		return MetricCapability{ID: id, Summary: summary, Outputs: outputs, Requirements: requirements, Limitations: []string{limit}}
	}
	metrics := []MetricCapability{
		m(ViewPacketTCPHandshakes, "Observed TCP three-way handshake intervals and complete triple count.", []CapabilityOutput{
			o(ViewPacketTCPHandshakes, "packet_count triple_count shown_triples omitted_triples", "count", "all capture records vs accepted triples; shown_triples counts query-retained triples, not rows displayed in an answer; retained plus omitted equals triple_count"),
			o(ViewPacketTCPHandshakes, "source_bytes", "bytes", "original capture file size, not the sum of TCP data lengths"),
			o(ViewPacketTCPHandshakes, "source_sha256 ordered_triplets_sha256", "identity", "original capture and complete ordered triple roster before preview"),
			o(ViewPacketTCPHandshakes+".members", "syn_record syn_ack_record third_ack_record", "record number", "one-based physical record numbers ordered by opening SYN"),
			o(ViewPacketTCPHandshakes+".members", "syn_to_syn_ack syn_ack_to_third_ack syn_to_third_ack", "microseconds or nanoseconds", "two consecutive intervals and their total at one capture point; see packet_tcp_handshakes.time_unit"),
		}, r("", nil, "", "Complete classic Linux SLL2 PCAP scan with explicit nonzero interfaces. Single initial SYN and consecutive matching packets within each TCP flow; no ambiguous tuple reuse."), PacketTCPHandshakesTeaching),
		m(ViewPacketTCPOverlaps, "TCP data sequence-space overlap and candidate counts.", []CapabilityOutput{
			o(ViewPacketTCPOverlaps, "packet_count tcp_packets data_packets overlap_packets retransmission_candidate_packets", "packets", "nested capture populations, not additive; candidate status requires a unique opening"),
			o(ViewPacketTCPOverlaps, "shown_overlaps omitted_overlaps", "packets", "query-retained and omitted overlap packets partition overlap_packets before answer display"),
			o(ViewPacketTCPOverlaps, "data_bytes repeated_sequence_bytes candidate_repeated_sequence_bytes", "bytes", "payload and repeated sequence positions counted per packet against the prior union; candidate bytes are a subset of repeated bytes"),
			o(ViewPacketTCPOverlaps, "source_bytes", "bytes", "original capture file size"),
			o(ViewPacketTCPOverlaps, "source_sha256 ordered_overlaps_sha256", "identity", "original capture and ordered overlap roster before preview"),
			o(ViewPacketTCPOverlaps+".members", "record prior_record candidate_syn_record", "record number", "one-based physical records ordered by current record; optional opening SYN only for candidates"),
			o(ViewPacketTCPOverlaps+".members", "payload_bytes repeated_sequence_bytes", "bytes", "current payload and positions repeated against all earlier data in the same direction and connection scope"),
			o(ViewPacketTCPOverlaps+".members", "elapsed", "microseconds or nanoseconds", "capture interval since the first owner of the lowest repeated position; see packet_tcp_overlaps.time_unit"),
		}, r("", nil, "", "Complete classic Linux SLL2 PCAP scan with explicit nonzero interfaces and unambiguous sequence ranges."), PacketTCPOverlapsTeaching),
		m(ViewPacketTCPThroughput, "Five-second windows from earliest TCP data, last window ending on final data.", []CapabilityOutput{
			o(ViewPacketTCPThroughput, "packet_count tcp_packets data_packets", "packets", "all records, TCP, and TCP data respectively; nested populations"),
			o(ViewPacketTCPThroughput, "data_bytes repeated_sequence_bytes distinct_sequence_bytes", "bytes", "payload with repeats, repeated positions and first observations over the full scan"),
			o(ViewPacketTCPThroughput, "window_width observed_span", "microseconds or nanoseconds", "nominal width versus first-to-last data span in time_unit"),
			o(ViewPacketTCPThroughput, "window_count shown_windows omitted_windows", "windows", "all slots including empty ones, retained prefix and omitted suffix"),
			o(ViewPacketTCPThroughput, "source_bytes", "bytes", "original capture size"),
			o(ViewPacketTCPThroughput, "source_sha256 ordered_windows_sha256", "identity", "original capture and ordered windows before preview"),
			o(ViewPacketTCPThroughput+".members", "start_offset observed_duration", "microseconds or nanoseconds", "offset from first TCP data and actual rate denominator in time_unit; boundary packets start the next window"),
			o(ViewPacketTCPThroughput+".members.initiator", "data_packets", "packets", "data in this direction assigned to a unique opening"),
			o(ViewPacketTCPThroughput+".members.initiator", "data_bytes repeated_sequence_bytes distinct_sequence_bytes", "bytes", "payload partitioned by prior sequence coverage including earlier windows"),
			o(ViewPacketTCPThroughput+".members.initiator", "payload_kbps distinct_kbps", "kbit/s", "decimal payload and first-observation rates; null when duration is zero"),
			o(ViewPacketTCPThroughput+".members.peer", "data_packets", "packets", "data in this direction assigned to a unique opening"),
			o(ViewPacketTCPThroughput+".members.peer", "data_bytes repeated_sequence_bytes distinct_sequence_bytes", "bytes", "payload partitioned by prior sequence coverage including earlier windows"),
			o(ViewPacketTCPThroughput+".members.peer", "payload_kbps distinct_kbps", "kbit/s", "decimal payload and first-observation rates; null when duration is zero"),
			o(ViewPacketTCPThroughput+".members.unattributed", "data_packets", "packets", "data without a proven opening direction"),
			o(ViewPacketTCPThroughput+".members.unattributed", "data_bytes repeated_sequence_bytes distinct_sequence_bytes", "bytes", "payload partitioned by prior sequence coverage including earlier windows"),
			o(ViewPacketTCPThroughput+".members.unattributed", "payload_kbps distinct_kbps", "kbit/s", "decimal payload and first-observation rates; null when duration is zero"),
		}, r("", nil, "", "Complete classic Linux SLL2 PCAP scan; explicit nonzero interfaces and unambiguous sequence ranges."), PacketTCPThroughputTeaching),
		m(ViewPacketTCPFirstByte, "Observed TCP first data and reverse stream position zero per eligible opening.", []CapabilityOutput{
			o(ViewPacketTCPFirstByte, "packet_count tcp_packets data_packets", "packets", "nested capture populations, not additive"),
			o(ViewPacketTCPFirstByte, "triple_count excluded_triples eligible_openings", "openings", "observed triples partition into excluded and eligible openings"),
			o(ViewPacketTCPFirstByte, "with_initiator_data with_reverse_after_initiator with_reverse_stream_start_after_initiator stream_start_in_later_record", "openings", "nested evidence counts; later means offset zero first appears after the first reverse data following the anchor"),
			o(ViewPacketTCPFirstByte, "shown_openings omitted_openings", "openings", "retained plus omitted equals eligible_openings before answer display"),
			o(ViewPacketTCPFirstByte, "source_bytes", "bytes", "original capture file size"),
			o(ViewPacketTCPFirstByte, "source_sha256 ordered_openings_sha256", "identity", "original capture and complete ordered eligible roster before preview"),
			o(ViewPacketTCPFirstByte+".members", "syn_record syn_ack_record third_ack_record close_record", "record number", "one-based physical records ordered by opening SYN; optional first FIN or RST"),
			o(ViewPacketTCPFirstByte+".members.initiator_data", "record stream_offset_bytes", "record number / bytes", "first captured initiator data, not necessarily offset zero"),
			o(ViewPacketTCPFirstByte+".members.unanchored_reverse", "record stream_offset_bytes", "record number / bytes", "first reverse data before or without the initiator anchor; no elapsed interval"),
			o(ViewPacketTCPFirstByte+".members.first_reverse_after_initiator", "record stream_offset_bytes", "record number / bytes", "first reverse data following the anchor in capture order, regardless of offset"),
			o(ViewPacketTCPFirstByte+".members.reverse_stream_start", "record stream_offset_bytes", "record number / bytes", "first observed reverse data at offset zero, even before the anchor"),
			o(ViewPacketTCPFirstByte+".members.first_reverse_after_initiator", "from_initiator", "microseconds or nanoseconds", "interval since initiator_data in time_unit; a clock tie measures zero"),
			o(ViewPacketTCPFirstByte+".members.reverse_stream_start", "from_initiator", "microseconds or nanoseconds", "interval in time_unit only if first observed after initiator_data"),
		}, r("", nil, "", "Complete classic Linux SLL2 PCAP scan, explicit nonzero interfaces, unique opening with no prior tuple traffic and consistent sequence spaces. Stop at first FIN (including data) or RST."), PacketTCPFirstByteTeaching),
		m(ViewPacketDNS, "Observed UDP DNS request/reply timing and coverage.", []CapabilityOutput{
			o("packet_dns", "capture_records request_records response_records unique_pairs unanswered_request_count orphan_responses", "count", "all capture records vs eligible endpoints; one pair accounts for one request and one response"),
			o("packet_dns", "ambiguous_requests ambiguous_responses invalid_time_pairs unsupported_dns_records", "count", "ambiguous endpoints, clock-reversed pairs and recognized but unsupported records have no measured interval"),
			o("packet_dns", "pcap_sha256 pair_roster_sha256", "identity", "original capture and complete ordered pair roster before preview"),
			o("packet_dns", "unanswered_request_records", "record number", "bounded request preview with no matched response in scope"),
			o("packet_dns.members", "request_record response_record elapsed", "record numbers / capture_us or capture_ns", "pairs in request order; native unit is packet_dns.unit, not Trace seconds"),
			o("packet_dns.percentiles", "percentile rank request_record response_record elapsed", "percent / rank / record numbers / native ticks", "nearest rank over all unique pairs; actual witnesses, not additional pairs; empty if none"),
		}, r("", nil, "", "Complete classic PCAP scan, recorded interface, unfragmented UDP/53 and a single uncompressed question. Unsupported observations cannot prove absence."), PacketDNSTeaching),
		m(ViewPacketFlows, "Observed TCP/UDP endpoint groups and directional recorded frame accounting.", []CapabilityOutput{
			o("packet_flows", "packet_count grouped_packets ungrouped_packets truncated_packets out_of_order_packets", "count", "all records or exact IP matches only; grouped and ungrouped partition that scope, not connections. Check status before using totals"),
			o("packet_flows.target", "ip", "address", "only present with packet_target_ip; exact source or destination, including IP family"),
			o("packet_flows.target", "scanned_packets nonmatching_packets unresolved_packets", "count", "scanned = packet_count + nonmatching + unresolved. Unknown addresses are neither matches nor definite misses. Frame lengths and observation times cover matches only"),
			o("packet_flows", "flow_count tracked_flow_count omitted_tracked_flows group_limit", "count", "flow_count is present only for complete group coverage; tracked groups and preview omissions do not replace an unknown total; independent group memory cap is 4096"),
			o("packet_flows", "source_bytes captured_bytes original_bytes", "bytes", "independent file size, captured and source-reported original frame-byte sums; not payload or application bytes"),
			o("packet_flows.min_timestamp", "epoch_seconds", "epoch seconds", "earliest observed native record time, not a query start"),
			o("packet_flows.max_timestamp", "epoch_seconds", "epoch seconds", "latest observed native record time, not connection duration or a query end"),
			o("packet_flows.members", "id link_type interface_index ip_version ip_protocol protocol vlans endpoint_a endpoint_b", "identity", "bounded full-record aggregate groups; physical source generation and observation domain are part of identity; absent interface is unknown, not zero"),
			o("packet_flows.members.stats", "packets truncated_packets decoder_prefix_limited_packets", "count", "complete record population of this group, distinct capture truncation and decoder-prefix limits"),
			o("packet_flows.members.stats", "captured_bytes original_bytes", "bytes", "separate frame-byte sums for this complete group; displayed groups are not a full roster when omitted_tracked_flows is positive"),
			o("packet_flows.members.a_to_b", "packets captured_bytes original_bytes min_timestamp max_timestamp", "count/bytes/epoch seconds", "only canonical endpoint A-to-B records; zero count has unknown times; not client-to-server or Linux incoming/outgoing"),
			o("packet_flows.members.b_to_a", "packets captured_bytes original_bytes min_timestamp max_timestamp", "count/bytes/epoch seconds", "only canonical endpoint B-to-A records; absence of observations does not prove network absence"),
			o("packet_flows.members.same_endpoint", "packets captured_bytes original_bytes min_timestamp max_timestamp", "count/bytes/epoch seconds", "records with identical endpoints; never guessed into one reverse direction"),
			o("packet_flows.ungrouped", "reason stats", "classification", "disjoint reason accounting for records without a supported complete endpoint identity; never a synthetic unknown flow"),
		}, r("", nil, "", "Classic PCAP 2.4, stable read-only generation and complete framing; source/path, optional packet_target_ip and preview limit. Group memory budget and malformed tails return partial and no complete native receipt. Explicit source/epoch/interface/VLAN/IP/protocol/endpoint identity prevents cross-domain merging."), PacketFlowsTeaching),
		m(ViewPacketInventory, "Classic PCAP packet-record census and native epoch-clock observations.", []CapabilityOutput{
			o("packet_inventory", "packet_count truncated_packets out_of_order_packets", "count", "entire scanned file record population when status=complete; partial is only a valid-record prefix, not a completed census"),
			o("packet_inventory", "omitted_packets", "count", "query omissions only; limit never changes the scanned aggregate population. Tool preview and answer may show fewer records"),
			o("packet_inventory", "source_bytes captured_bytes original_bytes", "bytes", "separate file size, captured frame-byte sum and source-reported original frame-byte sum; never add these quantities or treat them as application bytes"),
			o("packet_inventory.header", "snaplen_bytes", "bytes", "capture header maximum retained packet length; not a measured packet size or bandwidth"),
			o("packet_inventory.header", "link_type link_type_word", "identifier", "decoded link type and original header word; neither is a scheduler or hardware identity"),
			o("packet_inventory.first_record_timestamp", "epoch_seconds", "epoch seconds", "exact native timestamp of first file record; absent for an empty capture"),
			o("packet_inventory.last_record_timestamp", "epoch_seconds", "epoch seconds", "exact native timestamp of last file record, which may precede earlier records; not a query endpoint"),
			o("packet_inventory.min_timestamp", "epoch_seconds", "epoch seconds", "earliest observed native record time across the scanned population, not a requested query window"),
			o("packet_inventory.max_timestamp", "epoch_seconds", "epoch seconds", "latest observed native record time across the scanned population, not capture duration or response latency"),
			o("packet_inventory.protocols", "count", "count", "complete population per decoded protocol when status=complete; unknown remains an explicit class"),
			o("packet_inventory.decode_statuses", "count", "count", "same packet population grouped independently by decoding status; do not add across classification dimensions. A complete scan does not imply all transport headers decoded"),
			o("packet_inventory.directions", "count", "count", "same packet population grouped independently by explicit Linux cooked packet type or unknown direction"),
			o("packet_inventory.members", "ordinal", "identifier", "bounded source-record preview; ordinal plus file offset identifies a record, not a thread or flow"),
			o("packet_inventory.members", "file_offset captured_bytes original_bytes", "bytes", "source-record byte coordinate and independent frame lengths; preview values do not replace complete aggregate counts"),
			o("packet_inventory.members.timestamp", "epoch_seconds", "epoch seconds", "exact decimal native timestamp; resolution is declared by packet_inventory.header.timestamp_resolution, no Trace-clock alignment implied"),
		}, r("", nil, "", "Classic PCAP 2.4 with supported magic and a stable read-only source generation. status=complete requires scanning all record framing; absent timestamps stay unknown for zero records. Only source/path and member-preview limit are accepted; no time, thread, process or line filtering."), PacketInventoryTeaching),
		m(ViewPerfSamplingTree, "Sampled prefix populations and original cohort weights.", []CapabilityOutput{
			o("perf_sampling_tree.cohorts", "sample_count total_weight stack_weight unavailable_weight", "cohort.weight_unit", "entire selected cohort, including missing or unavailable stacks; independent source/generation/event/unit denominators"),
			o("perf_sampling_tree.cohorts.nodes", "inclusive_weight self_weight percent", "cohort.weight_unit/percent", "sampled prefix and last-recorded-frame weight; percent divides original cohort total, never window milliseconds"),
			o("perf_sampling_tree.cohorts", "node_count omitted_nodes", "count", "complete prefix census and display-only omissions"),
		}, r("perf_sample", nil, "", "Exact versioned producer frames and complete source scan; legacy semicolon boundaries remain unavailable. Identity-mapped bundles only; query unaligned children separately."), PerfSamplingTreeTeaching),
		m(ViewTransactionHandoffs, "Published-source transaction-key and endpoint populations; no frame, wait or causal measurement.", []CapabilityOutput{
			o("transaction_handoffs", "total_keys omitted_keys", "count", "keys selected by an endpoint in the requested window and target versus display-only key omissions; multiplicity is assessed across the complete published source before selection"),
			o("transaction_handoffs", "window_submission_events window_consumption_events", "count", "distinct physical endpoint events of selected keys inside the window, separated by role; one consumption carrying multiple keys counts once"),
			o("transaction_handoffs.handoffs", "submission_count consumption_count", "count", "all published source endpoints for this selected key, including peers outside the query window; not the number of matched pairs"),
			o("transaction_handoffs.handoffs", "window_submissions window_consumptions", "count", "each key's own endpoint membership in the query window; shared consumption events repeat across keys and must not be summed into an event total"),
			o("transaction_handoffs.handoffs", "omitted_submissions omitted_consumptions", "count", "display-only endpoint omissions; neither uniqueness nor endpoint population changes with truncation"),
		}, r("trace_mark", nil, "", "Exact MarshRSTransactionData transactionFlag and ProcessCommandUni key-list protocols in a complete frozen identity-mapped single source. Read status: unavailable or overflow does not publish a partial census. Rejected or unpublished original source rows are outside the population."), TransactionHandoffsTeaching),
		m("preferred_frame_rate", "PreferredFrameRate protocol observations; no actual display or voting-cause authority.", []CapabilityOutput{
			o("preferred_frame_rate.series", "known_duration_ns conflict_duration_ns unknown_value_duration_ns unobserved_duration_ns", "ns", "disjoint wall-clock coverage per source/process/filter in the complete requested window"),
			o("preferred_frame_rate.series.distribution", "rate_hz duration_ns window_percent", "Hz/ns/percent", "equal-rate union; disagreement and unknown intervals do not enter known distribution"),
		}, r("process_measure_interval", nil, "", "Exact H:PreferredFrameRate source protocol; unique process/filter, complete frozen single source and explicit window."), PreferredFrameRateTeaching),
		m(ViewMeasurements, "Exact generic source measurement values and raw filter metadata.", []CapabilityOutput{
			o("measurements", "total_rows omitted_rows unpositioned_rows", "count", "selected records, display omissions and separately unpositioned records; not capture completeness"),
			o("measurements.rows", "clipped_start_ns clipped_end_ns", "ns", "explicit interval intersection; missing duration stays unknown"),
			o("measurements.rows.record", "value type filter_id filter", "source-defined/unknown", "raw SQLite storage/value; filter reference is not a hardware identity or unit protocol"),
		}, r("measure_interval", nil, "", "Full frozen identity-mapped single source; exact generic measure carriers."), MeasurementsTeaching),
		m(ViewLaunchInstances, "Launch instances, their recorded phases, derived phases, unattributed gaps, endpoints and relations; no ranking or cause.", []CapabilityOutput{
			o("launch_instances.counts", "capture_instances target_instances target_instances_outside_window window_instances listed_instances omitted_instances", "count", "instances of the whole capture, of the selected process (with exact relations) and of the window, then display omissions; never a ranking"),
			o("launch_instances.counts", "window_relations listed_relations omitted_relations window_unattributed_records listed_unattributed_records omitted_unattributed_records", "count", "relations and unattributed records touching the listing, then display omissions"),
			o("launch_instances.instances", "kind window_relation listed_by", "classification", "instance kind, its window relation and why it is listed; identity never depends on the window"),
			o("launch_instances.instances.phases", "duration_ms in_window_ms", "ms", "full recorded length and the part inside the window; absent means unknown, not 0"),
			o("launch_instances.instances.derived_phases", "duration_ms in_window_ms status", "ms/classification", "interval between two exact protocol rows; not a cause or a bottleneck"),
			o("launch_instances.instances.gaps", "duration_ms attribution", "ms/classification", "time between recorded phases, always unattributed"),
			o("launch_instances.instances.endpoints", "kind status order", "classification", "witnessed, candidate or not_witnessed per endpoint kind; a candidate is never promoted"),
			o("launch_instances.relations", "relation exact", "classification", "exact relations versus time_overlap_only, which is neither ownership nor cause"),
		}, r("trace_mark", nil, "", "Exact launch protocol records (versioned launch protocol table) in one identified physical capture, built once over the whole capture; several artifacts are not joined."), LaunchInstancesTeaching),
		m("process_measurements", "Exact process-owned source values and explicit interval observations.", []CapabilityOutput{
			o("process_measurements", "total_rows omitted_rows unpositioned_rows", "count", "matched records, display omissions and separately unpositioned records; not complete capture coverage"),
			o("process_measurements.rows", "clipped_start_ns clipped_end_ns", "ns", "intersection with the selected window; missing duration has no known end"),
			o("process_measurements.rows.record.value", "value", "source-defined/unknown", "exact source scalar with explicit status and storage class; no byte, stock or delta inference"),
		}, r("process_measure_interval", nil, "", "Preserved process_measure rows, strict filter-to-process identity and complete frozen identity-mapped single source; unknown owners remain separate."), ProcessMeasurementsTeaching),
		m("resource_stack", "Observed native resource stacks, independent of scheduler CPU execution.", []CapabilityOutput{o("resource_stack", "matched_events omitted_events", "count", "selected observed resource events versus display omissions"), o("resource_stack.events", "missing_depths duplicate_depths invalid_depths unknown_symbols omitted_frames", "count", "full source frame assessment, separately from display truncation")}, r("resource_stack", nil, "", "Owner-verified native_hook events and exact same-capture native_hook_frame linkage; complete identity-mapped single-source scan."), ResourceStackTeaching),
		m("cpu_state_frequency", "Per-CPU idle-state × frequency joint intervals and distribution.", []CapabilityOutput{
			o("cpu_state_frequency", "window_wall_ms", "ms", "complete selected half-open wall-clock window"),
			o("cpu_state_frequency", "cpu_time_ms known_joint_ms unknown_joint_ms", "CPU·ms", "sum over observed CPUs, including explicit unknown coverage"),
			o("cpu_state_frequency.cpus.groups", "duration_ms window_pct", "ms/percent", "joint combination duration divided by the full per-CPU selected window; all groups computed before display limits"),
			o("cpu_state_frequency.cpus.intervals", "start_ts end_ts duration_ms", "seconds/ms", "bounded chronological interval prefix with independent total/omission counts"),
		}, r("", [][]string{{"cpu_idle"}, {"cpu_frequency"}, {"cpu_measure_interval"}}, "", "Complete single-source scan and strict CPU identity; native SQL intervals may use a verified identity-mapped single-child bundle. Finite window, both measured lanes for known joint coverage, and explicit core_topology only."), "Raw ftrace idle index 0 is not Running; only explicit ftrace idle exit proves active CPU state. Native SQL idle values retain state_encoding=native_sql_idle and unverified raw codes, with explicit measure.ts/dur, gaps and overlaps respected. Frequency is kHz; zero/unknown samples do not create measured coverage. Legacy SQL without preserved intervals and cross-source joins remain unavailable. No power, concurrency, response-cause or priority-inversion conclusion follows from overlap alone."),
		m("process_profile", "Observed native process membership, independent thread state accounts and business hotspot inventory.", []CapabilityOutput{
			o("process_profile", "thread_count emitted_threads omitted_threads unavailable_threads unknown_membership_threads", "count", "full observed native member census versus display/availability counts; unknown membership is source-wide, not assigned to this process"),
			o("process_profile.threads", "running_window_pct", "percent", "thread running time divided by full selected window; absent means unavailable"),
			o("process_profile.threads.states", "unknown_ms", "ms", "unmeasured remainder, not zero time"),
			o("process_profile.threads.states.values", "running_ms runnable_ms sleep_ms d_state_ms io_wait_ms stopped_ms dead_ms", "ms", "mutually exclusive per-thread window-clipped scheduler lanes; cross-thread time can overlap"),
			o("process_profile.threads.sleep_groups", "duration_ms io_flag_positive_ms", "ms", "state/caller grouped waits; IO flags on S are a subset, missing caller stays unknown"),
			o("process_profile.threads.business_hotspots", "inclusive_ms max_instance_ms", "ms", "closed synchronous marker elapsed time grouped per emitter/name; nested groups may overlap, not CPU time"),
		}, r("sched_switch", nil, "sched_wakeup sched_blocked_reason trace_mark", "Single complete physical source, finite positive-width window and a source TID with native TGID; no marker vote or process-name inference."), "Missing states/caller remain unknown. Non-IO D and proven IO are separate; S IO flags refine S. Hotspot inclusive time is not self/CPU time; nested names cannot be added. Sleep groups are membership/state/caller observations, not call paths or wakeup dependencies. Response causes still require independently qualified chain evidence."),
		m("event_inventory", "Matched events, original coordinates and finite-search coverage.", []CapabilityOutput{
			o("event_search_coverage", "matched_total emitted", "count", "matched population versus bounded display"),
			o("window_stats", "event_counts", "count", "recognized event-family counts in the selected window"),
			o("events", "ts", "seconds", "artifact-local event timestamp"),
		}, r("", nil, "", "A recognized timestamped event or explicit raw-visibility carrier; inspect scan scope and cancellation."), "Raw visibility is inventory-only. No matches is not proof of absent event instrumentation or a missing measurement equal to zero."),
		m("reported_jank", "Source-reported jank marker fields and exact integer filtering.", []CapabilityOutput{
			o("events.jank_event.values", "start_ts_ns end_ts_ns reported_duration_ns", "ns", "reported endpoints/difference on the same source trace axis, not a new independent frame measurement"),
			o("events.jank_event.values", "jank_frames", "count", "source-reported frame count, not recomputed missed deadlines"),
			o("events.jank_event.values", "appid", "identifier", "producer application identifier, not inferred scheduler TID"),
		}, r("trace_mark", nil, "", "Exact B|owner|jank_event_sync: grammar with valid nonnegative int64 start_ts/end_ts/jank_frames/appid; malformed fields remain unavailable. Filter predicates are ANDed against typed fields without floating-point conversion."), "Reported marker time may differ from both payload endpoints. Nanosecond endpoints already share the trace clock; converting to seconds does not prove scheduler identity, a causal edge, refresh rate or an independently measured jank verdict."),
		m("native_protocol_fields", "Exact native frame, async-sample and eBPF payload measures.", []CapabilityOutput{
			o("events.frame_gpu", "timestamp_ns duration_ns", "ns", "source GPU-row timestamp and duration"),
			o("events.ebpf_interval", "timestamp_ns end_timestamp_ns duration_ns", "ns", "source-declared eBPF interval; independent identity status"),
			o("events.perf_napi_async", "event_count", "count", "source async-sample event count"),
		}, r("", [][]string{{"frame_gpu"}, {"frame_map"}, {"frame_callstack"}, {"ebpf_interval"}, {"perf_napi_async"}}, "", "Validated native conversion payload and its source row/clock/identity metadata."), "GPU duration is not CPU running. Native row/callchain IDs do not establish resolved source calls or scheduler dependencies; unsupported payloads remain raw inventory."),
		m("event_density", "Streaming bucket inventory.", []CapabilityOutput{
			o("window_sweep.coverage", "sched_switches sched_wakeups d_state_entries irq_entries trace_marks", "count", "events in this coverage row's declared start_ts/end_ts and buckets; folded rows span multiple grid buckets"),
		}, r("", [][]string{{"sched_switch"}, {"sched_wakeup"}, {"sched_waking"}, {"irq"}, {"trace_mark"}}, "", "Timestamped scan coverage and a bounded grid; target counts additionally need an exact TID."), "Arrival/event density is not time occupancy, queue depth, IO concurrency or a causal rank."),
		m("scheduler_states", "Scheduler intervals and the target's window-clamped state account.", []CapabilityOutput{
			o("target_window_states", "running_ms runnable_ms sleep_ms d_state_ms io_wait_ms total_ms", "ms", "measured per-thread wall-clock state partition"),
			o("target_window_states", "sleep_io_wait_ms", "ms", "IO-marked subset already inside sleep_ms; not an addend"),
		}, r("sched_switch", nil, "sched_wakeup sched_waking sched_blocked_reason", "Unique thread incarnation, ordered state transitions, explicit or derived window; head and CPU continuity must be inspected."), "d_state_ms is the D lane without an IO-wait mark (known-zero and unknown markers), not the physical D total. An unknown marker is not a known non-IO classification. IO markers do not identify a device. Raw S/D states and classified IO accounts are distinct; uncovered time stays unknown."),
		m("cpu_occupancy", "Per-CPU busy/idle and thread/process occupancy.", []CapabilityOutput{
			o("window_stats.cpu", "busy_ms idle_ms", "ms", "per-CPU measured wall-clock occupancy"),
			o("window_stats.top_running", "duration_ms", "ms", "thread running duration within its published source/window"),
		}, r("sched_switch", nil, "sched_wakeup", "CPU identity and governing scheduler transitions; read busy_idle_status and coverage."), "Cross-thread/cross-CPU sums are CPU time, not one target's elapsed latency. A frequency-only CPU row has unavailable busy/idle, not measured zero."),
		m("scheduler_concurrency", "Confirmed closed Runnable and Running intervals, independently grouped by physical source and state.", []CapabilityOutput{
			o("window_stats.scheduler_concurrency.groups", "accepted_interval_count thread_count", "count", "accepted producer intervals and distinct positive TIDs; same-thread intervals are unioned before measuring concurrency"),
			o("window_stats.scheduler_concurrency.groups.values", "peak_threads mean_threads", "threads", "half-open interval concurrency; mean divides confirmed thread-time by the entire requested window, not nonzero buckets or active time"),
			o("window_stats.scheduler_concurrency.groups.values", "busy_ms", "ms", "union of confirmed closed intervals after clipping to the requested window"),
			o("window_stats.scheduler_concurrency.groups.depth_duration", "peak_duration_ms zero_contribution_ms window_ms", "ms", "time at peak depth, time with no admitted contribution, and full selected width; exact before display caps, not hardware saturation or idle"),
			o("window_stats.scheduler_concurrency.groups.depth_duration", "peak_depth", "threads", "the maximum simultaneous confirmed count in this group, not hardware capacity"),
			o("window_stats.scheduler_concurrency.groups.values", "thread_ms", "thread·ms", "integral of confirmed concurrent thread count; not target elapsed time"),
			o("window_stats.scheduler_concurrency.groups.segments", "start_ts end_ts", "seconds", "bounded exact prefix on the trace axis; zero means no contribution from accepted intervals, not proven system idle"),
			o("window_stats.scheduler_concurrency.groups.segments", "threads", "threads", "simultaneous accepted closed intervals after same-TID union"),
			o("window_stats.scheduler_concurrency.groups.members", "id source_path thread cpu closure start_line end_line start_local_line end_local_line actual_start_ts actual_end_ts window_contribution window_contribution_ms", "mixed", "bounded physical endpoint witnesses; actual timestamps differ from clipped contributions, unknown CPU/window stays absent; overlapping same-TID members cannot be summed to reconstruct thread-time"),
			o("window_stats.scheduler_concurrency.groups", "omitted_members member_witness_unavailable_count", "count", "displayed members, capacity omissions and unavailable witnesses disjointly partition accepted_interval_count; none changes the statistical population"),
			o("window_stats.scheduler_concurrency.groups.distribution.depths", "threads duration_ms window_share", "mixed", "full-window time-weighted depth distribution after same-TID union, not a distribution of bucket peaks; zero is no contribution from confirmed intervals, not system idle"),
			o("window_stats.scheduler_concurrency.groups.distribution", "depth_count omitted_depths p50_threads p95_threads p99_threads", "threads/count", "quantiles are computed from the complete wall-clock CDF before the independent depth display cap"),
			o("window_stats.scheduler_concurrency.groups.buckets", "window values", "mixed", "independent half-open bucket peak, full-width mean, busy_ms and thread_ms; empty buckets and short final width remain explicit"),
			o("window_stats.scheduler_concurrency", "bucket_ms", "ms", "effective requested width defaults to 100 and clamps positive finite inputs to 1..60000"),
			o("window_stats.scheduler_concurrency.groups", "bucket_count omitted_buckets buckets_unavailable_reason", "count/status", "bounded bucket display has an independent exact total and omission count; unknown continuous windows do not fabricate buckets"),
		}, r("sched_switch", nil, "sched_wakeup sched_waking", "Finite positive-width time window, same physical-source endpoints and unique selected-window TID lifecycle. Open tails and shared CPU/TID cross-source members are excluded; missing heads remain disclosed. Line bounds have no time denominator. All positive TIDs participate; query_pid is context, not a filter."), "Only accepted closed intervals are measured: no full-capture or full-system coverage claim, unknown is not zero, and omitted group/segment counts are display limits only. Runnable and Running are separate populations. These background statistics never prove response dependency, priority inversion, compute shortage or root cause."),
		m("cpu_pressure", "Per-CPU runnable backlog and priority-scoped competition context.", []CapabilityOutput{
			o("window_stats.cpu_pressure", "runnable_wait_ms", "CPU·ms", "cross-thread runnable-wait sum on this CPU, not one thread's wall latency"),
			o("window_stats.cpu_pressure", "runnable_wait_density", "ratio", "runnable wait sum / explicit window wall time; average backlog, not peak"),
			o("window_stats.cpu_pressure", "high_priority_running_ms high_priority_running_overlap_ms", "ms", "separate background running and displacement-overlap time on this CPU"),
		}, r("sched_switch", nil, "sched_wakeup sched_waking", "CPU-consistent runnable segments, bounded denominator and event-time priority identity for priority-specific conclusions."), "Harmony flavor uses larger values as higher priority (1–40 CFS, 41–159 RT); >159 remains raw system/kernel. Android/generic retain raw semantics. Unknown or inferred priority is not inversion proof; this is not an exact peak runnable-depth series."),
		m("cpu_frequency", "CPU frequency samples, residency and explicit limits.", []CapabilityOutput{
			o("window_stats.cpu", "frequency", "kHz", "CPU frequency sample, not generic clock activity"),
			o("window_stats.cpu.frequency_residency", "frequency", "kHz", "governing CPU frequency tier"),
			o("window_stats.cpu.frequency_residency", "duration_ms", "ms", "frequency tier residency"),
		}, r("cpu_frequency", nil, "cpu_frequency_limits cpu_idle", "CPU identity; temporal predecessor or disclosed fallback; any shared-cluster reuse needs its reported membership source."), "clock_set_rate alone is not a CPU frequency measurement. Missing frequency is unknown; kHz must not be relabeled MHz/Hz. Complete idle-state × frequency analysis is not provided here."),
		m("cpu_constraints", "Thread affinity/cpuset epochs and proven runnable overlap.", []CapabilityOutput{
			o("window_stats.cpu_constraints", "runnable_wait_ms", "ms", "runnable interval overlap with the published constraint account"),
		}, r("", [][]string{{"cpu_constraint"}, {"sched_switch"}}, "sched_wakeup", "Exact thread/epoch and a supported constraint payload or kernel next_info snapshot; causal overlap needs its separate proof."), "An affinity mask alone is not restriction or priority-inversion proof. Harmony priority ranges require Harmony flavor; Android/generic priorities retain their raw semantics."),
		m("compute_supply", "Frequency-weighted compute and separately measured wall-clock mismatch.", []CapabilityOutput{
			o("window_stats.compute_supply_balance", "nominal_capacity_ms delivered_compute_ms low_frequency_loss_ms core_limited_ms", "CPU·ms", "cross-CPU additive compute; core_limited_ms is an approximate remainder"),
			o("window_stats.compute_supply_balance", "window_ms idle_mismatch_ms", "ms", "wall-clock window and idle-with-runnable overlap"),
			o("window_stats.compute_supply_balance", "supply_ratio", "ratio", "delivered / nominal capacity"),
		}, r("sched_switch", nil, "sched_wakeup cpu_frequency cpu_frequency_limits", "Bounded window and observed CPU set; inspect frequency_known, topology and approximation disclosures."), "Unknown frequency may use a disclosed neutral weight; it is not proof of full supply. The computed deficit is not automatically removable latency."),
		m("blocked_reasons", "Kernel blocked-reason occurrences and separately supplied delay.", []CapabilityOutput{
			o("window_stats.blocked_reason_census", "count", "count", "records for the declared target TID"),
			o("window_stats.blocked_reason_census.callers", "delay_total_ms", "ms", "vendor delay sum only when all caller rows supply it"),
		}, r("sched_blocked_reason", nil, "sched_switch sched_wakeup", "Caller and iowait-known state are independent; Harmony vendor delay is converted from microseconds where supplied."), "Record count/delay is not a scheduler interval count/duration. A recorded caller is not a waited object, owner or device."),
		m("sched_accounting", "Kernel scheduler accounting corroboration.", []CapabilityOutput{
			o("window_stats.sched_stat_accounting", "total_delay_ms total_runtime_ms total_vruntime_ms", "ms", "normalized raw accounting counters, separately labeled"),
		}, r("sched_stat", nil, "sched_switch", "A recognized wait/sleep/iowait/blocked/runtime accounting format and exact target TID."), "Accounting deltas do not replace sched_switch wall-clock intervals; virtual runtime is not elapsed runtime."),
		m("io_request_latency", "Complete-pair latency distributions within each existing storage identity group.", []CapabilityOutput{
			o("window_stats.storage_latency_by_layer.request_latency_distribution", "sample_count", "count", IORequestLatencySamplePolicy),
			o("window_stats.storage_latency_by_layer.request_latency_distribution", "min_ms max_ms mean_ms p50_ms p90_ms p95_ms p99_ms", "ms", IORequestLatencyCaliber+"; "+IORequestLatencyQuantileMethod),
			o("window_stats.io_latencies", "duration_ms", "ms", BlockIOWaitCaliberIssueToComplete+" or "+BlockIOWaitCaliberBIOQueueToComplete+" as declared by the row"),
		}, r("", [][]string{{"block_rq_issue", "block_rq_complete"}, {"block_bio_queue", "block_bio_complete"}, {"storage"}, {"filesystem"}}, "sched_switch sched_wakeup sched_blocked_reason", "storage/filesystem name parsed event families, not arbitrary raw prefixes: only start/done profiles admitted by the shared endpoint decoder (including F2FS direct-IO, sync-file, write-begin/end; MMC, SCSI, Android/ext4 profiles) with strict payloads and unique source/layer/request identity can contribute. An inventory event alone is insufficient; ambiguous or incomplete pairs never enter quantiles."), "All samples in each group precede detail truncation. No cross-group/all-layer percentile rollup or P99 averaging. In-flight occupancy is a separate io_inflight measurement, not derivable from quantiles. Request residence is not issuer-blocked time and not causal proof; absence differs from measured zero."),
		m("io_inflight", "Simultaneously in-flight admitted complete requests, independently grouped by physical source/layer/endpoint family/device/operation.", []CapabilityOutput{
			o("window_stats.io_inflight.groups", strings.Join(types.RuntimeGroupMetricValues(), " "), "count", types.RuntimeGroupMetricLegend(false)+" Missing matched starts are unknown. None is peak concurrency."),
			o("window_stats.io_inflight.groups.values", "peak_requests mean_requests", "requests", "exact half-open interval depth; mean is time-weighted over the entire selected window, including zero contribution from admitted pairs, not proven device idle"),
			o("window_stats.io_inflight.groups.values", "busy_ms", "ms", "union of qualified intervals clipped to the selected window"),
			o("window_stats.io_inflight.groups.full_residence_ms", "min max", "ms", "actual issue-to-completion range across all accepted pairs before clipping or witness limits; not device or thread state"),
			o("window_stats.io_inflight.operation_rollups.full_residence_ms", "min max", "ms", "same unclipped range across the admitted operations of this domain, not an additional population"),
			o("window_stats.io_inflight.groups.endpoint_window_counts", "both_inside issue_only complete_only neither_inside", "requests", "all admitted pairs before witness truncation; actual issue and completion instants tested separately against the half-open window; missing is unknown"),
			o("window_stats.io_inflight.groups.simultaneous_endpoints", "count", "instants", "distinct in-window timestamps with both actual starts and completions of positive-duration admitted pairs in this group; not depth changes"),
			o("window_stats.io_inflight.groups.simultaneous_endpoints.first", "ts", "seconds", "earliest such instant on the trace axis, excluding clipping boundaries without actual events"),
			o("window_stats.io_inflight.groups.simultaneous_endpoints.first", "issues completions", "requests", "separate counts at this instant, not an order or a pairing between these endpoints"),
			o("window_stats.io_inflight.operation_rollups.simultaneous_endpoints", "count", "instants", "distinct in-window timestamps with both actual starts and completions of positive-duration admitted pairs after merging operations of this domain; not depth changes"),
			o("window_stats.io_inflight.operation_rollups.simultaneous_endpoints.first", "ts", "seconds", "earliest such instant on the trace axis, excluding clipping boundaries without actual events"),
			o("window_stats.io_inflight.operation_rollups.simultaneous_endpoints.first", "issues completions", "requests", "separate counts at this instant, not an order or a pairing between these endpoints"),
			o("window_stats.io_inflight.operation_rollups", "operation_count accepted_pair_count issue_count", "count", "mutually exclusive operations on one physical source, layer, endpoint family and identified device; totals are not extra members"),
			o("window_stats.io_inflight.operation_rollups.boundary_operations", "operation", "identity", "native operation with a paired endpoint outside this window; complete set when present, not inferred from displayed groups"),
			o("window_stats.io_inflight.operation_rollups.boundary_operations", "issue_only complete_only neither_inside", "requests", "issued inside and finished at or after end; issued earlier and finished inside; neither endpoint inside. Omitted cells in a listed operation are zero"),
			o("window_stats.io_inflight.operation_rollups.values", "busy_ms", "ms", "nonempty duration on the merged request timeline, not a sum of group durations or hardware busy time"),
			o("window_stats.io_inflight.operation_rollups.values", "request_ms", "request·ms", "integral of the number of requests on the merged timeline, not a device queue measure"),
			o("window_stats.io_inflight.operation_rollups.values", "peak_requests mean_requests", "requests", "peak and time-weighted mean recomputed on the full merged timeline"),
			o("window_stats.io_inflight.groups.depth_duration", "peak_duration_ms zero_contribution_ms window_ms", "ms", "time at peak depth, time with no admitted contribution, and full selected width; exact before display caps, not hardware saturation or idle"),
			o("window_stats.io_inflight.groups.depth_duration", "peak_depth", "requests", "the maximum simultaneous paired requests in this group, not hardware capacity"),
			o("window_stats.io_inflight.groups.depth_duration", "peak_spans", "count", "disjoint spans at peak depth before timeline truncation; peak duration sums these spans"),
			o("window_stats.io_inflight.operation_rollups.depth_duration", "peak_spans", "count", "disjoint peak spans on the merged timeline, not the sum of operation span counts"),
			o("window_stats.io_inflight.operation_rollups.peak_composition", "single_operation_ms multiple_operations_ms", "ms", "partition of time at the merged peak (depth >= 2) by one vs several active operations; not all overlap or separate group peaks"),
			o("window_stats.io_inflight.groups.values", "request_ms", "request·ms", "integral of depth; not elapsed response time"),
			o("window_stats.io_inflight.groups.segments", "start_ts end_ts", "seconds", "bounded prefix of constant-depth half-open intervals on the trace axis"),
			o("window_stats.io_inflight.groups.segments", "requests", "requests", "simultaneous admitted complete requests in that interval"),
			o("window_stats.io_inflight.groups.members", "id source_path issue_thread complete_thread issue_line complete_line issue_local_line complete_local_line", "identity", "bounded accepted-pair witnesses in physical issue-line order; index-global virtual lines and physical source-local lines are distinct"),
			o("window_stats.io_inflight.groups.members", "actual_start_ts actual_end_ts window_contribution", "seconds", "native paired endpoints versus their intersection with the determined selected time window"),
			o("window_stats.io_inflight.groups.members", "full_residence_ms", "ms", "one witness's original duration; not the source of the population range"),
			o("window_stats.io_inflight.groups.members", "window_contribution_ms", "ms", "request residence contributed inside the selected window; nil is unknown, non-nil zero is measured zero, not issuer-blocked time"),
			o("window_stats.io_inflight.groups", "omitted_members member_witness_unavailable_count", "count", "capacity-only omissions versus unpublishable endpoint provenance; these disjoint counts plus retained members equal accepted_pair_count"),
		}, r("", [][]string{{"block_rq_issue", "block_rq_complete"}, {"block_bio_queue", "block_bio_complete"}, {"storage"}, {"filesystem"}}, "", "Uses existing strict pairing profiles and full physical endpoint topology, not Top-N details. Requires a finite positive-width window for occupancy. Line bounds take precedence over time bounds and leave the time denominator unavailable; use a time-window query without line bounds for occupancy. All issuers participate; query_pid is context, not a population filter. Read coverage and independent omitted group/segment/member counters."), "Incomplete/ambiguous requests are not extended to the window end. Unknown denominator or no qualified pairs is unavailable, not measured zero; a qualified zero-duration pair can measure zero. Members are bounded witnesses, not the full numeric population or an active-member roster for merged depth segments; unavailable witnesses do not retract accepted-pair statistics. This is not complete capture, device queue depth, target blocking time or causal proof. RQ/BIO/filesystem populations cannot be added as independent work."),
		m("io_activity", "Independently admitted physical IO endpoint events, with direction, size and wall-clock rate measurements separate from complete-pair residence.", []CapabilityOutput{
			o("window_stats.io_activity", "group_count omitted_groups", "count", "complete identity-group count versus display-only omissions"),
			o("window_stats.io_activity", "bucket_ms", "ms", "effective time-bucket width; the final bucket uses its actual shorter width"),
			o("window_stats.io_activity.window", "end_inclusive", "boolean", "true only for an automatically selected capture end; explicit positive-width windows are half-open"),
			o("window_stats.io_activity.coverage", "supported_endpoint_count rejected_endpoint_count unresolved_source_count", "count", "endpoint admission and physical-source coverage, not request-pair completeness"),
			o("window_stats.io_activity.groups.values", "event_count known_byte_event_count unknown_byte_event_count invalid_byte_event_count overflow_byte_event_count", "count", "physical endpoint events partitioned by size availability; unpaired endpoints can contribute"),
			o("window_stats.io_activity.groups.values", "known_bytes known_size_mean_bytes", "bytes", "known-size subset of one source/layer/family/phase/device/byte caliber; nil is unavailable, not zero"),
			o("window_stats.io_activity.groups.values.size_buckets", "min_bytes max_bytes", "bytes", "half-open size bands; absent max_bytes means unbounded, not unknown size"),
			o("window_stats.io_activity.groups.values.size_buckets", "count", "count", "known-size endpoint events in each band, not random/sequential classification"),
			o("window_stats.io_activity.groups.rates", "events_per_second", "events/s", "selected endpoint events divided by the full window including idle time; read the published end-inclusive capture boundary"),
			o("window_stats.io_activity.groups.rates", "known_bytes_per_second", "bytes/s", "known-size bytes divided by the selected wall-clock width, not summed request durations"),
			o("window_stats.io_activity.groups.read_write", "event_denominator", "count", "read plus write endpoint events; other operations excluded"),
			o("window_stats.io_activity.groups.read_write", "known_byte_denominator", "bytes", "known read plus write bytes within the exact same group and byte caliber"),
			o("window_stats.io_activity.groups.read_write", "read_event_share write_event_share read_known_byte_share write_known_byte_share", "fraction", "separate event-count and known-byte shares; zero or unavailable denominators leave shares absent"),
			o("window_stats.io_activity.groups.buckets.window", "start_ts end_ts", "seconds", "bounded chronological buckets including idle buckets and a short final bucket; an inclusive capture endpoint is disclosed separately"),
			o("window_stats.io_activity.groups.buckets.rates", "events_per_second", "events/s", "bucket endpoint count divided by that bucket's actual wall-clock width"),
			o("window_stats.io_activity.groups.buckets.rates", "known_bytes_per_second", "bytes/s", "known-size bucket bytes divided by that bucket's actual wall-clock width"),
			o("window_stats.io_activity.groups", "bucket_count omitted_buckets", "count", "full time-grid size versus bounded chronological display; summaries precede truncation"),
		}, r("", [][]string{{"block_rq_issue"}, {"block_rq_complete"}, {"block_bio_queue"}, {"block_bio_complete"}, {"storage"}, {"filesystem"}}, "", "First supported profiles are RQ/BIO, validated full-wire MMC, and the six existing strict F2FS direct-IO/sync-file/write-begin/end endpoints, not arbitrary storage/filesystem events. Each endpoint is admitted independently of pairing. Physical source/layer/endpoint family/start-or-done phase/device/byte caliber remain separate; direction rows split read/write/other. All issuers participate; query_pid is context, not a filter. A positive finite continuous window is required for rates; line bounds take precedence and provide counts/sizes but no inferred rate denominator. Read endpoint coverage and size-availability counters."), "Observed events are not unique logical request counts, complete pairs, concurrency or issuer-blocked time. Requested, sector-derived and transferred bytes are different rulers. RQ/BIO/filesystem layers and start/done phases cannot be added as independent work. Size does not prove random/sequential access. Known-byte rates describe only the known-size subset; no data/overflow is not measured zero. No causal or device-bottleneck authority is granted."),
		m("file_io", "Inode IO counts, bytes and explicitly scoped latency summaries.", []CapabilityOutput{
			o("window_stats.file_io_by_inode", "count completion_count", "count", "recognized records by source/dev/inode/thread/operation"),
			o("window_stats.file_io_by_inode", "bytes", "bytes", "published record accounting, not wall-clock bandwidth"),
			o("window_stats.file_io_by_inode", "total_latency_ms max_latency_ms", "ms", "same-group latency total and maximum"),
		}, r("", [][]string{{"filesystem"}, {"storage"}}, "", "Recognized file IO payload with dev/inode and operation; exact pair requirements apply to paired latency."), "Inode or entry_name does not prove a full path. Cross-thread inode latency is not additive wall time. Summary bytes must not be assumed to be unique throughput bytes; sizes do not prove random/sequential access."),
		m("page_cache", "Observed inode page-cache add/delete inventory.", []CapabilityOutput{
			o("window_stats.page_cache_by_inode", "adds deletes churn", "count", "observed cache events"),
			o("window_stats.page_cache_by_inode", "bytes", "bytes", "published size accounting where known"),
		}, r("memory", nil, "", "Recognized page-cache operation and physical source/dev/inode identity."), "Adds minus deletes is not a complete cache occupancy/lifecycle proof; page size, missing endpoints and prior state must not be guessed."),
		m("io_pressure", "IO event/request pressure context.", []CapabilityOutput{
			o("window_stats", "block_issue_count block_complete_count block_remap_count", "count", "observed rows, not in-flight concurrency"),
		}, r("", [][]string{{"block_rq_issue"}, {"block_rq_complete"}, {"storage"}, {"filesystem"}}, "sched_blocked_reason", "Same source and selected query scope; inspect each pressure summary's own population and coverage."), "Pressure or burst counts do not prove a target dependency, exact IO depth, IOPS, wall-clock bandwidth or device bottleneck."),
		m("interrupt_activity", "IRQ/softirq/IPI inventory and qualified paired active time.", []CapabilityOutput{
			o("window_stats.irq_activity", "count paired_count", "count", "entry/exit inventory and accepted pairs"),
			o("window_stats.irq_activity", "active_ms max_active_ms window_overlap_ms", "ms", "paired active intervals and selected-window overlap"),
			o("window_stats.irq_bursts", "span_ms", "ms", "first-to-last inventory envelope, not active duration"),
		}, r("", [][]string{{"irq"}, {"softirq"}, {"ipi"}}, "sched_switch", "Recognized matching entry/exit family on the same CPU/source for active duration."), "An ipi_raise is an instant, not an active interval. Burst envelopes and cross-CPU sums must not masquerade as target elapsed time."),
		m("workqueue", "Exact workqueue execution-pair activity.", []CapabilityOutput{
			o("window_stats.workqueue_activity", "duration_ms max_latency_ms", "ms", "qualified execute_start to execute_end pairs"),
		}, r("workqueue", nil, "", "Supported execute endpoints and exact source/work identity; unique pairing."), "Unpaired and ambiguous cohorts remain disclosed and do not acquire execution duration or a causal wakeup edge."),
		m("dma_fence", "Exact fence-wait-pair activity.", []CapabilityOutput{
			o("window_stats.dma_fence_activity", "wait_ms max_wait_ms", "ms", "qualified wait_start to wait_end pairs"),
		}, r("dma_fence", nil, "", "Supported endpoints with matching source/driver/timeline/context/seqno identity."), "Fence wait is not GPU execution duration or proof that GPU completion caused the target wakeup."),
		m("trace_spans", "Closed synchronous B/E and asynchronous S/F intervals.", []CapabilityOutput{
			o("span_windows", "start_ts end_ts", "seconds", "original span endpoints"),
			o("span_windows", "duration_ms", "ms", "closed native span duration"),
		}, r("", [][]string{{"trace_mark"}, {"trace_async_interval"}}, "", "Valid B/E stack, unique S/F owner/name/cookie, or an admitted explicit complete trace_async_interval; endpoint completeness and scope disclosed."), "No duration from an unmatched B/S. A business label alone does not prove mechanism, execution ownership or causal relation."),
		m("business_tree", "Observed synchronous business marker nesting with independent inclusive and self measurements. The inventory includes all emitters; an explicit physical thread prioritizes that owner's measured longer inclusive accounts for bounded display, otherwise display follows begin-line order. Display priority is not causal contribution, completeness or root identity.", []CapabilityOutput{
			o("window_stats.business_tree", "node_count omitted_nodes", "count", "observed in-scope marker instances before the independent display limit versus omitted instances"),
			o("window_stats.business_tree.nodes", "direct_child_count", "count", "direct children in the observed same-source/emitter stack, not a complete program call graph"),
			o("window_stats.business_tree.nodes.inclusive", "duration_ms", "ms", "closed marker wall time intersected with the selected query window"),
			o("window_stats.business_tree.nodes.self", "duration_ms", "ms", "inclusive extent minus the union of direct child extents before display truncation; may be disconnected"),
			o("window_stats.business_tree.nodes.inclusive.states", "unknown_ms", "ms", "unmeasured or unclassified portion of the inclusive extent"),
			o("window_stats.business_tree.nodes.self.states", "unknown_ms", "ms", "unmeasured or unclassified portion of the self extent"),
			o("window_stats.business_tree.nodes.inclusive.states.values", "running_ms runnable_ms sleep_ms d_state_ms io_wait_ms stopped_ms dead_ms accounted_ms", "ms", "owner scheduler-state intersections with inclusive extents; absent values are unavailable, not zero"),
			o("window_stats.business_tree.nodes.self.states.values", "running_ms runnable_ms sleep_ms d_state_ms io_wait_ms stopped_ms dead_ms accounted_ms", "ms", "owner scheduler-state intersections with self extents, not a wider enclosing window"),
			o("window_stats.business_tree.nodes.inclusive.states.values", "sleep_io_wait_ms", "ms", "included in sleep_ms, never an additive state lane"),
			o("window_stats.business_tree.nodes.self.states.values", "sleep_io_wait_ms", "ms", "included in self sleep_ms, never an additive state lane"),
		}, r("trace_mark", nil, "sched_switch sched_wakeup sched_waking", "Parent identity requires the native same-physical-source/emitter-thread B/E stack. Read closure, parent_status, coverage and omitted counters; unclosed/invalidated spans do not acquire measured cost and missing ancestors are not promoted to roots."), "Nested inclusive costs are not additive. Names, temporal containment or another thread cannot invent a parent edge; async intervals are not synchronous children. Unknown scheduler time remains unknown, and marker nesting does not prove a wakeup dependency, root cause, CPU execution duration or complete capture."),
		m("track_spans", "G/H logical-track intervals.", []CapabilityOutput{
			o("window_stats.trace_track_spans", "duration_ms actual_duration_ms", "ms", "selected projection versus original complete logical-track duration"),
		}, r("trace_mark", nil, "", "Valid G/H pairing with exact logical owner/track/name/cookie identity."), "Emitter threads do not become execution owners of the logical track; these spans do not mint root-rank authority."),
		m("trace_instants", "I/N point-marker inventory.", []CapabilityOutput{
			o("window_stats.trace_instants", "ts", "seconds", "artifact-local instant"),
		}, r("trace_mark", nil, "", "Valid I or N point marker with its payload owner and track distinction."), "Point markers have no duration; nearby points do not form an elapsed interval by implication."),
		m("trace_counters", "C marker values preserved with declared owner and unknown unit.", []CapabilityOutput{
			o("window_stats.trace_counters", "value", "unknown", "literal counter value; the wire carries no unit"),
			o("window_stats.trace_counters", "count", "count", "observed records"),
		}, r("trace_mark", nil, "", "Valid C counter and exact physical source/payload owner/name; emitter and owner are distinct."), "Counter names cannot establish bytes, frequency or another unit."),
		m("counter_deltas", "Finite numeric C-series differences within the query window.", []CapabilityOutput{
			o("window_stats.counter_deltas", "first last min max delta", "unknown", "in_window_first_sample baseline; unit_status unknown"),
		}, r("trace_mark", nil, "", "Exact counter series identity and all admitted values finite."), "No pre-window baseline or zero is invented; invalid series are disclosed rather than silently repaired."),
		m("runtime_resources", "Source-explicit resource inventory, sizes and latency where carried.", []CapabilityOutput{
			o("events", "resource_bytes", "bytes", "explicit recognized resource size"),
			o("events", "resource_latency_ms", "ms", "explicit recognized resource latency"),
			o("window_stats.filesystem_resources", "count", "count", "resource record occurrences"),
			o("window_stats.filesystem_resources", "bytes", "bytes", "explicit size field, not arbitrary resource count"),
			o("window_stats.filesystem_resources", "total_latency_ms max_latency_ms", "ms", "explicit recognized latency field"),
		}, r("", [][]string{{"filesystem"}, {"storage"}, {"memory"}, {"trace_mark"}}, "", "A supported resource payload; inspect kind/operation, nullable size/end time and source units."), "Native-hook I counts, C cumulative values, byte sizes and nullable lifetimes are different measures. A callchain key is not a resolved source call or leak proof."),
		m("plugin_inventory", "Ability, power and system-event payload inventory.", []CapabilityOutput{
			o("window_stats.ability_events", "count", "count", "recognized plugin records"),
			o("window_stats.xpower_events", "value", "source_declared_or_unknown", "verbatim plugin metric value"),
		}, r("", [][]string{{"ability_monitor"}, {"xpower"}, {"hi_sysevent"}, {"power"}}, "", "A supported plugin payload and its source-provided metric semantics."), "Plugin presence/value does not prove measured energy, device state, or a causal explanation without that specific protocol."),
		m("perf_samples", "Counts and independent event/weight cohorts with symbolization quality.", []CapabilityOutput{
			o("perf_stats", "sample_count", "count", "observed samples"),
			o("window_stats.perf_samples", "sample_count", "count", "same-window observed samples"),
			o("perf_timeline.buckets", "sample_count", "count", "observed samples in each bucket"),
			o("perf_stats.top_symbols", "period", "cohort.weight_unit", "sample weights in the same event/unit cohort"),
			o("perf_stats.top_symbols", "percent", "percent", "share of that cohort's eligible sample weight"),
		}, r("perf_sample", nil, "sched_switch", "Source/event/weight-unit cohort; inspect thread generation, clock alignment, integer aggregation and symbolization quality."), "cycles, instructions, nanoseconds and counts cannot share a denominator. Legacy top_symbols/period mirrors are available only for a single exact cohort; multiple cohorts retain their own weights in cohorts[]. Sampling weight is not elapsed execution duration; unresolved symbols/callchains and unknown CPU remain unknown."),
		m("perf_timeline", "Bucketed sample counts and unit-preserving weights.", []CapabilityOutput{
			o("perf_timeline", "bucket_ms", "ms", "timeline bucket width"),
			o("perf_timeline.buckets", "sample_count", "count", "samples in the bucket"),
			o("perf_timeline.buckets", "period", "cohort.weight_unit", "only exact compatible cohort aggregates"),
		}, r("perf_sample", nil, "", "Valid sample timestamps and independent event/unit/source cohorts."), "For multiple cohorts read each cohorts[] weight separately; a missing legacy period mirror does not mean missing samples. A sample bucket is neither CPU occupancy nor a proof that an absent sample means zero execution."),
		m("state_churn", "Measured state-switch activity and accumulated state intervals.", []CapabilityOutput{
			o("window_stats.state_churn", "running_ms runnable_ms sleep_ms", "ms", "published per-thread state totals"),
		}, r("sched_switch", nil, "sched_wakeup sched_waking", "Continuous thread identity and measured state intervals."), "Frequent transitions are not measured context-switch overhead or recoverable compute cost."),
		m("vsync_inventory", "Generator event/wakeup census and source-supplied pacing period.", []CapabilityOutput{
			o("events", "ts", "seconds", "generator occurrence timestamps; census retains its own scope"),
		}, r("", [][]string{{"trace_mark"}, {"sched_wakeup"}}, "sched_switch", "A recognized generator identity; any authoritative period must be supplied by its own supported payload."), "Event count is not frame count, FPS or dropped frames. Native jank start_ts_ns/end_ts_ns use the same trace axis after ns-to-seconds conversion, not an automatic clock-domain shift."),
		{
			ID: ViewFrameCatalog, OutputCarrier: "frame-catalog.json",
			Summary: "Numbered Android doFrame callbacks with closed same-emitter marker pairs.",
			Outputs: []CapabilityOutput{
				o("frames", "start_ns end_ns", "ns", "actual callback boundaries on the source clock, not CPU time; a matching end may follow the selection window"),
				o("frames", "start_line end_line", "line", "physical begin and end in this capture"),
				o("frames", "id vsync tid", "identity", "source-local row ID, vsync number and emitter TID; vsync can repeat"),
			},
			Requirements: r("trace_mark", nil, "", "One physical trace. Select frame starts by inclusive line bounds when supplied, otherwise by [start,end) seconds. Use a physical TID or emitter name."),
			Limitations:  []string{"Unclosed callbacks have no selectable interval. A callback alone proves neither a missed deadline nor cross-capture identity."},
		},
		m("frame_spans", "Frame-like complete span candidates.", []CapabilityOutput{
			o("span_windows", "duration_ms", "ms", "complete frame-like span duration"),
		}, r("", [][]string{{"trace_mark"}, {"trace_async_interval"}}, "frame_map frame_callstack frame_gpu", "Complete native span and qualified thread/process ownership; official frame metadata needs its own identity match."), "A name match does not supply refresh rate, deadline, dropped-frame verdict or complete display pipeline coverage."),
		m("render_phases", "Measured render phase intervals.", []CapabilityOutput{
			o("frame_pipeline.items", "duration_ms", "ms", "complete phase-span duration"),
		}, r("", [][]string{{"trace_mark"}, {"trace_async_interval"}}, "frame_map frame_callstack frame_gpu", "Recognized frame/render spans with source-local identity and complete endpoints."), "Phase classification is not a measured cross-process call relationship."),
		m("frame_timeline", "Frame phase intervals and original coordinates.", []CapabilityOutput{
			o("frame_timeline.items", "start_ts end_ts", "seconds", "trace-axis phase endpoints"),
			o("frame_timeline.items", "duration_ms", "ms", "complete phase duration"),
		}, r("", [][]string{{"trace_mark"}, {"trace_async_interval"}}, "frame_map frame_callstack frame_gpu", "Admitted phase span and typed role/source identity; inspect role authority and process membership."), "Native GPU payload nanoseconds are not CPU running time. Unknown roles/CPU ownership are not inferred from proximity."),
		m("frame_flow", "Published frame relation kind and temporal separation.", []CapabilityOutput{
			o("frame_timeline.flows", "latency_ms", "ms", "reported phase separation under its relation_kind"),
		}, r("", [][]string{{"trace_mark"}, {"trace_async_interval"}}, "", "Distinct complete phase intervals in the selected source scope."), "Default sorted adjacency is temporal_sequence with causality_unproven; it cannot become a causal pipeline edge."),
		m("scheduler_latency", "Runnable-wait distribution and interval examples.", []CapabilityOutput{
			o("scheduler_latency_stats", "count", "count", "measured runnable intervals"),
			o("scheduler_latency_stats", "mean_ms p50_ms p95_ms p99_ms max_ms", "ms", "runnable scheduling delay"),
		}, r("sched_switch", nil, "sched_wakeup sched_waking cpu_frequency", "Runnable entry from wakeup or preemption and subsequent run; unique incarnation and continuity."), "Runnable wait excludes preceding sleep. Unknown CPU continuity does not remove CPU-independent runnable wall time or grant CPU-specific attribution."),
		m("binder_relations", "Binder send/receive relations and explicit call semantics.", []CapabilityOutput{
			o("ipc_graph.edges", "latency_ms", "ms", "qualified send/receive latency, when available"),
		}, r("binder_transaction binder_transaction_received", nil, "binder_reply binder_transaction_alloc_buf", "Exact transaction/source identity and admitted endpoints; inspect flags, destination and receiver-source known state."), "A oneway or unresolved call is not synchronous blocking; no missing receiver/reply is invented."),
		m("wakeup_relations", "Directed native wakeup edges and their state context.", []CapabilityOutput{
			o("wakeup_chain.edges", "wakeup_ts", "seconds", "native wakeup time on the artifact clock"),
			o("wakeup_chain.causal_impacts", "projected_impact_ms actual_impact_ms", "ms", "selected-window projection versus complete native state interval, not ranked effective attribution"),
		}, r("sched_switch", [][]string{{"sched_wakeup"}, {"sched_waking"}}, "binder_transaction sched_blocked_reason", "Unique target incarnation and time-consistent directed wakeup chain; inspect path completeness and expansion limits."), "Waker identity proves a recorded edge, not its lock/device/business mechanism or all missing upstream causes."),
		m("root_attribution", "Ranked effective attribution alongside raw/projected/cumulative quantities.", []CapabilityOutput{
			o("root_cause_rank.items", "projected_impact_ms cumulative_impact_ms effective_impact_ms", "ms", "distinct row-declared projection, accumulation and attribution calibers"),
		}, r("sched_switch", nil, "sched_wakeup sched_waking trace_mark sched_blocked_reason cpu_frequency", "Target/window/rank-board identity plus the existing category-specific admission and causal proofs."), "Attribution is not guaranteed removable latency. Context/background, target-self symptoms, semantic intervals and CAP deficits keep their separate authority and cannot be inferred merely from this catalog."),
		m("blocking_candidates", "Typed blocking candidates and counterpart state where available.", []CapabilityOutput{
			o("critical_blocking_calls.items", "duration_ms", "ms", "candidate's measured or explicitly supplied interval"),
		}, r("", [][]string{{"trace_mark"}, {"trace_async_interval"}, {"sched_switch"}, {"block_rq_issue", "block_rq_complete"}, {"block_bio_queue", "block_bio_complete"}, {"binder_transaction", "binder_transaction_received"}, {"memory"}}, "sched_wakeup sched_blocked_reason", "Each candidate kind has separate requirements: scheduler D/IO intervals, qualified request pairs with issuer-state closure, span/contention payloads, binder joins or resource inventory; counterpart identity and causal classification need their own proof."), "Inventory alone has no measured duration or dependency. A callsite or lock-like name does not prove ownership, dependency or device cause."),
		m("interactions", "Directional peer wakeup/binder event counts.", []CapabilityOutput{
			o("interaction_stats.items", "wakeups_to_target wakeups_from_target binder_to_target binder_from_target total_interactions", "count", "source/window/target/direction-scoped interactions"),
		}, r("", [][]string{{"sched_wakeup"}, {"sched_waking"}, {"binder_transaction"}}, "binder_transaction_received", "Exact target and resolved peer identity with the requested direction."), "More events do not prove greater elapsed impact or causal rank."),
		m("evidence_composition", "Reuse already qualified measurement and relation components.", []CapabilityOutput{
			o("evidence_pack", "summary", "not_applicable", "line-backed component finding, no new numeric ruler"),
		}, r("", nil, "", "The selected recipe/pack components retain their own event, identity, window and coverage requirements."), "Composition neither creates missing measurements nor permits cross-source/cross-window evidence substitution."),
	}
	for i := range metrics {
		if metrics[i].ID == "reported_jank" {
			metrics[i].Filter = &CapabilityFilter{View: "event_search", Parameter: "event_field_filters", Fields: EventFieldFilterFields(), Operators: EventFieldFilterOps(), MaxPredicates: EventFieldFilterLimit}
		}
	}
	return metrics
}
