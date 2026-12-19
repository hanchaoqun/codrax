package render

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC441WorkWindowKeepsDistinctEndpoints(t *testing.T) {
	for _, zh := range []bool{true, false} {
		for _, count := range []int{1, 2} {
			var b strings.Builder
			renderRuntimeSemanticMeasurement(&b, 1, types.RuntimeWorkSemanticMeasurement{QueryStartTs: 1, QueryEndTs: 2.0000001, MemberCount: count}, zh)
			if !strings.Contains(b.String(), "[1.000000, 2.0000001)") {
				t.Fatalf("rounded away query boundary: %s", b.String())
			}
		}
	}
}
