package tool

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracewire"
	"github.com/hanchaoqun/codrax/internal/types"
)

func packetFlowEndpoint(e tracewire.PacketFlowEndpoint) string {
	return net.JoinHostPort(e.Address, strconv.Itoa(int(e.Port)))
}

func packetFlowDomain(f tracewire.PacketFlow) string {
	var tags []string
	for _, v := range f.VLANs {
		tags = append(tags, fmt.Sprintf("0x%04x:%d", v.TPID, v.ID))
	}
	vlan := "无标签"
	if len(tags) > 0 {
		vlan = strings.Join(tags, "/")
	}
	return fmt.Sprintf("link=%d; interface=%s; VLAN=%s; IPv%d", f.LinkType, packetUint32(f.InterfaceIndex), vlan, f.IPVersion)
}

func packetFlowsPublication(r types.ObservationRecord, p tracewire.PacketFlowsResult) types.RuntimeMeasurementPublication {
	notes := []string{"来源：" + p.SourcePath, fmt.Sprintf("完整扫描%d条记录，%d条可归组、%d条未归组；共%d个双向端点组合，展示%d组、省略%d组。每组先对完整记录聚合，再按captured帧字节降序展示。", p.PacketCount, p.GroupedPackets, p.UngroupedPackets, p.TrackedFlowCount, len(p.Members), p.OmittedTrackedFlows), "A/B按端点规范顺序命名，不表示客户端/服务端；双向组合不证明连接、会话或请求响应。来源代次、链路、接口已知性、VLAN栈、IP版本、协议及端点均独立分组。", "两种字节数分别是captured帧字节和original报告帧字节，不相加，不等于传输层载荷、业务字节或硬件带宽。方向零包表示本文件未观察到该方向记录；缺时间保持未知，不推断网络未发生。", "epoch秒保原始精度=" + p.Header.Resolution + "；最早/最晚是相应记录观察范围，不是查询窗、连接持续时间或响应时长。不与Trace时钟自动对齐，不授进程、线程、等待或因果权限。", "A→B/B→A方向不同于Linux cooked incoming/outgoing。分片、未知端口或解码不足按原因未归组；合法端口0保留。完整文件扫描不证明采集未丢包；抓包截断和解码前缀受限分别计数。"}
	table := func(view types.RuntimeMeasurementView, label string, columns []string) types.RuntimeMeasurementTable {
		return types.RuntimeMeasurementTable{ObservationID: r.ID, View: view, Label: label, Columns: columns, Notes: append([]string(nil), notes...)}
	}
	summary := table(types.RuntimeMeasurementSummary, "抓包端点组合统计", []string{"全部记录", "已归组记录", "未归组记录", "端点组合数", "展示组合数", "省略组合数", "文件字节", "captured帧字节", "original帧字节", "截断记录", "最早epoch秒", "最晚epoch秒"})
	summary.DefaultPresentation = true
	summary.Rows = [][]string{{fmt.Sprint(p.PacketCount), fmt.Sprint(p.GroupedPackets), fmt.Sprint(p.UngroupedPackets), fmt.Sprint(p.TrackedFlowCount), fmt.Sprint(len(p.Members)), fmt.Sprint(p.OmittedTrackedFlows), fmt.Sprint(p.SourceBytes), fmt.Sprint(p.CapturedBytes), fmt.Sprint(p.OriginalBytes), fmt.Sprint(p.TruncatedPackets), packetTimestamp(p.MinTimestamp), packetTimestamp(p.MaxTimestamp)}}
	members := table(types.RuntimeMeasurementMembers, "端点组合与逐方向统计（有限组预览）", []string{"展示组", "观察域", "协议", "端点A", "端点B", "方向", "包数", "captured帧字节", "original帧字节", "最早epoch秒", "最晚epoch秒", "截断包数", "解码前缀受限包数"})
	for i, flow := range p.Members {
		directions := []struct {
			label string
			stats tracewire.PacketFlowStats
		}{{"A→B", flow.AToB}, {"B→A", flow.BToA}}
		if flow.EndpointA == flow.EndpointB {
			directions = []struct {
				label string
				stats tracewire.PacketFlowStats
			}{{"同端点", flow.SameEndpoint}}
		}
		for _, direction := range directions {
			s := direction.stats
			members.Rows = append(members.Rows, []string{fmt.Sprint(i + 1), packetFlowDomain(flow), flow.Protocol, packetFlowEndpoint(flow.EndpointA), packetFlowEndpoint(flow.EndpointB), direction.label, fmt.Sprint(s.Packets), fmt.Sprint(s.CapturedBytes), fmt.Sprint(s.OriginalBytes), packetTimestamp(s.MinTimestamp), packetTimestamp(s.MaxTimestamp), fmt.Sprint(s.TruncatedPackets), fmt.Sprint(s.DecoderPrefixLimitedPackets)})
		}
	}
	distribution := table(types.RuntimeMeasurementDistribution, "未归组记录原因", []string{"原因", "记录数", "captured帧字节", "original帧字节", "最早epoch秒", "最晚epoch秒"})
	for _, u := range p.Ungrouped {
		distribution.Rows = append(distribution.Rows, []string{u.Reason, fmt.Sprint(u.Stats.Packets), fmt.Sprint(u.Stats.CapturedBytes), fmt.Sprint(u.Stats.OriginalBytes), packetTimestamp(u.Stats.MinTimestamp), packetTimestamp(u.Stats.MaxTimestamp)})
	}
	return types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef, Tables: []types.RuntimeMeasurementTable{summary, members, distribution}}
}
