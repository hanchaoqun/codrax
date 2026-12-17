package tracequery

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestNetworkMechanismsMeasureOnlyLocalCallStates(t *testing.T) {
	data, err := os.ReadFile("testdata/network_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	trace := string(data)
	without := func(text string, terms ...string) string {
		var kept strings.Builder
		for _, line := range strings.SplitAfter(text, "\n") {
			excluded := false
			for _, term := range terms {
				excluded = excluded || strings.Contains(line, term)
			}
			if !excluded {
				kept.WriteString(line)
			}
		}
		return kept.String()
	}
	type split struct{ running, sleep, d, io float64 }
	all := map[string]split{
		"network_connect":       {sleep: 2},
		"network_dns":           {sleep: 2},
		"network_processing":    {running: 7},
		"network_response_wait": {io: 3},
		"network_tls":           {d: 2},
	}
	asyncOnly := without(trace, "tracing_mark_write: B", "tracing_mark_write: E")
	asyncKnownOperation := strings.ReplaceAll(asyncOnly, "HttpRequest_42", "SSL_do_handshake")
	requestShell := strings.NewReplacer("S|100|HttpRequest_42|42", "B|100|HttpRequest_42", "F|100|HttpRequest_42|42", "E").Replace(asyncOnly)
	notOperations := strings.NewReplacer("H:OHOS::NetStack::HttpExec::RequestCallback", "comment HttpExec::RequestCallback",
		"java.net.Socket#connect", "Socket#connectAsync", "libc::getaddrinfo", "lookup getaddrinfo", "java.net.InetAddress#getAllByName", "InetAddress.getAllByNameCache",
		"SSL_do_handshake", "SSL_do_handshake_internal", "java.net.SocketInputStream.read", "SocketInputStream.readAhead").Replace(trace)
	const net = "        net-100 (100) [001] .... "
	shortCalls := strings.NewReplacer(
		net+"5.003000: sched_switch", net+"5.002000: tracing_mark_write: B|100|getaddrinfo\n"+net+"5.003000: sched_switch",
		"5.005000: sched_wakeup", "5.003600: sched_wakeup",
		net+"5.007000: sched_switch", net+"5.006300: tracing_mark_write: E\n"+net+"5.006500: tracing_mark_write: B|100|getaddrinfo\n"+net+"5.007000: sched_switch",
		"5.009000: sched_wakeup", "5.007600: sched_wakeup",
		net+"5.012000: sched_switch", net+"5.010500: tracing_mark_write: E\n"+net+"5.012000: sched_switch",
	).Replace(without(trace, "tracing_mark_write:"))
	for _, tc := range []struct {
		name, input string
		pid         int
		start, end  float64
		want        map[string]split
	}{
		{"five local stages", trace, 100, 5, 5.020, all},
		{"same physical TID with guest marker PID", strings.ReplaceAll(trace, "B|100|", "B|3420|"), 100, 5, 5.020, all},
		{"exactly one millisecond of callback Running", trace, 100, 5.001, 5.002, map[string]split{"network_processing": {running: 1}}},
		{"callback Sleep is not processing", trace, 100, 5.003, 5.005, map[string]split{"network_dns": {sleep: 2}, "network_connect": {sleep: 2}}},
		{"direct DNS and connect each meet one millisecond", trace, 100, 5.003, 5.004, map[string]split{"network_dns": {sleep: 1}, "network_connect": {sleep: 1}}},
		{"Runnable contributes to neither route", trace, 100, 5.005, 5.006, nil},
		{"async request marker and cookie cannot prove request attribution", asyncOnly, 100, 5, 5.020, nil},
		{"closed generic request marker cannot prove a phase or dependency", requestShell, 100, 5, 5.020, nil},
		{"async exact TLS name still does not prove thread work", asyncKnownOperation, 100, 5, 5.020, nil},
		{"other thread overlaps the calls", trace, 200, 5, 5.020, nil},
		{"unclosed thread calls", without(trace, "tracing_mark_write: E"), 100, 5, 5.020, nil},
		{"lookalike labels", notOperations, 100, 5, 5.020, nil},
		{"no scheduler state evidence", without(trace, "sched_"), 100, 5, 5.020, nil},
		{"two subthreshold calls cannot be pooled for admission", shortCalls, 100, 5, 5.020, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := buildTraceIndex(t, "network-mechanisms.ftrace", tc.input)
			q := normalizeQuery(idx, Query{View: "root_cause_rank", PID: tc.pid, TimeStart: tc.start, TimeEnd: tc.end, TimeStartSet: true, TimeEndSet: true})
			comm := "net"
			if tc.pid == 200 {
				comm = "worker"
			}
			target := ThreadRef{PID: tc.pid, TGID: tc.pid, Comm: comm}
			stats := ComputeWindowStats(idx, q)
			items := measureNetworkMechanisms(idx, q, target, stats, newChainQueryCache(idx, q.runCancel))
			if len(items) != len(tc.want) {
				for _, item := range items {
					t.Log(item.Type, item.Summary)
				}
				t.Fatalf("got %d phases, want %v", len(items), tc.want)
			}
			seen := map[string]bool{}
			for _, item := range items {
				want, ok := tc.want[item.Type]
				basis := RootCauseOnChainBasisSelfWallClockInterval
				if want.running > 0 {
					basis = RootCauseOnChainBasisSelfDeterministicSpan
				}
				if !ok || seen[item.Type] || item.Thread.PID != tc.pid || item.OnChainBasis != basis || item.SpanName == "" ||
					len(item.MemberLineRanges) == 0 || item.RunningMs != want.running || item.SleepMs != want.sleep || item.DStateMs != want.d ||
					item.IOWaitMs != want.io || RootCauseRankItemEffectiveImpactMs(item) != want.running+want.sleep+want.d+want.io ||
					!strings.Contains(item.Summary, "end-to-end latency") {
					t.Fatalf("incorrect phase %s with state split running=%g sleep=%g d=%g io=%g and basis %s: %s", item.Type,
						item.RunningMs, item.SleepMs, item.DStateMs, item.IOWaitMs, item.OnChainBasis, item.Summary)
				}
				if item.Type == "network_dns" && len(item.MemberLineRanges) != 2 {
					t.Fatalf("both nested DNS markers should support one deduplicated amount: %+v", item.MemberLineRanges)
				}
				seen[item.Type] = true
			}
		})
	}
}

func TestNetworkMechanismsRankFiveLocalPhases(t *testing.T) {
	trace, err := os.ReadFile("testdata/network_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	idx := buildTraceIndex(t, "network-mechanisms-rank.ftrace", string(trace))
	q := Query{PID: 100, TimeStart: 5, TimeEnd: 5.020, TimeStartSet: true, TimeEndSet: true, Limit: 16}
	rank := BuildRootCauseRank(idx, q)
	got := map[string]float64{}
	for _, item := range rank.Items {
		switch item.Type {
		case types.TraceNetworkConnect, types.TraceNetworkDNS, types.TraceNetworkProcessing, types.TraceNetworkResponseWait, types.TraceNetworkTLS:
			if item.Rank <= 0 || item.ChainRelevance != "on_chain" || got[item.Type] > 0 {
				t.Fatalf("phase %s did not retain its independent rank: rank=%d tier=%s relevance=%s", item.Type, item.Rank, item.Tier, item.ChainRelevance)
			}
			got[item.Type] = RootCauseRankItemEffectiveImpactMs(item)
		case "network_wait", "network_transfer":
			t.Fatalf("a local-call capture cannot prove a request cause: %s", item.Type)
		}
	}
	if len(got) != 5 || got[types.TraceNetworkConnect] != 2 || got[types.TraceNetworkDNS] != 2 || got[types.TraceNetworkProcessing] != 7 ||
		got[types.TraceNetworkResponseWait] != 3 || got[types.TraceNetworkTLS] != 2 {
		t.Fatalf("incorrect independently ranked phase measurements: %v", got)
	}
	q.View = "window_stats"
	states := Run(idx, q).TargetWindowStates
	if states == nil || states.DeterministicRunningStatus != types.TraceRunningWorkMeasured || math.Abs(states.DeterministicRunningMs-7) > 1e-6 {
		t.Fatalf("the target Running account did not retain the same 7 ms of HTTP callback work: %+v", states)
	}
}
