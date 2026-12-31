package tool

import (
	"fmt"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Count each packet against the union of prior sequence positions. Even
// complete totals don't authorize naming candidates outside the retained rows.
func (u packetDurationUnit) packetTCPOverlapsPublication(r types.ObservationRecord, p pcapinput.TCPOverlapsResult) types.RuntimeMeasurementPublication {
	const scope = "同接口同方向按已观察的连接起止分段。逐包与此前数据序号范围的并集比较，重叠部分逐包累加，不是去重的内容字节。仅能关联到唯一已核建连的重叠包列作重传候选；抓包也可能重复，不能据此认定内容相同、发生重传或丢包。抓包点重见序号不表示对端已收到，也不能证明未收到。"
	notes := []string{"来源：" + r.SourceRef.Path, scope, packetRetentionScope, packetTimingScope}
	summary := types.RuntimeMeasurementTable{
		ObservationID: r.ID, View: types.RuntimeMeasurementSummary, DefaultPresentation: true,
		Label: "TCP 数据序号重叠统计", Columns: []string{"抓包总记录", "TCP 包数", "TCP 有数据包数", "TCP 数据字节", "重叠包数", "重叠字节", "其中重传候选包数", "候选包的重叠字节", "查询保留重叠包数", "查询省略重叠包数"},
		Rows:  [][]string{{fmt.Sprint(p.PacketCount), fmt.Sprint(p.TCPPackets), fmt.Sprint(p.DataPackets), fmt.Sprint(p.DataBytes), fmt.Sprint(p.OverlapPackets), fmt.Sprint(p.RepeatedBytes), fmt.Sprint(p.CandidatePackets), fmt.Sprint(p.CandidateBytes), fmt.Sprint(p.Shown), fmt.Sprint(p.Omitted)}},
		Notes: notes,
	}
	out := types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef, Tables: []types.RuntimeMeasurementTable{summary}}
	if len(p.Members) == 0 {
		return out
	}
	members := types.RuntimeMeasurementTable{
		ObservationID: r.ID, View: types.RuntimeMeasurementMembers, Label: "TCP 数据序号重叠明细",
		Columns: []string{"当前包号", "首见包号", "两包间隔 (" + u.label() + ")", "当前包数据字节", "重叠字节", "候选对应的 SYN 包号"},
	}
	retained := uint64(0)
	for _, m := range p.Members {
		syn := "—"
		if m.SYNRecord != 0 {
			syn = fmt.Sprint(m.SYNRecord)
			retained++
		}
		members.Rows = append(members.Rows, []string{fmt.Sprint(m.Record), fmt.Sprint(m.PriorRecord), u.elapsed(m.Elapsed, p.TimeUnit == "nanoseconds"), fmt.Sprint(m.PayloadBytes), fmt.Sprint(m.RepeatedBytes), syn})
	}
	members.Notes = append(notes, fmt.Sprintf("包号从 1 开始，按当前包号排序。首见包及间隔仅对应本包最低重叠序号位置。SYN 栏为 — 的不列为候选；查询保留候选 %d/%d 个。", retained, p.CandidatePackets))
	out.Tables = append(out.Tables, members)
	u.addRanges(out, p.TimeUnit, "当前包", packetIntervalColumn{"两包间隔", p.IntervalRange()})
	return out
}

// TripleCount comes from the full scan after tuple reuse checks. A member
// preview cannot witness an all-capture duration distribution or failure rate.
func packetTCPHandshakesPublication(r types.ObservationRecord, p pcapinput.TCPHandshakesResult) types.RuntimeMeasurementPublication {
	return packetMillis.packetTCPHandshakesPublication(r, p)
}

func (u packetDurationUnit) packetTCPHandshakesPublication(r types.ObservationRecord, p pcapinput.TCPHandshakesResult) types.RuntimeMeasurementPublication {
	const scope = "按采集接口和双向端点核对序号与确认号，仅统计同一流内唯一发起、连续匹配的 SYN、反向 SYN-ACK 和第三包 ACK。握手组数不能代替发起方数据组数，也不代表服务端数量；不能按包号把中间包归入同一流。未入选不代表连接失败；本视图不统计未配对流的数量或占比。"
	notes := []string{"来源：" + r.SourceRef.Path, scope, packetRetentionScope, packetTimingScope}
	summary := types.RuntimeMeasurementTable{
		ObservationID: r.ID, View: types.RuntimeMeasurementSummary, DefaultPresentation: true,
		Label: "TCP 三次握手统计", Columns: []string{"抓包总记录", "符合条件的完整握手", "查询保留握手数", "查询省略握手数"},
		Rows:  [][]string{{fmt.Sprint(p.PacketCount), fmt.Sprint(p.TripleCount), fmt.Sprint(p.ShownTriples), fmt.Sprint(p.OmittedTriples)}},
		Notes: notes,
	}
	out := types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef, Tables: []types.RuntimeMeasurementTable{summary}}
	if len(p.Members) == 0 {
		return out
	}
	members := types.RuntimeMeasurementTable{
		ObservationID: r.ID, View: types.RuntimeMeasurementMembers, Label: "TCP 三次握手包号及分段耗时",
		Columns: []string{"SYN 包号", "SYN-ACK 包号", "第三包 ACK 包号", "SYN → SYN-ACK (" + u.label() + ")", "SYN-ACK → ACK (" + u.label() + ")", "SYN → ACK 总计 (" + u.label() + ")"},
		Notes:   append(notes, fmt.Sprintf("包号从 1 开始；按 SYN 包号顺序查询保留 %d/%d 组。首段仅到 SYN-ACK，三包总时差为两段之和。", p.ShownTriples, p.TripleCount)),
	}
	nanos := p.TimeUnit == "nanoseconds"
	for _, m := range p.Members {
		members.Rows = append(members.Rows, []string{
			fmt.Sprint(m.SYNRecord), fmt.Sprint(m.SYNACKRecord), fmt.Sprint(m.ThirdACKRecord),
			u.elapsed(m.SYNToSYNACK, nanos), u.elapsed(m.SYNACKToThirdACK, nanos), u.elapsed(m.SYNToThirdACK, nanos),
		})
	}
	out.Tables = append(out.Tables, members)
	first, second, total := p.IntervalRanges()
	u.addRanges(out, p.TimeUnit, "SYN",
		packetIntervalColumn{"SYN → SYN-ACK", first},
		packetIntervalColumn{"SYN-ACK → ACK", second},
		packetIntervalColumn{"SYN → ACK 总计", total})
	return out
}
