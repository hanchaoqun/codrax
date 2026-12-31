package tool

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/filegeneration"
	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/tracewire"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A complete file scan bounds the population, not the two later projections.
// Keep this before member rows: even a fully retained query may clip in chat.
const packetRetentionScope = "完整扫描不等于完整解码，也不证明采集完整。未解码不代表内容不存在。查询保留及省略只计本次明细；预览与答文可再缩减，未展示不代表原始抓包缺失。"
const packetTimingScope = "按实测值或范围描述包间时差，重复出现也不能推断即时或固定延迟，不能归因于采集点自身、链路、中间设备、客户端或服务端。时差不代表应用耗时或线程等待，不能叠加到应用往返时间。"
const packetPublicationLimit = 64 << 10

func traceQueryPacketInventorySchema(schema string) string {
	schema = strings.Replace(schema, "__PACKET_PREVIEW_LIMIT__", packetPreviewLimit(), 1)
	teaching, _ := json.Marshal(strings.Join([]string{tracequery.PacketDNSTeaching, tracequery.PacketTCPHandshakesTeaching, tracequery.PacketTCPOverlapsTeaching, tracequery.PacketTCPFirstByteTeaching, tracequery.PacketTCPThroughputTeaching, tracequery.PacketInventoryTeaching, tracequery.PacketFlowsTeaching}, " "))
	return strings.Replace(schema, "The deterministic trace view to compute.", "The deterministic trace view to compute. "+string(teaching[1:len(teaching)-1]), 1)
}

func packetPreviewLimit() string {
	return fmt.Sprintf("1..%d, default %d", pcapinput.MaxLimit, pcapinput.DefaultLimit)
}

func traceQueryPacketSelectionRepair(hint string) types.ToolResult {
	return types.ToolResult{ToolName: "trace_query", Summary: hint, Timestamp: time.Now(), Repair: &types.ToolRepair{Code: "packet_inventory_selection_invalid", Hint: hint, Fields: []string{"view", "source", "path", "limit"}, Metadata: map[string]string{"stage": types.ToolRepairStageTraceSourceSelection, "status": types.ToolRepairStatusActionRecommended}}}
}

// Raw presence distinguishes omission (the only unrestricted query) from an
// explicitly empty or null target. Never recover a malformed IP by dropping it.
func traceQueryPacketTarget(p traceQueryParams) (*netip.Addr, *types.ToolResult) {
	if p.PacketTargetIP == nil {
		return nil, nil
	}
	var addr netip.Addr
	if p.Comparison != nil || tracequery.CanonicalViewName(p.View) != tracequery.ViewPacketFlows ||
		json.Unmarshal(p.PacketTargetIP, &addr) != nil || !addr.IsValid() || addr.Zone() != "" {
		r := traceQueryPacketSelectionRepair("packet_target_ip requires a single packet_flows query with one exact IPv4 or IPv6 address without a port, zone or prefix. Omit only for an unfiltered query.")
		r.Repair.Fields = []string{"view", "packet_target_ip"}
		return nil, &r
	}
	return &addr, nil
}

func traceQueryPacketInventoryInput(raw json.RawMessage, p traceQueryParams) *types.ToolResult {
	if !tracequery.IsPacketView(p.View) {
		return nil
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return nil
	}
	var unsupported []string
	for key := range keys {
		if key == "packet_duration_unit" {
			continue // validated by traceQueryPacketDurationUnit before dispatch
		}
		if key == "packet_target_ip" && tracequery.CanonicalViewName(p.View) == tracequery.ViewPacketFlows {
			continue
		}
		if key != "source" && key != "path" && key != "view" && key != "limit" {
			unsupported = append(unsupported, key)
		}
	}
	// The retry must not change the capture, view or a valid target merely
	// because the requested preview width is invalid.
	var fields, reasons []string
	if limit := p.Limit.Int(); limit < 0 || limit > pcapinput.MaxLimit {
		fields = append(fields, "limit")
		reasons = append(reasons, fmt.Sprintf("limit=%d is out of range. Set the preview limit to %s (omit or use 0 for default). This does not change totals.", limit, packetPreviewLimit()))
	}
	if len(unsupported) > 0 {
		sort.Strings(unsupported)
		fields = append(fields, unsupported...)
		reasons = append(reasons, fmt.Sprintf("Unsupported explicit fields: %v. Remove these fields.", unsupported))
	}
	if len(fields) == 0 {
		return nil
	}
	retry := "Retry " + tracequery.CanonicalViewName(p.View) + " on the same source"
	if p.PacketTargetIP != nil {
		retry += "; keep packet_target_ip unchanged"
	}
	if p.PacketDurationUnit != nil {
		retry += "; keep packet_duration_unit unchanged"
	}
	r := traceQueryPacketSelectionRepair(strings.Join(reasons, " ") + " " + retry + ".")
	r.Repair.Fields = fields
	return &r
}

func traceQuerySourceIsPCAP(path string) bool {
	f, _, err := filegeneration.OpenRegularReadOnly(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var b [4]byte
	_, err = io.ReadFull(f, b[:])
	return err == nil && pcapinput.HasMagic(b[:])
}

// A packet view never falls through to a record inventory. One validated
// execution owns the payload, model preview and native tables for this call.
func (t *TraceQuery) packetQuery(ctx *types.BusContext, p traceQueryParams, path string, target *netip.Addr, unit packetDurationUnit) (types.ToolResult, error) {
	physical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return types.ToolResult{ToolName: t.Name(), Summary: err.Error(), Timestamp: time.Now()}, nil
	}
	path = filepath.Clean(physical)
	view := tracequery.CanonicalViewName(p.View)
	query, err := tracequery.StreamPacketQueryForTarget(contextFromBus(ctx), path, view, p.Limit.Int(), target)
	if err != nil {
		if traceQueryIsCancellation(err) {
			return traceQueryCancellationResult(p.View, path, err), nil
		}
		return types.ToolResult{ToolName: t.Name(), Summary: "Packet query failed; no complete facts were published: " + err.Error(), Timestamp: time.Now()}, nil
	}
	payload, err := json.Marshal(query.Payload)
	if err != nil {
		return types.ToolResult{ToolName: t.Name(), Summary: err.Error(), Timestamp: time.Now()}, nil
	}
	var filename, prefix, suffix, subject, description string
	switch view {
	case tracequery.ViewPacketInventory:
		filename, prefix, suffix = "packet-inventory.json", "pcap", "packets"
		subject, description = "packet capture records", "Complete file record inventory; bounded packet preview; native epoch clock, lengths and explicit protocol decoding status"
	case tracequery.ViewPacketFlows:
		filename, prefix, suffix = "packet-flows.json", "pcap-flows", "endpoint-groups"
		subject, description = "packet endpoint groups", "Complete packet endpoint grouping; bounded group preview; native epoch clock and directional frame lengths, not sessions or causal relationships"
		if target := query.Payload.PacketFlows.Target; target != nil {
			subject += " for IP " + target.IP
			description = packetFlowTargetScope(*query.Payload.PacketFlows)
		}
	case tracequery.ViewPacketDNS:
		filename, prefix, suffix = "packet-dns.json", "pcap-dns", "dns"
		subject, description = "DNS request/reply timing", "Unique DNS pairs on the capture clock, full-population percentiles and bounded previews. No application timing or causal inference."
	case tracequery.ViewPacketTCPHandshakes:
		filename, prefix, suffix = "packet-tcp-handshakes.json", "pcap-tcp-handshakes", "tcp-handshakes"
		subject, description = "TCP three-way handshakes", "Complete observed SYN, SYN-ACK and ACK triples. Both legs and total elapsed at the capture point; not application timing."
	case tracequery.ViewPacketTCPThroughput:
		filename, prefix, suffix = "packet-tcp-throughput.json", "pcap-tcp-throughput", "tcp-throughput"
		subject, description = "TCP payload rates per capture window", "Observed payload and distinct sequence positions in three disjoint groups per window. Not delivery, application throughput or link capacity."
	case tracequery.ViewPacketTCPFirstByte:
		filename, prefix, suffix = "packet-tcp-first-byte.json", "pcap-tcp-first-byte", "tcp-first-byte"
		subject, description = "TCP first data in each direction", "First initiator data to first reverse data and to reverse stream offset zero per eligible opening. Capture order, not application response time."
	case tracequery.ViewPacketTCPOverlaps:
		filename, prefix, suffix = "packet-tcp-overlaps.json", "pcap-tcp-overlaps", "tcp-overlaps"
		subject, description = "TCP data sequence overlaps", "Observed repeats of data positions; only a verified unique opening admits a retransmission candidate, not proof of retransmission or loss."
	default:
		return traceQueryPacketSelectionRepair("No native publication for this packet view."), nil
	}
	// Keep the native payload and default selector byte-identical. Two
	// different presentations must not collide in the row-address ledger.
	identity := query.SourceVersionToken() + "\x00" + strconv.Itoa(p.Limit.Int()) + "\x00"
	if unit != packetMillis {
		identity += "packet_duration_unit=" + string(unit) + "\x00"
	}
	scope := fmt.Sprintf("%s:%x", prefix, sha256.Sum256(append([]byte(identity), payload...)))
	payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), filename, string(payload))
	if err := query.ValidateCurrentSource(); err != nil {
		return types.ToolResult{ToolName: t.Name(), Summary: err.Error(), RawRef: payloadRef, Timestamp: time.Now()}, nil
	}
	now := time.Now()
	ref := types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: path, ArtifactKind: "trace", TimeDomain: "pcap_epoch_seconds", ClockAlignment: "unaligned", PayloadRef: payloadRef, QueryScopeID: scope}
	predicate := view + "_observation"
	r := types.ObservationRecord{ID: "trace_query:" + scope + "#" + suffix, Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", Role: types.AnswerAggregateRoleSupportingCoverage, GroundingPolicy: types.ClaimGroundingHard, ProvenanceLane: types.ObservationProvenanceArtifactSpan, SourceRef: ref, ClaimKey: predicate, Predicate: predicate, Subject: subject, Object: "complete", Summary: description, ObservedAt: now.Format(time.RFC3339Nano), Confidence: 1}
	var publication types.RuntimeMeasurementPublication
	var text strings.Builder
	switch view {
	case tracequery.ViewPacketInventory:
		result := *query.Payload.PacketInventory
		if result.Status != "complete" {
			return types.ToolResult{ToolName: t.Name(), Summary: fmt.Sprintf("Packet inventory incomplete: %s at byte %d after %d valid records. This is not a zero-packet or complete-capture result. Partial raw record facts: %s", result.Failure.Code, result.Failure.Offset, result.PacketCount, payloadRef), RawRef: payloadRef, Timestamp: time.Now()}, nil
		}
		minTime, maxTime := packetTimestamp(result.MinTimestamp), packetTimestamp(result.MaxTimestamp)
		fmt.Fprintf(&text, "summary[0] PCAP packet inventory: source=%s; status=complete; records=%d; members=%d; omitted=%d. Epoch seconds min=%s max=%s (%s precision); captured frame bytes=%d; original frame bytes=%d; truncated records=%d. These lengths are not transport payload or physical bandwidth. No scheduler clock alignment, PID or thread identity.\n", path, result.PacketCount, len(result.Members), result.OmittedPackets, minTime, maxTime, result.Header.Resolution, result.CapturedBytes, result.OriginalBytes, result.TruncatedPackets)
		fmt.Fprintln(&text, packetRetentionScope)
		publication = packetInventoryPublication(r, result, &text)
		for i, row := range result.Members {
			fmt.Fprintf(&text, "members[%d] Record %d @ byte %d: epoch=%s; captured/original=%d/%d bytes; protocol=%s; %s:%s -> %s:%s; direction=%s; decode=%s; decoder_prefix_limited=%t; capture_truncated=%t.\n", i, row.Ordinal, row.FileOffset, row.Timestamp.Decimal, row.CapturedBytes, row.OriginalBytes, row.Protocol, packetString(row.SourceAddress), packetPort(row.SourcePort), packetString(row.DestinationAddress), packetPort(row.DestinationPort), row.Direction, row.DecodeStatus, row.DecoderPrefixLimited, row.Truncated)
		}
		fmt.Fprintf(&text, "Full native payload: %s. Reuse the native packet_inventory_observation summary/members/distribution selectors for factual presentation; member preview does not replace the complete record inventory.\n", payloadRef)
	case tracequery.ViewPacketFlows:
		result := *query.Payload.PacketFlows
		if result.Target != nil {
			fmt.Fprintln(&text, description, "下列记录、端点组合、帧字节和时间仅限命中部分。")
		}
		if result.Status != "complete" || result.FlowCount == nil {
			reason := "incomplete group coverage"
			if result.Failure != nil {
				reason = fmt.Sprintf("%s at byte %d", result.Failure.Code, result.Failure.Offset)
			}
			return types.ToolResult{ToolName: t.Name(), Summary: text.String() + fmt.Sprintf("Packet endpoint query partial: %s; in-scope records=%d, tracked groups=%d, group budget exceeded=%t. Neither a complete census nor global Top N is published. Partial original facts: %s", reason, result.PacketCount, result.TrackedFlowCount, result.GroupBudgetExceeded, payloadRef), RawRef: payloadRef, Timestamp: time.Now()}, nil
		}
		fmt.Fprintf(&text, "summary[0] PCAP endpoint groups: source=%s; status=complete; records=%d; grouped records=%d; ungrouped records=%d; endpoint groups=%d; query-retained groups=%d; query-omitted groups=%d; captured/original frame bytes=%d/%d. Ordering is captured frame bytes descending. Epoch observation bounds=%s..%s (%s precision). Groups are not sessions, connections or requests; frame lengths are not payload.\n", path, result.PacketCount, result.GroupedPackets, result.UngroupedPackets, *result.FlowCount, len(result.Members), result.OmittedTrackedFlows, result.CapturedBytes, result.OriginalBytes, packetTimestamp(result.MinTimestamp), packetTimestamp(result.MaxTimestamp), result.Header.Resolution)
		fmt.Fprintln(&text, packetRetentionScope)
		for _, flow := range result.Members {
			fmt.Fprintf(&text, "%s %s A=%s B=%s: records=%d captured/original=%d/%d bytes; A-to-B=%d B-to-A=%d same-endpoint=%d.\n", flow.Protocol, packetFlowDomain(flow), packetFlowEndpoint(flow.EndpointA), packetFlowEndpoint(flow.EndpointB), flow.Stats.Packets, flow.Stats.CapturedBytes, flow.Stats.OriginalBytes, flow.AToB.Packets, flow.BToA.Packets, flow.SameEndpoint.Packets)
		}
		publication = packetFlowsPublication(r, result)
		var views []string
		for _, table := range publication.Tables {
			views = append(views, string(table.View))
		}
		fmt.Fprintf(&text, "Full native payload: %s. Reuse packet_flows_observation %s selectors from this query; no copied rows are needed.\n", payloadRef, strings.Join(views, "/"))
	case tracequery.ViewPacketDNS:
		publication = unit.packetDNSPublication(r, *query.Payload.PacketDNS)
		writePacketMeasurementPreview(&text, view, publication)
	case tracequery.ViewPacketTCPHandshakes:
		publication = unit.packetTCPHandshakesPublication(r, *query.Payload.PacketTCPHandshakes)
		writePacketMeasurementPreview(&text, view, publication)
	case tracequery.ViewPacketTCPFirstByte:
		publication = unit.packetTCPFirstBytePublication(r, *query.Payload.PacketTCPFirstByte)
		writePacketMeasurementPreview(&text, view, publication)
	case tracequery.ViewPacketTCPThroughput:
		publication = unit.packetTCPThroughputPublication(r, *query.Payload.PacketTCPThroughput)
		writePacketMeasurementPreview(&text, view, publication)
	case tracequery.ViewPacketTCPOverlaps:
		tcp := query.Payload.PacketTCPOverlaps
		publication = unit.packetTCPOverlapsPublication(r, *tcp)
		writePacketMeasurementPreview(&text, view, publication)
		if tcp.Omitted > 0 && tcp.Shown < pcapinput.MaxLimit {
			fmt.Fprintf(&text, "To inspect more overlaps use the same source and view with limit=%d. Never infer identities from omitted rows.\n", pcapinput.MaxLimit)
		}
	}
	preview, rawRef := StoreBlob(ctx, t.Name(), text.String())
	if rawRef == "" {
		rawRef = payloadRef
	}
	r.SourceRef.RawRef = rawRef
	publication.Source = r.SourceRef
	data, err := json.Marshal(publication)
	if err != nil || len(data) > packetPublicationLimit {
		return types.ToolResult{ToolName: t.Name(), Summary: "Packet publication exceeds the bounded native receipt; no truncated publication was accepted", RawRef: payloadRef, Timestamp: now}, nil
	}
	r.RichNotes = []string{types.TraceNoteKeyRuntimeMeasurement + "=" + string(data)}
	sealed, ok := types.PublishRuntimeRawMeasurement(r)
	if !ok {
		return types.ToolResult{ToolName: t.Name(), Summary: "Packet raw-fact publication validation failed", RawRef: payloadRef, Timestamp: now}, nil
	}
	if err := query.ValidateCurrentSource(); err != nil {
		return types.ToolResult{ToolName: t.Name(), Summary: err.Error(), RawRef: payloadRef, Timestamp: now}, nil
	}
	// Keep the limit in the query identity. Only a complete, source-checked
	// native result can also witness exact summary display equivalence.
	sealed = types.PublishRuntimePacketSummaryIdentity(sealed, query.SourceVersionToken(), payload)
	return types.ToolResult{ToolName: t.Name(), Success: true, Summary: preview, RawRef: rawRef, Timestamp: now, Observations: []types.ObservationRecord{sealed}, TraceQuerySourceRead: types.TraceQueryPhysicalSourceReadCandidate(path)}, nil
}

// The tool preview and answer table share exactly the same row indices,
// values, units and scope notes. Physical packet numbers are one-based.
func writePacketMeasurementPreview(text *strings.Builder, view string, p types.RuntimeMeasurementPublication) {
	fmt.Fprintf(text, "PCAP %s: complete; observation_id=%s. Reuse these native views and zero-based row indices; packet numbers are not row indices.\n", view, p.ObservationID)
	seen := make(map[string]bool)
	for _, t := range p.Tables {
		if len(t.Rows) == 0 {
			continue
		}
		annotations := t.RowAnnotations()
		rowNotes := make(map[string]bool)
		for _, note := range annotations {
			rowNotes[note] = true
		}
		for _, note := range t.Notes {
			if !seen[note] && !rowNotes[note] {
				fmt.Fprintln(text, note)
				seen[note] = true
			}
		}
		fmt.Fprintf(text, "%s %s: %s\n", t.View, t.Label, strings.Join(t.Columns, " | "))
		for j, row := range t.Rows {
			fmt.Fprintf(text, "[%d] %s\n", j, strings.Join(row, " | "))
			if len(annotations) > 0 && (j+1 == len(annotations) || annotations[j] != annotations[j+1]) {
				fmt.Fprintln(text, annotations[j])
			}
		}
	}
}

func packetTimestamp(t *pcapinput.Timestamp) string {
	if t == nil {
		return "未知（没有包记录）"
	}
	return t.Decimal
}
func packetPort(p *uint16) string {
	if p == nil {
		return "未知"
	}
	return strconv.Itoa(int(*p))
}
func packetString(s string) string {
	if s == "" {
		return "未知"
	}
	return s
}
func packetUint32(p *uint32) string {
	if p == nil {
		return "未知"
	}
	return strconv.FormatUint(uint64(*p), 10)
}

// Decode is a partition of the scan, not of the retained rows. Only the
// decoder's explicit status can place a record in a layer; protocol, frame
// size and equal totals in other views are not interchangeable witnesses.
func packetDecodeCoverage(p tracewire.PacketInventoryResult) string {
	if p.Status != "complete" || p.PacketCount == 0 {
		return ""
	}
	remaining := p.PacketCount
	var transport, network, other uint64
	for _, s := range p.DecodeStatuses {
		if s.Count > remaining {
			return ""
		}
		remaining -= s.Count
		switch s.Label {
		case "transport_header_decoded":
			transport += s.Count
		case "network_protocol_only":
			network += s.Count
		default:
			other += s.Count
		}
	}
	if remaining != 0 {
		return ""
	}
	return fmt.Sprintf("全件按解码状态：解至传输层头 %d 条，仅识别网络协议 %d 条，其他解码状态 %d 条。不代表解出应用内容。", transport, network, other)
}

func packetInventoryPublication(r types.ObservationRecord, p tracewire.PacketInventoryResult, preview io.Writer) types.RuntimeMeasurementPublication {
	notes := []string{"来源：" + p.SourcePath, fmt.Sprintf("完整文件扫描得到%d条包记录；查询保留明细%d条，省略%d条。完整记录扫描不证明抓包未丢包或业务网络活动完整。", p.PacketCount, len(p.Members), p.OmittedPackets), "时间为PCAP原生epoch秒，精度=" + p.Header.Resolution + "；不映射到Trace调度时间窗。时间范围是记录观察范围，不是用户查询窗或响应耗时。", "captured为记录中保留的帧字节，original为记录报告的原始帧字节；不相加，不等于传输层payload、应用字节、硬件带宽或线程等待。", "协议按已观察头字段解码；未知/截断保留，分片不猜端口；方向仅Linux cooked记录类型证明，Ethernet方向未知。每条ordinal/byte_offset独立，重复字节不去重。接口索引不是进程或线程身份。"}
	notes = append(notes, packetRetentionScope, fmt.Sprintf("每条记录最多解码前%d字节；解码前缀受限与原始抓包截断分别记录，不把未读取的payload解释为零或完整协议内容。", pcapinput.PacketPrefixBytes))
	table := func(view types.RuntimeMeasurementView, label string, columns []string) types.RuntimeMeasurementTable {
		return types.RuntimeMeasurementTable{ObservationID: r.ID, View: view, Label: label, Columns: columns, Notes: append([]string(nil), notes...)}
	}
	summary := table(types.RuntimeMeasurementSummary, "抓包完整记录清单", []string{"包记录数", "文件字节数", "captured帧字节", "original帧字节", "截断包数", "最早epoch秒", "最晚epoch秒", "首条epoch秒", "末条epoch秒", "倒序记录数", "链路类型", "原始链路字段", "snaplen字节", "字节序"})
	summary.DefaultPresentation = true
	summary.Rows = [][]string{{fmt.Sprint(p.PacketCount), fmt.Sprint(p.SourceBytes), fmt.Sprint(p.CapturedBytes), fmt.Sprint(p.OriginalBytes), fmt.Sprint(p.TruncatedPackets), packetTimestamp(p.MinTimestamp), packetTimestamp(p.MaxTimestamp), packetTimestamp(p.FirstTimestamp), packetTimestamp(p.LastTimestamp), fmt.Sprint(p.OutOfOrderPackets), fmt.Sprint(p.Header.LinkType), fmt.Sprintf("0x%08x", p.Header.LinkTypeWord), fmt.Sprint(p.Header.Snaplen), p.Header.ByteOrder}}
	members := table(types.RuntimeMeasurementMembers, "抓包记录明细（查询保留）", []string{"序号", "文件字节偏移", "epoch秒", "captured帧字节", "original帧字节", "是否截断", "协议", "源地址", "源端口", "目的地址", "目的端口", "记录方向", "接口索引", "cooked包类型", "解码状态", "是否分片", "解码前缀受限"})
	for _, row := range p.Members {
		members.Rows = append(members.Rows, []string{fmt.Sprint(row.Ordinal), fmt.Sprint(row.FileOffset), row.Timestamp.Decimal, fmt.Sprint(row.CapturedBytes), fmt.Sprint(row.OriginalBytes), fmt.Sprint(row.Truncated), row.Protocol, packetString(row.SourceAddress), packetPort(row.SourcePort), packetString(row.DestinationAddress), packetPort(row.DestinationPort), row.Direction, packetUint32(row.InterfaceIndex), packetPort(row.PacketType), row.DecodeStatus, fmt.Sprint(row.Fragmented), fmt.Sprint(row.DecoderPrefixLimited)})
	}
	distribution := table(types.RuntimeMeasurementDistribution, "抓包完整记录分类", []string{"分类维度", "已观察类别", "包记录数"})
	for _, group := range []struct {
		label, dimension string
		counts           []pcapinput.Count
	}{{"协议", "Protocol", p.Protocols}, {"解码状态", "Decode", p.DecodeStatuses}, {"记录方向", "Direction", p.Directions}} {
		for _, row := range group.counts {
			// Use the emitted row address, never a per-dimension counter.
			fmt.Fprintf(preview, "%s[%d] %s %s: %d records.\n", distribution.View, len(distribution.Rows), group.dimension, row.Label, row.Count)
			distribution.RowLabels = append(distribution.RowLabels, group.label+" / "+row.Label)
			distribution.Rows = append(distribution.Rows, []string{group.label, row.Label, fmt.Sprint(row.Count)})
		}
	}
	distribution.Notes = append(distribution.Notes, "协议、解码状态、记录方向各自分完全部记录；同一维度各项可相加，不同维度的计数不能相加。协议分布不是连接数或并发深度。")
	out := types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef, Tables: []types.RuntimeMeasurementTable{summary, members, distribution}}
	if p.Status == "complete" && p.TruncatedPackets <= p.PacketCount {
		split := fmt.Sprintf("全件清点：查询保留 %d/%d 条，省略 %d 条。采集截断 %d 条，未截断 %d 条。采集截断指 captured 小于 original，与解码前缀受限、查询省略无关。", len(p.Members), p.PacketCount, p.OmittedPackets, p.TruncatedPackets, p.PacketCount-p.TruncatedPackets)
		if len(p.DecodeStatuses) != 0 {
			split += "解码状态见分类表，不能从记录总数或未截断数推算。"
		}
		if addPacketGroupNotes(out, 0, 1, []string{split}) {
			fmt.Fprintln(preview, split)
		}
	}
	if split := packetDecodeCoverage(p); split != "" {
		classification := &out.Tables[2]
		classification.Notes = append(distribution.Notes, split)
		if fitsPacketPublication(out) {
			fmt.Fprintln(preview, split)
		} else {
			classification.Notes = distribution.Notes
		}
	}
	return out
}

// Reserve the longer payload path for the pending preview ref. Optional
// annotations must never displace original rows or weaken the final bound.
func fitsPacketPublication(p types.RuntimeMeasurementPublication) bool {
	p.Source.RawRef = p.Source.PayloadRef
	b, err := json.Marshal(p)
	return err == nil && len(b) <= packetPublicationLimit
}

// Bind one keyed note per complete group of consecutive producer rows.
func addPacketGroupNotes(p types.RuntimeMeasurementPublication, index, groupSize int, notes []string) bool {
	t := &p.Tables[index]
	if groupSize < 1 || len(notes) == 0 || len(notes)*groupSize != len(t.Rows) || len(t.RowNoteIndices) != 0 {
		return false
	}
	plain := *t
	t.AppendRowNotes(notes)
	slots := t.RowNoteIndices
	t.RowNoteIndices = make([]int, 0, len(t.Rows))
	for _, slot := range slots {
		for range groupSize {
			t.RowNoteIndices = append(t.RowNoteIndices, slot)
		}
	}
	if !fitsPacketPublication(p) {
		*t = plain
		return false
	}
	return true
}
