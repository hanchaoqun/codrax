package tool

import (
	"fmt"
	"strconv"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The preview cap belongs to native windows, never individual directions.
// Keep one typed row per rate pair; do not sum the preview for the totals.
func packetTCPThroughputPublication(r types.ObservationRecord, p pcapinput.TCPThroughputResult) types.RuntimeMeasurementPublication {
	return packetMillis.packetTCPThroughputPublication(r, p)
}

func (u packetDurationUnit) packetTCPThroughputPublication(r types.ObservationRecord, p pcapinput.TCPThroughputResult) types.RuntimeMeasurementPublication {
	elapsed := func(ticks uint64) string { return u.elapsed(ticks, p.TimeUnit == "nanoseconds") }
	notes := []string{"来源：" + r.SourceRef.Path,
		"从最早 TCP 数据包起分窗，边界包归下一窗，末窗到最后数据包为止。空窗仅指未见数据。",
		"按接口、连接实例和方向跨窗识别首次与重复出现的序列位置。重复不证明重传或丢包，也不能判定对端是否已收到；抓包速率不代表交付、应用吞吐或链路容量。", packetRetentionScope, packetTimingScope}
	summary := types.RuntimeMeasurementTable{
		ObservationID: r.ID, View: types.RuntimeMeasurementSummary, DefaultPresentation: true, Label: "全件 TCP 数据量与分窗范围",
		Columns: []string{"抓包总记录", "TCP 包", "有数据的 TCP 包", "负载 B", "其中重复 B", "其中首见 B", "首末数据间隔 " + u.label(), "标称窗宽 " + u.label(), "总窗数", "保留窗数", "省略窗数"},
		Rows:    [][]string{{fmt.Sprint(p.PacketCount), fmt.Sprint(p.TCPPackets), fmt.Sprint(p.DataPackets), fmt.Sprint(p.DataBytes), fmt.Sprint(p.RepeatedBytes), fmt.Sprint(p.DistinctBytes), elapsed(p.ObservedSpan), elapsed(p.WindowWidth), fmt.Sprint(p.WindowCount), fmt.Sprint(p.Shown), fmt.Sprint(p.Omitted)}},
		Notes:   notes,
	}
	out := types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef, Tables: []types.RuntimeMeasurementTable{summary}}
	if len(p.Members) == 0 {
		return out
	}
	members := types.RuntimeMeasurementTable{
		ObservationID: r.ID, View: types.RuntimeMeasurementMembers, Label: "各窗 TCP 负载与首见数据速率",
		Columns: []string{"起点偏移 " + u.label(), "实测窗长 " + u.label(), "发送方", "数据包数", "负载 B", "其中重复 B", "其中首见 B", "负载 kbit/s", "首见 kbit/s"},
		Notes:   append(notes, "每窗分三组。只在能唯一确定建连到首次关闭的范围区分发起方与对端，其余归未定。速率用实测窗长计算，窗长为零时为 —，不是零速率。"),
	}
	rate := func(v *float64) string {
		if v == nil {
			return "—"
		}
		return strconv.FormatFloat(*v, 'f', -1, 64)
	}
	var subtotals []string
	for i, w := range p.Members {
		appendRate := func(label string, d pcapinput.TCPDataRate) {
			members.Rows = append(members.Rows, []string{elapsed(w.StartOffset), elapsed(w.ObservedDuration), label, fmt.Sprint(d.DataPackets), fmt.Sprint(d.DataBytes), fmt.Sprint(d.RepeatedBytes), fmt.Sprint(d.DistinctBytes), rate(d.PayloadKbps), rate(d.DistinctKbps)})
		}
		appendRate("发起方", w.Initiator)
		appendRate("对端", w.Peer)
		appendRate("未定", w.Unattributed)
		total := w.Total(p.TimeUnit)
		share := "—"
		if total.DistinctBytes > 0 {
			known := w.Initiator.DistinctBytes + w.Peer.DistinctBytes
			share = fmt.Sprintf("%d/%d（%.3f%%）", known, total.DistinctBytes, 100*float64(known)/float64(total.DistinctBytes))
		}
		subtotals = append(subtotals, fmt.Sprintf("起点 %s %s，行 %d–%d 三组合计：%d 包，负载 %d B（%s kbit/s），重复 %d B，首见 %d B（%s kbit/s）；发起方与对端合计首见占比 %s。",
			elapsed(w.StartOffset), u.label(), i*3, i*3+2, total.DataPackets, total.DataBytes, rate(total.PayloadKbps), total.RepeatedBytes, total.DistinctBytes, rate(total.DistinctKbps), share))
	}
	out.Tables = append(out.Tables, members)
	// A subtotal is not a fourth contribution or another selectable table.
	addPacketGroupNotes(out, 1, 3, subtotals)
	return out
}
