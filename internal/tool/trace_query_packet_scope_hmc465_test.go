package tool

import (
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Same capture, three retention sizes used in the original run. The complete
// status distribution survives even when none of its rare records are shown.
func TestHMC465PacketScopeReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original SLL2 capture")
	}
	for _, limit := range []int{10, 32, 64} {
		r, contract := packetReceipt440(t, path, "packet_inventory", limit)
		coverage := fmt.Sprintf("查询保留 %d/6101 条，省略 %d 条", limit, 6101-limit)
		if !strings.Contains(r.Summary, coverage) || !strings.Contains(r.Summary, "完整扫描不等于完整解码") {
			t.Errorf("limit=%d: inventory scan/retention boundary missing from tool preview", limit)
		}
		seen := 0
		for _, table := range contract.Choices() {
			seen++
			basis, ok := table.NativeSourceTitleBasis()
			if !ok || !basis.RequireCitedRows || !strings.Contains(basis.ReferenceLimit, "decode") ||
				!strings.Contains(basis.ReferenceLimit, "retained") || !strings.Contains(basis.ReferenceLimit, "shown") ||
				!strings.Contains(strings.Join(table.Notes, " "), "完整扫描不等于完整解码") {
				t.Errorf("limit=%d: incomplete source scope for %s: %s", limit, table.View, basis.ReferenceLimit)
			}
			switch table.View {
			case types.RuntimeMeasurementSummary:
				if a := table.RowAnnotations(); len(a) != 1 || !strings.Contains(a[0], coverage) || !strings.Contains(a[0], "解码状态见分类") {
					t.Errorf("limit=%d: summary lacks its own retention and a separate breakdown locator", limit)
				}
			case types.RuntimeMeasurementDistribution:
				const split = "解至传输层头 5963 条，仅识别网络协议 138 条，其他解码状态 0 条"
				notes := strings.Join(table.Notes, " ")
				if !strings.Contains(notes, split) || !strings.Contains(r.Summary, split) ||
					len(table.Rows) != 7 || strings.Join(table.Rows[3], " ") != "解码状态 transport_header_decoded 5963" ||
					strings.Join(table.Rows[4], " ") != "解码状态 network_protocol_only 138" {
					t.Errorf("limit=%d: independent native decode subtotal or original distribution addresses missing", limit)
				}
			case types.RuntimeMeasurementMembers:
				if len(table.Rows) != limit {
					t.Fatal("inventory retention changed")
				}
			}
		}
		if seen != 3 {
			t.Fatal("lost a native table")
		}
	}
	for _, tc := range []struct{ view, want, limit string }{
		{"packet_tcp_handshakes", "握手组数不能代替发起方数据组数", "not initiator data"},
		{"packet_tcp_first_byte", "发起方数据组数以首见汇总为准", "initiator data counts"},
	} {
		r, contract := packetReceipt440(t, path, tc.view, 7)
		for _, table := range contract.Choices() {
			basis, ok := table.NativeSourceTitleBasis()
			if !ok || !strings.Contains(basis.ReferenceLimit, tc.limit) || !strings.Contains(r.Summary, tc.want) ||
				!strings.Contains(strings.Join(table.Notes, " "), tc.want) {
				t.Errorf("%s/%s: missing operand owner", tc.view, table.View)
			}
		}
	}
}

// The omitted record is neither a network-only packet nor a decoded transport
// header. A complete scan and equal captured/original lengths do not change it.
func TestHMC465PacketDecodeException(t *testing.T) {
	path := hmc303PCAP(t)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	binary.BigEndian.PutUint16(data[24+16+48+16:], 0x1234)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	r, contract := packetReceipt440(t, path, "packet_inventory", 1)
	for _, want := range []string{"查询保留 1/2 条，省略 1 条", "采集截断 0 条", "解至传输层头 1 条，仅识别网络协议 0 条，其他解码状态 1 条", "unknown_network_protocol"} {
		if !strings.Contains(r.Summary, want) {
			t.Errorf("missing %s", want)
		}
	}
	for _, tab := range contract.Choices() {
		if tab.View != types.RuntimeMeasurementDistribution {
			continue
		}
		for i, note := range tab.Notes {
			if strings.Contains(note, "其他解码状态 1 条") {
				tab.Notes[i] = "changed"
				if tab.HasNativeRawFacts() {
					t.Fatal("changed scope retained native authority")
				}
				return
			}
		}
	}
	t.Fatal("no retained native decode note")
}
