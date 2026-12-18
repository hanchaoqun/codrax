package tool

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Keep whole native intervals, prioritizing both retained boundaries before
// interior rows. Coordinates describe a preview, never a replacement population.
func traceQueryCompactTimeline(key, unit string, count, omitted int, interval func(int) (float64, float64, int)) string {
	type segment struct {
		text string
		area float64
	}
	segments := make([]segment, count)
	var interior []int
	for i := range segments {
		start, end, depth := interval(i)
		segments[i] = segment{
			text: fmt.Sprintf("[%s,%s):%d", traceQueryDisplaySeconds(start), traceQueryDisplaySeconds(end), depth),
			area: (end - start) * float64(depth),
		}
		if i > 0 && i < count-1 {
			interior = append(interior, i)
		}
	}
	render := func(indices []int) (string, bool) {
		var parts, rows []string
		for _, index := range indices {
			parts = append(parts, segments[index].text)
			rows = append(rows, strconv.Itoa(index))
		}
		body := strings.Join(parts, ";")
		value := fmt.Sprintf("seconds:%s; omitted=%d; sample_rows0=%s; %s", unit,
			omitted+count-len(indices), strings.Join(rows, ","), body)
		return value, len(body) <= 90 && len(key+"="+value) <= 160
	}
	var indices []int
	if count > 0 {
		indices = []int{0}
		if _, fits := render(indices); !fits {
			indices = nil
		}
	}
	last := count - 1
	if last > 0 && len(indices) > 0 {
		if _, fits := render([]int{0, last}); fits {
			indices = append(indices, last)
		}
	}
	// Spend remaining space on the largest contributions to request/thread
	// time first, not redundant gaps. Rank only for selection, never for
	// rendering or computing totals. A wide timestamp can cost more than
	// a later candidate, so a failed fit doesn't end the search.
	if len(indices) > 0 {
		slices.SortStableFunc(interior, func(i, j int) int {
			return cmp.Compare(segments[j].area, segments[i].area)
		})
		for _, next := range interior {
			at, _ := slices.BinarySearch(indices, next)
			candidate := slices.Insert(slices.Clone(indices), at, next)
			if _, fits := render(candidate); fits {
				indices = candidate
			}
		}
	}
	value, _ := render(indices)
	return value
}
