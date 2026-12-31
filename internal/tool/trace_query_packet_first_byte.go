package tool

import (
	"fmt"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// All counts come from the full scan. An anchored offset-zero point is
// either the first reverse packet or a later record, even on a clock tie.
func packetTCPFirstBytePublication(r types.ObservationRecord, p pcapinput.TCPFirstByteResult) types.RuntimeMeasurementPublication {
	return packetMillis.packetTCPFirstBytePublication(r, p)
}

func (u packetDurationUnit) packetTCPFirstBytePublication(r types.ObservationRecord, p pcapinput.TCPFirstByteResult) types.RuntimeMeasurementPublication {
	notes := []string{"来源：" + r.SourceRef.Path,
		"以可唯一归属的三次握手为单位，按包序观察到关闭包（含）或采集结束。只统计发起方首个数据包之后看到的反向数据和反向流起点（偏移 0）。先于发起方数据观察到的流起点不计入；未见不代表超时。",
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
		Columns: []string{"SYN 包号", "SYN-ACK 包号", "第三包 ACK 包号", "关闭包号", "发起首包（偏移 B）", "发起前反向首包（偏移 B）", "发起后反向首包（偏移 B）", "首见间隔 " + u.label(), "反向流起点包（偏移 B）", "起点间隔 " + u.label()},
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
	return out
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
