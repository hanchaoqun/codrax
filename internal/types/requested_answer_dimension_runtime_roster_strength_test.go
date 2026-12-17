package types

import (
	"reflect"
	"testing"
)

func TestNormalizeRuntimeRosterRequiredIdentity(t *testing.T) {
	const raw = "optionally show the read pairs; list the read pairs as required"
	const optionalQuote, requiredQuote = "optionally show the read pairs", "list the read pairs as required"
	axes := []struct{ k, v string }{{"layer", "block"}, {"endpoint_family", "block_rq"}, {"device", "8,0"}, {"operation", "R"}}
	child := func(reverse bool) *RuntimeRosterRequest {
		group := map[string]string{}
		for i := range axes {
			j := i
			if reverse {
				j = len(axes) - 1 - i
			}
			group[axes[j].k] = axes[j].v
		}
		return &RuntimeRosterRequest{Level: "group_members", PopulationID: "accepted_io_pairs", ParentGroup: group}
	}
	groups := &RuntimeRosterRequest{Level: "query_groups", PopulationID: RuntimeIOInFlightGroupsPredicate}
	dim := func(r *RuntimeRosterRequest, required bool) RequestedAnswerDimension {
		d := RequestedAnswerDimension{Label: "roster", Role: RequestedAnswerDimensionMemberSet, Required: required, RuntimeRoster: r}
		if required {
			d.Index, d.SourceQuote = 7, requiredQuote
		} else {
			d.Index, d.SourceQuote = 2, optionalQuote
		}
		return d
	}
	weakChild, strongChild := dim(child(false), false), dim(child(true), true)
	weakGroups, strongGroups := dim(groups, false), dim(groups, true)
	weakFlat, strongFlat := dim(nil, false), dim(nil, true)
	weakOther, strongOther := weakFlat, strongFlat
	weakOther.Role, strongOther.Role = RequestedAnswerDimensionOther, RequestedAnswerDimensionOther
	unanchored := strongChild
	unanchored.SourceQuote = "This was never asked"

	for _, tc := range []struct {
		name          string
		first, second RequestedAnswerDimension
		want          []RequestedAnswerDimension
	}{
		{"child optional then required", weakChild, strongChild, []RequestedAnswerDimension{strongChild}},
		{"child required then optional", strongChild, weakChild, []RequestedAnswerDimension{strongChild}},
		{"query groups optional then required", weakGroups, strongGroups, []RequestedAnswerDimension{strongGroups}},
		{"query groups required then optional", strongGroups, weakGroups, []RequestedAnswerDimension{strongGroups}},
		{"flat then typed are independent", weakFlat, strongChild, []RequestedAnswerDimension{weakFlat, strongChild}},
		{"typed then flat are independent", strongChild, weakFlat, []RequestedAnswerDimension{weakFlat, strongChild}},
		{"unanchored stronger row cannot displace typed row", weakChild, unanchored, []RequestedAnswerDimension{weakChild}},
		{"legacy flat optional then required", weakFlat, strongFlat, []RequestedAnswerDimension{weakFlat}},
		{"legacy flat required then optional", strongFlat, weakFlat, []RequestedAnswerDimension{strongFlat}},
		{"untyped other role unchanged", weakOther, strongOther, []RequestedAnswerDimension{weakOther}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, _ := NormalizeRequestedAnswerDimensionProfile(raw, &RequestedAnswerDimensionProfile{IsDimensionedAnswer: true, Confidence: 1, Dimensions: []RequestedAnswerDimension{tc.first, tc.second}})
			if out == nil {
				t.Fatal("lost all dimensions")
			}
			if !reflect.DeepEqual(out.Dimensions, tc.want) {
				t.Fatalf("normalized dimensions = %+v; want %+v", out.Dimensions, tc.want)
			}
		})
	}
}
