package types

import (
	"strings"
	"testing"
)

func TestHMC418ExactStatisticsWithinCausalTolerance(t *testing.T) {
	p := b1619WindowProfile(1, 1.01)
	for _, tc := range []struct {
		start, end       float64
		contained, exact bool
	}{
		{1, 1.01, true, true},
		{1.000001, 1.01, true, false},
		{1, 1.009999, true, false},
		{.999999, 1.01, false, false},
		{1, 1.010001, false, false},
	} {
		s := ResolveTraceQueryWindowScope(p, tc.start, tc.end)
		if s.Role != TraceQueryWindowScopeRequestedPrincipal || p.ContainsMeasurementWindow(tc.start, tc.end) != tc.contained {
			t.Errorf("wrong alignment or containment: %+v", s)
		}
		if _, ok := p.matchMeasurementWindow(tc.start, tc.end); ok != tc.exact || strings.Contains(s.Format("zh"), "与指定范围一致") != tc.exact {
			t.Errorf("exact coverage and disclosure disagree: %s", s.Format("zh"))
		}
	}
	near := &RuntimeArtifactScopeProfile{RequestedScope: RuntimeArtifactScopeExplicitWindow, TimeWindows: []RuntimeArtifactTimeWindow{
		b1626Window(1, 1.01, "first"), b1626Window(1.000001, 1.01, "second"),
	}}
	if i, ok := near.matchMeasurementWindow(1, 1.01); ok || i != -1 {
		t.Fatal("near duplicate gained a unique owner")
	}
}
