package tool

import (
	"fmt"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func packetTCPFirstBytePublication(r types.ObservationRecord, p pcapinput.TCPFirstByteResult) types.RuntimeMeasurementPublication {
	return packetMillis.packetTCPFirstBytePublication(r, p)
}

// The scan counts nested populations before retaining members. Every
// anchored stream start is itself reverse data, so both intervals exist
// exactly on WithReverseStart. Equal packet IDs imply equal capture ticks;
// for distinct IDs we need every later-start witness, not a sample.
func packetFirstByteCoverage(p pcapinput.TCPFirstByteResult) string {
	same := p.WithReverseStart - p.StartSeenLater
	counts := fmt.Sprintf("全件可用开局 %d 组：两项间隔均有值 %d 组（同包 %d、异包 %d），仅首见间隔有值 %d 组（起点间隔缺测），两项均缺 %d 组（其中未见发起首数据包 %d 组）。",
		p.EligibleOpenings, p.WithReverseStart, same, p.StartSeenLater, p.WithFirstReverse-p.WithReverseStart,
		p.EligibleOpenings-p.WithFirstReverse, p.EligibleOpenings-p.WithInitiatorData)
	if p.WithReverseStart == 0 {
		return counts + "无可比较的间隔。"
	}
	var later, tied uint64
	for _, m := range p.Members {
		first, start := m.FirstReverse, m.ReverseStreamStart
		if first == nil || start == nil || first.FromInitiator == nil || start.FromInitiator == nil || start.Record <= first.Record {
			continue
		}
		later++
		if *first.FromInitiator == *start.FromInitiator {
			tied++
		}
	}
	if later != p.StartSeenLater {
		return counts + fmt.Sprintf("异包明细仅保留 %d/%d 组，不能确定全件间隔相等的组数。", later, p.StartSeenLater)
	}
	return counts + fmt.Sprintf("仅在两项有值的组内比较：间隔相等 %d 组、不同 %d 组。", same+tied, later-tied)
}

func (u packetDurationUnit) packetTCPFirstBytePublication(r types.ObservationRecord, p pcapinput.TCPFirstByteResult) types.RuntimeMeasurementPublication {
	notes := []string{"来源：" + r.SourceRef.Path,
		"每组观察至首个 FIN/RST（含），未见则至文件末包。截止只限定查找范围，不能解释缺测原因。排除、可用开局及发起方数据组数以首见汇总为准，不能用握手数替代。数据指 TCP 载荷；载荷和纯 ACK 都不证明应用请求或响应。从发起首数据包起分别计至随后首个反向数据包和偏移 0 的反向流起点。起点若在发起前已见，不计起点间隔。未见不代表超时；等时不等于同包。" + packetFirstByteCoverage(p),
		packetRetentionScope, packetTimingScope}
	summary := types.RuntimeMeasurementTable{
		ObservationID: r.ID, View: types.RuntimeMeasurementSummary, DefaultPresentation: true, Label: "TCP 建连后的数据首见统计",
		Columns: []string{"抓包总记录", "TCP 包数", "TCP 有数据包数", "三包记录组数", "排除组数", "可用开局数", "见发起方数据", "随后见反向数据", "随后见反向流起点", "其中与首个反向数据同包", "其中起点在后续包", "查询保留开局", "查询省略开局"},
		Rows:    [][]string{{fmt.Sprint(p.PacketCount), fmt.Sprint(p.TCPPackets), fmt.Sprint(p.DataPackets), fmt.Sprint(p.TripleCount), fmt.Sprint(p.ExcludedTriples), fmt.Sprint(p.EligibleOpenings), fmt.Sprint(p.WithInitiatorData), fmt.Sprint(p.WithFirstReverse), fmt.Sprint(p.WithReverseStart), fmt.Sprint(p.WithReverseStart - p.StartSeenLater), fmt.Sprint(p.StartSeenLater), fmt.Sprint(p.Shown), fmt.Sprint(p.Omitted)}},
		Notes:   notes,
	}
	out := types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef, Tables: []types.RuntimeMeasurementTable{summary}}
	if len(p.Members) == 0 {
		return out
	}
	members := types.RuntimeMeasurementTable{
		ObservationID: r.ID, View: types.RuntimeMeasurementMembers, Label: "逐次建连的首个数据包与反向流起点",
		Columns: []string{"SYN 包号", "SYN-ACK 包号", "第三包 ACK 包号", "关闭包号", "发起首包（偏移 B）", "未见发起数据时的反向首包（偏移 B）", "发起后反向首包（偏移 B）", "首见间隔 " + u.label(), "反向流起点包（偏移 B）", "起点间隔 " + u.label()},
		Notes:   append(notes, "按 SYN 包号排序，包号从 1 开始。括号内是数据在本方向流内的起始位置，不是包长，间隔从发起首数据包算起。— 表示未见或无可算间隔，0 是实测零。时间相同以包号区分。"),
	}
	for _, m := range p.Members {
		closeAt := "—"
		if m.CloseRecord != 0 {
			closeAt = fmt.Sprint(m.CloseRecord)
		}
		members.Rows = append(members.Rows, []string{
			fmt.Sprint(m.SYNRecord), fmt.Sprint(m.SYNACKRecord), fmt.Sprint(m.ThirdACKRecord), closeAt,
			firstPacketPoint(m.InitiatorData), firstPacketPoint(m.UnanchoredReverse), firstPacketPoint(m.FirstReverse), u.firstPacketInterval(m.FirstReverse, p.TimeUnit),
			firstPacketPoint(m.ReverseStreamStart), u.firstPacketInterval(m.ReverseStreamStart, p.TimeUnit),
		})
	}
	out.Tables = append(out.Tables, members)
	first, start := p.IntervalRanges()
	u.addRanges(out, p.TimeUnit, "SYN", packetIntervalColumn{"首见间隔", first}, packetIntervalColumn{"起点间隔", start})
	if p.Status == "complete" {
		details := make([]string, len(p.Members))
		for i, m := range p.Members {
			details[i] = packetMissingInterval(m, p.PacketCount)
		}
		// Empty slots keep original row addresses. Neither unretained
		// exceptions nor optional notes may displace the range or raw rows.
		out.Tables[1].AppendRowDetails("", details)
		if len(out.Tables[1].RowDetailOffsets) != 0 && !fitsPacketPublication(out) {
			out.Tables[1] = members
		}
	}
	return out
}

// A close is the inclusive limit of this query, not proof of a fully
// captured session. Keep an earlier peer packet separate from a missing one.
func packetMissingInterval(m pcapinput.TCPFirstByte, last uint64) string {
	var reason string
	switch {
	case m.InitiatorData == nil:
		reason = "未见发起首数据，无法起算"
	case m.FirstReverse == nil:
		reason = "发起后未见反向数据"
	case m.ReverseStreamStart == nil:
		reason = "未见反向流起点"
	case m.ReverseStreamStart.FromInitiator == nil:
		reason = "反向流起点早于发起首数据，不能起算该间隔"
	default:
		return ""
	}
	stop, source := m.CloseRecord, "关闭包，含"
	if stop == 0 {
		stop, source = last, "文件末包"
	}
	return fmt.Sprintf("SYN %d，截止包 %d（%s）：%s。", m.SYNRecord, stop, source, reason)
}

func firstPacketPoint(point *pcapinput.TCPDataPoint) string {
	if point == nil {
		return "—"
	}
	return fmt.Sprintf("%d（%d）", point.Record, point.StreamOffset)
}

func (u packetDurationUnit) firstPacketInterval(point *pcapinput.TCPDataPoint, unit string) string {
	if point == nil || point.FromInitiator == nil {
		return "—"
	}
	return u.elapsed(*point.FromInitiator, unit == "nanoseconds")
}
