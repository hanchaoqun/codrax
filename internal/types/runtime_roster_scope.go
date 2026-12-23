package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
)

// RuntimeRosterRequest names the universe whose members were actually requested.
// The analyzer names dimensions, not observation IDs from a later tool call.
// A child roster is never an inventory of the parent groups that contain it.
type RuntimeRosterRequest struct {
	Level        string            `json:"level"`
	PopulationID string            `json:"population_id,omitempty"`
	ParentGroup  map[string]string `json:"parent_group,omitempty"`
}

const (
	runtimeDimensionPath   = "$.requested_answer_dimensions.dimensions[]."
	RuntimeRosterPath      = runtimeDimensionPath + "runtime_roster"
	RuntimeRosterPlacement = RuntimeRosterPath + " belongs on a role=member_set row"
	RuntimeRosterTeaching  = RuntimeRosterPlacement + ". For an explicitly requested native roster, query_groups names the groups themselves (population_id io_inflight_groups or cpu_state_frequency_groups); group_members names rows inside one parent. For group_members give population_id and parent_group axes: accepted_io_pairs uses layer, endpoint_family, device, operation; known_size_operation_bands uses layer, endpoint_family, phase, device, byte_caliber; accepted_state_intervals and state_concurrency_depths use state. Name only the parent the user requests; otherwise omit runtime_roster and use a supported principal list. A complete group's contents do not list all groups."
)

type groupRosterDefinition struct {
	predicate string
	view      RuntimeMeasurementView
	axes      []string
}

// These axes are the producer's existing native ClaimKey coordinates, not
// inferred from a table's headings, label, observation suffix or prose.
var groupRosterDefinitions = map[string]groupRosterDefinition{
	"accepted_io_pairs":          {"io_inflight", RuntimeMeasurementMembers, []string{"layer", "endpoint_family", "device", "operation"}},
	"known_size_operation_bands": {"io_activity", RuntimeMeasurementDistribution, []string{"layer", "endpoint_family", "phase", "device", "byte_caliber"}},
	"accepted_state_intervals":   {"scheduler_concurrency", RuntimeMeasurementMembers, []string{"state"}},
	"state_concurrency_depths":   {"scheduler_concurrency", RuntimeMeasurementDistribution, []string{"state"}},
}

func (r *RuntimeRosterRequest) Valid() bool {
	if r == nil {
		return false
	}
	switch r.Level {
	case "query_groups":
		_, ok := queryRosterDefinitions[r.PopulationID]
		return ok && len(r.ParentGroup) == 0
	case "group_members":
		d, ok := groupRosterDefinitions[r.PopulationID]
		if !ok || len(d.axes) != len(r.ParentGroup) {
			return false
		}
		for _, k := range d.axes {
			if r.ParentGroup[k] == "" {
				return false
			}
		}
		return true
	}
	return false
}

var queryRosterDefinitions = map[string]groupRosterDefinition{
	RuntimeIOInFlightGroupsPredicate: {RuntimeIOInFlightGroupsPredicate, RuntimeMeasurementMembers, nil},
	"cpu_state_frequency_groups":     {"cpu_state_frequency_observation", RuntimeMeasurementDistribution, nil},
}

func (r *RuntimeRosterRequest) clone() *RuntimeRosterRequest {
	if r == nil {
		return nil
	}
	c := *r
	c.ParentGroup = maps.Clone(r.ParentGroup)
	return &c
}

// JSON gives the typed request an unambiguous key with sorted parent axes.
// The request contains only strings and a string map. No query, label or
// prose is used to reconstruct a population; nil denotes the untyped axis.
func (r *RuntimeRosterRequest) dimensionIdentity() string {
	if r == nil {
		return ""
	}
	b, _ := json.Marshal(r)
	return string(b)
}

func runtimeRequestedRosterDimensions(rm *RequestModel) []RequestedAnswerDimension {
	var out []RequestedAnswerDimension
	if rm != nil && rm.RequestedAnswerDimensions != nil {
		for _, d := range rm.RequestedAnswerDimensions.Dimensions {
			if d.Required && d.Role == RequestedAnswerDimensionMemberSet {
				out = append(out, d)
			}
		}
	}
	return out
}

// admission already checked the actual material, query window, target and
// bound observation/view. Cross-check the parent against the independently
// published native group key; copying a current selector cannot change it.
func (t RuntimeMeasurementTable) matchesRoster(r *RuntimeRosterRequest) bool {
	s, m := t.coverageScope, t.MemberSet
	if s == nil || m == nil {
		return false
	}
	d, group := groupRosterDefinitions[m.PopulationID]
	if !group { // Legacy flat populations retain their existing opt-in path.
		if r == nil {
			if len(m.ParentGroup) > 0 {
				return false
			}
			if s.claimKey != "" {
				for _, def := range groupRosterDefinitions {
					if s.predicate == def.predicate {
						return false
					}
				}
			}
			for id, def := range queryRosterDefinitions {
				if s.predicate == def.predicate {
					return m.PopulationID == id && t.View == def.view
				}
			}
			return true
		}
		whole, ok := queryRosterDefinitions[r.PopulationID]
		return ok && r.Valid() && r.Level == "query_groups" && len(m.ParentGroup) == 0 && m.PopulationID == r.PopulationID && whole.view == t.View && whole.predicate == s.predicate && s.query != ""
	}
	if r == nil || !r.Valid() || r.Level != "group_members" || r.PopulationID != m.PopulationID || s.predicate != d.predicate || t.View != d.view || s.query == "" || (len(m.ParentGroup) > 0 && !maps.Equal(r.ParentGroup, m.ParentGroup)) {
		return false
	}
	coords := []string{s.path}
	for _, k := range d.axes {
		coords = append(coords, r.ParentGroup[k])
	}
	b, _ := json.Marshal(coords)
	digest := sha256.Sum256(b)
	return s.claimKey == d.predicate+":"+hex.EncodeToString(digest[:])
}

// One current population can pay at most one dimension in each window.
// Match on precise scope edges (not labels or selector counts), allowing a
// legacy flat dimension beside a more specific dimension in either order.
func requestedRosterDimensionsCovered(tables []RuntimeMeasurementTable, dims []RequestedAnswerDimension) bool {
	var seats []RuntimeMeasurementTable
	seen := map[[3]string]bool{}
	for _, table := range tables {
		s := table.coverageScope
		key := [3]string{s.path, table.MemberSet.PopulationID, s.claimKey}
		if !seen[key] {
			seen[key] = true
			seats = append(seats, table)
		}
	}
	owners := make([]int, len(seats))
	var assign func(int, []bool) bool
	assign = func(i int, visited []bool) bool {
		for j, s := range seats {
			if visited[j] || !s.matchesRoster(dims[i].RuntimeRoster) {
				continue
			}
			visited[j] = true
			if owners[j] == 0 || assign(owners[j]-1, visited) {
				owners[j] = i + 1
				return true
			}
		}
		return false
	}
	for i := range dims {
		if !assign(i, make([]bool, len(seats))) {
			return false
		}
	}
	return true
}
