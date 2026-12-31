package tool

import (
	"fmt"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Exact capture ticks, including zero and timestamps beyond float64 integer
// precision. Fractional digits follow the source precision, not a rounded RTT.
func packetDNSMillis(ticks uint64, unit string) string {
	return packetMillis.elapsed(ticks, unit == "capture_ns")
}

func (u packetDurationUnit) packetDNSPublication(r types.ObservationRecord, p pcapinput.DNSResult) types.RuntimeMeasurementPublication {
	const scope = "只统计带非零接口编号、未分片、可解码单个未压缩问题的 UDP/53 数据报。包号从 1 开始。未见回复不证明超时、失败或丢包。"
	table := func(view types.RuntimeMeasurementView, label string, columns ...string) types.RuntimeMeasurementTable {
		return types.RuntimeMeasurementTable{ObservationID: r.ID, View: view, Label: label, Columns: columns, Notes: []string{"来源：" + r.SourceRef.Path, scope, packetRetentionScope, packetTimingScope}}
	}
	summary := table(types.RuntimeMeasurementSummary, "DNS 请求与回复统计", "抓包总记录", "请求", "回复", "有效配对", "未见回复的请求", "无对应请求的回复", "歧义请求", "歧义回复", "时钟倒序配对", "解码排除的候选")
	summary.DefaultPresentation = true
	summary.Rows = [][]string{{fmt.Sprint(p.CaptureRecords), fmt.Sprint(p.RequestRecords), fmt.Sprint(p.ResponseRecords), fmt.Sprint(p.UniquePairs), fmt.Sprint(p.UnansweredRequestCount), fmt.Sprint(p.OrphanResponses), fmt.Sprint(p.AmbiguousRequests), fmt.Sprint(p.AmbiguousResponses), fmt.Sprint(p.InvalidTimePairs), fmt.Sprint(p.UnsupportedDNSRecords)}}
	distribution := table(types.RuntimeMeasurementDistribution, "DNS 请求到回复耗时", "分位", "有效配对总数", "升序位次", "请求包号", "回复包号", "耗时 ("+u.label()+")")
	distribution.Notes = append(distribution.Notes, "对全部有效配对按耗时升序，按最近秩取实测包对；相同耗时按请求包号排序。")
	for _, q := range p.Percentiles {
		distribution.Rows = append(distribution.Rows, []string{fmt.Sprintf("P%d", q.Percentile), fmt.Sprint(p.UniquePairs), fmt.Sprint(q.Rank), fmt.Sprint(q.RequestRecord), fmt.Sprint(q.ResponseRecord), u.elapsed(q.Elapsed, p.Unit == "capture_ns")})
	}
	if len(p.Percentiles) == 0 {
		summary.Notes = append(summary.Notes, "没有可计时配对，分位耗时未知，不是 0 "+u.label()+"。")
	}
	members := table(types.RuntimeMeasurementMembers, "DNS 请求记录预览", "观测结果", "请求包号", "回复包号", "耗时 ("+u.label()+")")
	members.Notes = append(members.Notes, fmt.Sprintf("两组分别按请求包号保留明细：未见回复 %d/%d，有效配对 %d/%d。分位数不以预览行计算。", len(p.UnansweredRequestRecords), p.UnansweredRequestCount, len(p.Members), p.UniquePairs))
	for _, n := range p.UnansweredRequestRecords {
		members.Rows = append(members.Rows, []string{"未见回复", fmt.Sprint(n), "—", "—"})
	}
	for _, q := range p.Members {
		members.Rows = append(members.Rows, []string{"有效配对", fmt.Sprint(q.RequestRecord), fmt.Sprint(q.ResponseRecord), u.elapsed(q.Elapsed, p.Unit == "capture_ns")})
	}
	return types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef, Tables: []types.RuntimeMeasurementTable{summary, distribution, members}}
}
