package types

import (
	"reflect"
	"testing"
)

func TestOptionalRuntimeMeasurementDisplayChoices(t *testing.T) {
	var absent *RuntimeMeasurementContract
	for _, c := range []*RuntimeMeasurementContract{absent, {}} {
		if c.NativeDisplayDimensionChoices() != nil || c.NativeDisplayDimensionsForSelector("group", RuntimeMeasurementMembers) != nil {
			t.Fatal("absent or empty contract offered a native display dimension")
		}
	}
	c := &RuntimeMeasurementContract{
		displayDimensionIndices: []int{3, 7},
		displayPopulationKeys: map[string][]int{
			"group\x00members": {3}, "other\x00members": {7},
		},
	}
	if got := c.NativeDisplayDimensionChoices(); !reflect.DeepEqual(got, []int{3, 7}) {
		t.Fatalf("lost valid choices: %v", got)
	}
	got := c.NativeDisplayDimensionsForSelector("group", RuntimeMeasurementMembers)
	if !reflect.DeepEqual(got, []int{3}) || c.NativeDisplayDimensionsForSelector("group", RuntimeMeasurementTimeline) != nil {
		t.Fatal("wrong native population offered a display dimension")
	}
	got[0] = 7
	if c.NativeDisplayDimensionsForSelector("group", RuntimeMeasurementMembers)[0] != 3 {
		t.Fatal("caller changed the producer's permitted indices")
	}
}
