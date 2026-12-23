package skill

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestHMC436PacketFirstByteTeaching(t *testing.T) {
	count := 0
	for _, row := range TraceQueryViewTeachings() {
		if row.View == "packet_tcp_first_byte" {
			count++
			if !strings.Contains(row.Params, "no target or Trace filters") || row.When != tracequery.PacketTCPFirstByteTeaching {
				t.Errorf("first data guide drifted: %+v", row)
			}
		}
	}
	if count != 1 {
		t.Errorf("got %d first byte guides", count)
	}
}
