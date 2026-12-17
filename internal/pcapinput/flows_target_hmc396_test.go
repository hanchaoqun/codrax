package pcapinput

import (
	"encoding/binary"
	"net/netip"
	"testing"
)

func TestHMC396PacketTargetDomainAndScope(t *testing.T) {
	ip := netip.MustParseAddr("192.0.2.1")
	v4 := ipv4UDP()
	self := ipv4UDP()
	copy(self[16:20], self[12:16])
	fragment := ipv4UDP()
	binary.BigEndian.PutUint16(fragment[6:8], 0x2000)
	mapped := hmc306IPv6(17, "::ffff:192.0.2.1", "::ffff:192.0.2.2", 1234, 4321)
	data := captureBytes(binary.BigEndian, true, 101, 65535, mapped, v4, self, fragment, hmc306Reverse(v4, 4), []byte{0x45})
	// A late matching packet has an earlier clock than the preceding ones.
	binary.BigEndian.PutUint32(data[24+16+len(mapped)+3*(16+len(v4))+4:], 0)
	path := putCapture(t, data)
	got, err := StreamFlowsForTarget(t.Context(), path, 1, &ip)
	if err != nil || got.Target == nil || got.Target.ScannedPackets != 6 || got.Target.NonmatchingPackets != 1 || got.Target.UnresolvedPackets != 1 ||
		got.PacketCount != 4 || got.GroupedPackets != 3 || got.UngroupedPackets != 1 || got.FlowCount == nil || *got.FlowCount != 2 ||
		got.OmittedTrackedFlows != 1 || len(got.Members) != 1 || got.Members[0].AToB.Packets != 1 || got.Members[0].BToA.Packets != 1 ||
		got.CapturedBytes != 112 || got.OriginalBytes != 112 || got.OutOfOrderPackets != 1 ||
		got.FirstTimestamp.Fraction != 35119 || got.LastTimestamp.Fraction != 0 || got.MaxTimestamp.Fraction != 35121 || got.MinTimestamp.Fraction != 0 {
		t.Fatalf("target population or direction mismatch: %+v %v", got, err)
	}
	all, err := StreamFlows(t.Context(), path, 64)
	if err != nil || all.Target != nil || all.PacketCount != 6 || all.Members[0].ID != got.Members[0].ID {
		t.Fatal("filter altered unfiltered inventory or physical group identity", err)
	}
	v6 := netip.MustParseAddr("::ffff:c000:201")
	got, err = StreamFlowsForTarget(t.Context(), path, 64, &v6)
	if err != nil || got.PacketCount != 1 || got.Members[0].IPVersion != 6 || got.Target.IP != "::ffff:192.0.2.1" {
		t.Fatal("mapped IPv6 and native IPv4 collapsed")
	}
	miss := netip.MustParseAddr("192.0.2.253")
	got, err = StreamFlowsForTarget(t.Context(), path, 64, &miss)
	if err != nil || got.Target.NonmatchingPackets != 5 || got.Target.UnresolvedPackets != 1 || got.PacketCount != 0 || got.MinTimestamp != nil || got.LastTimestamp != nil || got.CapturedBytes != 0 || *got.FlowCount != 0 {
		t.Fatal("unresolved record treated as a definite miss or unfiltered bytes leaked")
	}
}

func TestHMC396PacketTargetBeforeGroupBudget(t *testing.T) {
	var frames [][]byte
	for i := 0; i <= MaxFlowGroups; i++ {
		p := ipv4UDP()
		binary.BigEndian.PutUint16(p[20:], uint16(i))
		frames = append(frames, p)
	}
	last := ipv4UDP()
	last[15] = 253
	path := putCapture(t, captureBytes(binary.LittleEndian, false, 101, 65535, append(frames, last)...))
	hit := netip.MustParseAddr("192.0.2.253")
	got, err := StreamFlowsForTarget(t.Context(), path, 1, &hit)
	if err != nil || got.Status != "complete" || got.GroupBudgetExceeded || got.PacketCount != 1 || got.Target.NonmatchingPackets != MaxFlowGroups+1 || *got.FlowCount != 1 {
		t.Fatal("unrelated groups consumed matching-group budget", err)
	}
	other := netip.MustParseAddr("192.0.2.1")
	got, err = StreamFlowsForTarget(t.Context(), path, 1, &other)
	if err != nil || got.Status != "partial" || !got.GroupBudgetExceeded || got.FlowCount != nil || got.PacketCount != MaxFlowGroups+1 || got.Target.NonmatchingPackets != 1 || got.UngroupedPackets != 1 || got.Target.ScannedPackets != MaxFlowGroups+2 {
		t.Fatal("budget exhaustion returned completion or stopped full scan", err)
	}
}
