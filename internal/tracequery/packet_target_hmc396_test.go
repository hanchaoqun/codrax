package tracequery

import (
	"net/netip"
	"testing"
)

func TestHMC396PacketTargetReceipt(t *testing.T) {
	path := hmc308Capture(t, nil)
	ip := netip.MustParseAddr("192.0.2.253")
	for _, view := range []string{ViewPacketInventory, ViewPacketDNS, "event_search"} {
		if _, err := StreamPacketQueryForTarget(t.Context(), path, view, 1, &ip); err == nil {
			t.Fatal("selector ignored for", view)
		}
	}
	for _, invalid := range []netip.Addr{{}, netip.MustParseAddr("fe80::1%eth0")} {
		if _, err := StreamPacketQueryForTarget(t.Context(), path, ViewPacketFlows, 1, &invalid); err == nil {
			t.Fatal("invalid selector ignored")
		}
	}
	q, err := StreamPacketQueryForTarget(t.Context(), path, ViewPacketFlows, 1, &ip)
	if err != nil || q.ValidateCurrentSource() != nil {
		t.Fatal(err)
	}
	p := q.Payload.PacketFlows
	if p.Status != "complete" || p.Target == nil || p.Target.ScannedPackets != 0 || p.Target.IP != ip.String() || p.FlowCount == nil || *p.FlowCount != 0 {
		t.Fatal("empty capture lost selector", p)
	}
	p.Target.IP = "192.0.2.254"
	if q.ValidateCurrentSource() == nil {
		t.Fatal("another selector retained receipt")
	}
	p.Target = nil
	if q.ValidateCurrentSource() == nil {
		t.Fatal("dropping scope retained receipt")
	}
}
