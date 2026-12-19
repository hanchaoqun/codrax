package skill

import (
	"strings"
	"testing"
)

func TestHMC432PacketOverlapsTeaching(t *testing.T) {
	for _, row := range TraceQueryViewTeachings() {
		if row.View == "packet_tcp_overlaps" {
			if !strings.Contains(row.Params, "no target or Trace filters") || !strings.Contains(row.When, "not proof of retransmission or packet loss") {
				t.Errorf("incomplete packet overlap teaching: %+v", row)
			}
			return
		}
	}
	t.Fatal("missing native packet overlap view")
}
