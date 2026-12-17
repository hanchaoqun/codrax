package agent

import "github.com/hanchaoqun/codrax/internal/types"

// FrameGroupAssessment describes the cost of separating a refused first
// draft into one request per connected group and a shared final review.
// Unbound counterevidence and cross-frame comparisons still need review.
type FrameGroupAssessment struct {
	Candidates        int
	Groups            int
	LargestGroup      int
	MissingEvidence   int
	MinimumRequests   int
	RemainingRequests int
	Reason            string
}

func assessFrameGroups(contract *types.TraceFindingContract, paired bool, remaining int) FrameGroupAssessment {
	a := FrameGroupAssessment{RemainingRequests: remaining}
	if contract == nil || len(contract.Candidates) == 0 {
		a.Reason = "no_typed_candidates"
		return a
	}
	// These keys only force co-location. Matching names never qualify a
	// comparison or merge two measurements into a single evidence row.
	type key struct{ kind, artifact, value string }
	owners := map[key]int{}
	edges := make([][]int, len(contract.Candidates))
	a.Candidates = len(edges)
	for i, c := range contract.Candidates {
		d := c.Decision
		bind := func(kind, artifact, value string) {
			if value == "" {
				return
			}
			k := key{kind, artifact, value}
			if j, ok := owners[k]; ok {
				if j != i {
					edges[i] = append(edges[i], j)
					edges[j] = append(edges[j], i)
				}
			} else {
				owners[k] = i
			}
		}
		if len(d.EvidenceRefs) == 0 {
			a.MissingEvidence++
		}
		for _, ref := range d.EvidenceRefs {
			bind("evidence", "", ref)
		}
		bind("event", "", d.NormalizedEventKey)
		bind("stack", "", d.NormalizedStackKey)
		bind("resource", d.ArtifactLabel, d.ResourceName)
		bind("thread", d.ArtifactLabel, d.SubjectName)
		if f := d.EvidenceFacts; f != nil {
			bind("thread", d.ArtifactLabel, f.TargetSubject)
			for _, thread := range f.WakeupPath {
				bind("thread", d.ArtifactLabel, thread)
			}
		}
	}
	visited := make([]bool, len(edges))
	for i := range edges {
		if visited[i] {
			continue
		}
		a.Groups++
		queue := []int{i}
		visited[i] = true
		for pos := 0; pos < len(queue); pos++ {
			for _, j := range edges[queue[pos]] {
				if !visited[j] {
					visited[j] = true
					queue = append(queue, j)
				}
			}
		}
		a.LargestGroup = max(a.LargestGroup, len(queue))
	}
	// The candidate contract does not certify a partition of the ledger or
	// counterevidence. Never dispatch partial groups based on counts alone.
	a.MinimumRequests = a.Groups + 1
	switch {
	case a.MissingEvidence > 0:
		a.Reason = "unbound_evidence"
	case a.Groups == 1:
		a.Reason = "connected_candidates"
	case remaining < a.MinimumRequests:
		a.Reason = "iteration_budget"
	case paired || contract.MultiArtifact():
		a.Reason = "cross_frame_review_required"
	default:
		a.Reason = "ledger_partition_unverified"
	}
	return a
}
