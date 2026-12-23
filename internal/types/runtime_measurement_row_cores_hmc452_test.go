package types

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestHMC452RowDetailCores(t *testing.T) {
	table := RuntimeMeasurementTable{
		ObservationID: "obs", View: RuntimeMeasurementMembers,
		Columns: []string{"value"}, Rows: [][]string{{"1"}, {"2"}, {"3"}},
	}
	full := []string{"测量 A", "", "last"}
	table.AppendRowDetails("scope: ", full)
	table.RowDetailCoreBytes = []int{len("测量"), 0, 4}
	if !table.IsValid() || table.RowDetailCores() != nil {
		t.Fatal("public offsets must not authorize a compact display")
	}
	table.nativeMeasurementFactsDigest = runtimeSamplingDigest(table)
	want := []string{"测量", "", "last"}
	copy := table.Clone()
	if !slices.Equal(copy.RowDetailCores(), want) || !slices.Equal(copy.RowDetails(), full) {
		t.Fatal("compact view must preserve empty slots and the full producer note")
	}
	copy.RowDetailCoreBytes[0] = len("测")
	if copy.RowDetailCores() != nil || !slices.Equal(table.RowDetailCores(), want) {
		t.Fatal("mutated coordinates retained authority or aliased the source")
	}
	data, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	copy = table.Clone()
	if err := json.Unmarshal(data, &copy); err != nil || !slices.Equal(copy.RowDetailCoreBytes, table.RowDetailCoreBytes) || copy.RowDetailCores() != nil {
		t.Fatalf("wire round trip must retain metadata but revoke authority: %v", err)
	}
	for _, tc := range []struct {
		name  string
		sizes []int
		valid bool
	}{
		{"legacy", nil, true},
		{"no-saving", []int{len(full[0]), 0, 4}, true},
		{"split-utf8", []int{1, 0, 4}, true},
		{"count", []int{3, 0}, false},
		{"negative", []int{-1, 0, 4}, false},
		{"past-end", []int{3, 0, 5}, false},
		{"nonempty-zero", []int{0, 0, 4}, false},
		{"empty-positive", []int{3, 1, 4}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := table.Clone()
			c.RowDetailCoreBytes = tc.sizes
			c.nativeMeasurementFactsDigest = runtimeSamplingDigest(c)
			if c.IsValid() != tc.valid || c.RowDetailCores() != nil {
				t.Fatalf("unexpected compact display for %v", tc.sizes)
			}
		})
	}
	table.Notes = nil
	table.nativeMeasurementFactsDigest = runtimeSamplingDigest(table)
	if table.RowDetailCores() != nil {
		t.Fatal("missing note yielded a core")
	}
	table.RowDetailOffsets, table.RowDetailKey = nil, ""
	if table.validRowDetails() {
		t.Fatal("lengths without offsets were accepted")
	}
}
