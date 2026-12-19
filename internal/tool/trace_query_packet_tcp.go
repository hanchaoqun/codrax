package tool

import (
	"fmt"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// TripleCount comes from the full scan after tuple reuse checks. A member
// preview cannot witness an all-capture duration distribution or failure rate.
func packetTCPHandshakesPublication(r types.ObservationRecord, p pcapinput.TCPHandshakesResult) types.RuntimeMeasurementPublication {
	const scope = "按采集接口和双向端点核对序号与确认号，仅统计同一流内唯一发起、连续匹配的 SYN、反向 SYN-ACK 和第三包 ACK。未入选不代表连接失败；本视图不统计未配对流的数量或占比。"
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
		Columns: []string{"SYN 包号", "SYN-ACK 包号", "第三包 ACK 包号", "SYN → SYN-ACK (ms)", "SYN-ACK → ACK (ms)", "SYN → ACK 总计 (ms)"},
		Notes:   append(notes, fmt.Sprintf("包号从 1 开始；按 SYN 包号顺序查询保留 %d/%d 组。首段仅到 SYN-ACK，三包总时差为两段之和。", p.ShownTriples, p.TripleCount)),
	}
	nanos := p.TimeUnit == "nanoseconds"
	for _, m := range p.Members {
		members.Rows = append(members.Rows, []string{
			fmt.Sprint(m.SYNRecord), fmt.Sprint(m.SYNACKRecord), fmt.Sprint(m.ThirdACKRecord),
			packetElapsedMillis(m.SYNToSYNACK, nanos), packetElapsedMillis(m.SYNACKToThirdACK, nanos), packetElapsedMillis(m.SYNToThirdACK, nanos),
		})
	}
	out.Tables = append(out.Tables, members)
	return out
}
