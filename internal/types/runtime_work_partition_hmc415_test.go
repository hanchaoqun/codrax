package types

import "testing"

func TestHMC415WorkReceiptKeepsArtifactPartition(t *testing.T) {
	var set TraceCausalProjectionSet
	for _, label := range []string{"first/capture", "second/capture"} {
		set.Projections = append(set.Projections, TraceCausalProjection{
			ArtifactPath: label, ArtifactLabel: label,
			SemanticSpans: []TraceCausalProjectionNode{{
				EvidenceID: label + "#1", SpanName: "upload", Subject: "main", Unit: "ms", Value: "2",
			}},
		})
	}
	contract := buildRuntimeWorkRelationContractFromProjection(ObservationLedgerInput{}, ObservationLedger{}, set)
	if contract == nil || len(contract.Rows) != 2 {
		t.Fatalf("expected two independent partitions: %+v", contract)
	}
	for _, row := range contract.Rows {
		if row.ObservationID != row.ArtifactLabel+"#1" {
			t.Fatalf("lost source partition: %+v", row)
		}
	}
}
