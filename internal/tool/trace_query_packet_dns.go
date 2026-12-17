package tool

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Exact capture ticks, including zero and timestamps beyond float64 integer
// precision. Fractional digits follow the source precision, not a rounded RTT.
func packetDNSMillis(ticks uint64, unit string) string {
	if unit == "capture_ns" {
		return fmt.Sprintf("%d.%06d", ticks/1000000, ticks%1000000)
	}
	return fmt.Sprintf("%d.%03d", ticks/1000, ticks%1000)
}

func packetDNSPublication(r types.ObservationRecord, p pcapinput.DNSResult) types.RuntimeMeasurementPublication {
	const scope = "只统计带非零接口编号、未分片、可解码单个未压缩问题的 UDP/53 数据报。包号从 1 开始。时间差来自抓包时钟，不代表服务端处理、应用耗时或线程等待。未见回复不证明超时、失败或丢包。"
	table := func(view types.RuntimeMeasurementView, label string, columns ...string) types.RuntimeMeasurementTable {
		return types.RuntimeMeasurementTable{ObservationID: r.ID, View: view, Label: label, Columns: columns, Notes: []string{"来源：" + r.SourceRef.Path, scope}}
	}
	summary := table(types.RuntimeMeasurementSummary, "DNS 请求与回复统计", "抓包总记录", "请求", "回复", "有效配对", "未见回复的请求", "无对应请求的回复", "歧义请求", "歧义回复", "时钟倒序配对", "解码排除的候选")
	summary.DefaultPresentation = true
	summary.Rows = [][]string{{fmt.Sprint(p.CaptureRecords), fmt.Sprint(p.RequestRecords), fmt.Sprint(p.ResponseRecords), fmt.Sprint(p.UniquePairs), fmt.Sprint(p.UnansweredRequestCount), fmt.Sprint(p.OrphanResponses), fmt.Sprint(p.AmbiguousRequests), fmt.Sprint(p.AmbiguousResponses), fmt.Sprint(p.InvalidTimePairs), fmt.Sprint(p.UnsupportedDNSRecords)}}
	distribution := table(types.RuntimeMeasurementDistribution, "DNS 请求到回复耗时", "分位", "有效配对总数", "升序位次", "请求包号", "回复包号", "耗时 (ms)")
	distribution.Notes = append(distribution.Notes, "对全部有效配对按耗时升序，按最近秩取实测包对；相同耗时按请求包号排序。")
	for _, q := range p.Percentiles {
		distribution.Rows = append(distribution.Rows, []string{fmt.Sprintf("P%d", q.Percentile), fmt.Sprint(p.UniquePairs), fmt.Sprint(q.Rank), fmt.Sprint(q.RequestRecord), fmt.Sprint(q.ResponseRecord), packetDNSMillis(q.Elapsed, p.Unit)})
	}
	if len(p.Percentiles) == 0 {
		summary.Notes = append(summary.Notes, "没有可计时配对，分位耗时未知，不是 0 ms。")
	}
	members := table(types.RuntimeMeasurementMembers, "DNS 请求记录预览", "观测结果", "请求包号", "回复包号", "耗时 (ms)")
	members.Notes = append(members.Notes, fmt.Sprintf("两组分别按请求包号预览：未见回复 %d/%d，有效配对 %d/%d。分位数不以预览行计算。", len(p.UnansweredRequestRecords), p.UnansweredRequestCount, len(p.Members), p.UniquePairs))
	for _, n := range p.UnansweredRequestRecords {
		members.Rows = append(members.Rows, []string{"未见回复", fmt.Sprint(n), "—", "—"})
	}
	for _, q := range p.Members {
		members.Rows = append(members.Rows, []string{"有效配对", fmt.Sprint(q.RequestRecord), fmt.Sprint(q.ResponseRecord), packetDNSMillis(q.Elapsed, p.Unit)})
	}
	return types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef, Tables: []types.RuntimeMeasurementTable{summary, distribution, members}}
}

func writeDNSPreview(text *strings.Builder, p types.RuntimeMeasurementPublication) {
	fmt.Fprintf(text, "PCAP packet_dns: complete; observation_id=%s. Reuse these native views and zero-based row indices; packet numbers are not row indices.\n", p.ObservationID)
	seen := make(map[string]bool)
	for _, t := range p.Tables {
		if len(t.Rows) == 0 {
			continue
		}
		for _, note := range t.Notes {
			if !seen[note] {
				fmt.Fprintln(text, note)
				seen[note] = true
			}
		}
		fmt.Fprintf(text, "%s %s: %s\n", t.View, t.Label, strings.Join(t.Columns, " | "))
		for j, row := range t.Rows {
			fmt.Fprintf(text, "[%d] %s\n", j, strings.Join(row, " | "))
		}
	}
}
