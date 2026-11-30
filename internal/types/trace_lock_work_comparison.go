package types

import (
	"slices"
	"strings"
)

// TraceLockWorkWindow is native evidence from one selected frame and one
// contention marker. Work is restricted to observed waiter-blocked intervals.
type TraceLockWorkWindow struct {
	Source       string                  `json:"source"`
	Observation  string                  `json:"observation_id"`
	Kind         string                  `json:"kind"`
	WaitSite     string                  `json:"wait_site,omitempty"`
	HolderSite   string                  `json:"holder_site,omitempty"`
	WaiterTID    int                     `json:"waiter_tid"`
	HolderTID    int                     `json:"holder_tid"`
	HolderSource string                  `json:"holder_source"`
	Lock         ObservationSpan         `json:"lock_span"`
	WaitMs       float64                 `json:"observed_wait_ms"`
	Work         []TraceLockWorkInstance `json:"-"`
}

type TraceLockWorkInstance struct {
	Name               string          `json:"name"`
	Parents            []string        `json:"parents,omitempty"`
	Span               ObservationSpan `json:"span"`
	ElapsedMs          float64         `json:"elapsed_ms"`
	SchedulerCoveredMs float64         `json:"scheduler_covered_ms"`
	RunningMs          float64         `json:"running_ms"`
	RunnableMs         float64         `json:"runnable_ms"`
	CPUs               []int           `json:"running_cpus,omitempty"`
	FrequencyCoveredMs float64         `json:"frequency_covered_running_ms"`
	WeightedKHz        *float64        `json:"weighted_running_khz,omitempty"`
	FrequencyLines     []int           `json:"frequency_lines,omitempty"`
}

type TraceLockWorkComparison struct {
	Baseline TraceLockWorkWindow  `json:"baseline"`
	Current  TraceLockWorkWindow  `json:"current"`
	Groups   []TraceLockWorkGroup `json:"groups"`
}

type TraceLockWorkGroup struct {
	Name     string                  `json:"name"`
	Parents  []string                `json:"parents,omitempty"`
	Baseline []TraceLockWorkInstance `json:"baseline"`
	Current  []TraceLockWorkInstance `json:"current"`
	Paired   bool                    `json:"paired_by_order"`
}

func compareFrameLockWork(sides [2][]TraceLockWorkWindow) []TraceLockWorkComparison {
	type site struct{ kind, wait, holder string }
	var bySite [2]map[site][]TraceLockWorkWindow
	for i, side := range sides {
		bySite[i] = make(map[site][]TraceLockWorkWindow)
		for _, window := range side {
			key := site{window.Kind, window.WaitSite, window.HolderSite}
			bySite[i][key] = append(bySite[i][key], window)
		}
	}
	type workKey struct{ name, parents string }
	var comparisons []TraceLockWorkComparison
	for _, baseline := range sides[0] {
		key := site{baseline.Kind, baseline.WaitSite, baseline.HolderSite}
		if len(bySite[0][key]) != 1 || len(bySite[1][key]) != 1 {
			continue
		}
		current := bySite[1][key][0]
		comparison := TraceLockWorkComparison{Baseline: baseline, Current: current}
		comparison.Baseline.Work, comparison.Current.Work = nil, nil
		keys := make(map[workKey]int)
		for side, window := range []TraceLockWorkWindow{baseline, current} {
			for _, work := range window.Work {
				key := workKey{work.Name, strings.Join(work.Parents, "\x00")}
				index, exists := keys[key]
				if !exists {
					index = len(comparison.Groups)
					keys[key] = index
					comparison.Groups = append(comparison.Groups, TraceLockWorkGroup{Name: work.Name, Parents: work.Parents})
				}
				group := &comparison.Groups[index]
				if side == 0 {
					group.Baseline = append(group.Baseline, work)
				} else {
					group.Current = append(group.Current, work)
				}
			}
		}
		comparison.Groups = slices.DeleteFunc(comparison.Groups, func(g TraceLockWorkGroup) bool {
			return len(g.Baseline) < 2 && len(g.Current) < 2
		})
		for i := range comparison.Groups {
			group := &comparison.Groups[i]
			group.Paired = len(group.Baseline) == len(group.Current) && disjointLockWork(group.Baseline) && disjointLockWork(group.Current)
		}
		comparisons = append(comparisons, comparison)
	}
	return comparisons
}

func disjointLockWork(work []TraceLockWorkInstance) bool {
	for i := 1; i < len(work); i++ {
		if work[i-1].Span.EndTs > work[i].Span.StartTs {
			return false
		}
	}
	return true
}
