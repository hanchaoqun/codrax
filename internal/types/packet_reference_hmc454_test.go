package types

import (
	"strings"
	"testing"
)

func TestHMC454PacketScope(t *testing.T) {
	for _, u := range []runtimeMeasurementReferenceUse{
		runtimeMeasurementReferenceDNS, runtimeMeasurementReferenceTCPHandshakes,
		runtimeMeasurementReferenceTCPFirstByte, runtimeMeasurementReferenceTCPOverlaps,
	} {
		limit, cite := u.policy(RuntimeMeasurementMembers)
		if !cite || !strings.Contains(limit, "time differences neither imply missing packets nor locate delay") {
			t.Errorf("unscoped record interval: %s", limit)
		}
	}
	for _, v := range []RuntimeMeasurementView{RuntimeMeasurementSummary, RuntimeMeasurementMembers} {
		limit, cite := runtimeMeasurementReferenceTCPOverlaps.policy(v)
		if !cite || !strings.Contains(limit, "do not establish sequence holes, equal content, retransmission or loss") {
			t.Errorf("unscoped overlap: %s", limit)
		}
	}
}
