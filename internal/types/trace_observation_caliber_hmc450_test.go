package types

import "testing"

func TestHMC450AuthorityAndReaderUnits(t *testing.T) {
	for _, tc := range []struct{ value, unit, authority, reader string }{
		{" unavailable ", " status ", "unavailable", "unavailable"},
		{" 4340 ", TraceObservationUnitCompositeScore, "4340composite_score", "4340"},
		{"3.4", "ms", "3.4ms", "3.4ms"},
		{" ", "ms", "", ""},
	} {
		r := ObservationRecord{Value: tc.value, Unit: tc.unit}
		v := traceObservationCoverageRecordView(r, "")
		if got := FormatObservationAuthorityValue(r); got != tc.authority || v.Value != tc.reader {
			t.Errorf("value=%q unit=%q: authority %q, reader %q", tc.value, tc.unit, got, v.Value)
		}
	}
}
