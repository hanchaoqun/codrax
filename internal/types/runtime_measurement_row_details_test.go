package types

import (
	"slices"
	"testing"
)

func TestHMC394SharedNoteProjection(t *testing.T) {
	table := RuntimeMeasurementTable{ObservationID: "obs", View: RuntimeMeasurementTimeline, Columns: []string{"value"}, Rows: [][]string{{"a"}, {"b"}, {"c"}}, Notes: []string{"scope"}}
	details := []string{"测量 A", "", "another group"}
	table.AppendRowDetails("common ", details)
	if !table.IsValid() || !slices.Equal(table.RowDetails(), details) {
		t.Fatal("missing row details")
	}
	copy := table.Clone()
	copy.Notes = copy.Notes[1:]
	if !slices.Equal(copy.RowDetails(), details) {
		t.Fatal("optional note deletion shifted group")
	}
	copy.Notes[0] += "x"
	if !copy.IsValid() || copy.RowDetails() != nil {
		t.Fatal("changed note restored from earlier view")
	}
	copy = table.Clone()
	copy.RowDetailOffsets[1] = copy.RowDetailOffsets[0] + 1
	if copy.RowDetails() != nil {
		t.Fatal("split utf8")
	}
	copy.RowDetailOffsets[1] = -1
	if copy.IsValid() || !table.IsValid() || !slices.Equal(table.RowDetails(), details) {
		t.Fatal("bad offsets or clone alias")
	}
}
