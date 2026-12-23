package tool

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

const (
	ioUnionExample = "平均在途数、在途区间并集（非设备忙闲或排队） with the measured group/window."
	oldIOExample   = "平均在途数、忙碌时长 with the measured group/window."
)

func traceQueryDescriptionBeforeResidenceEvolution(t *testing.T, description string) string {
	t.Helper()
	description = traceQueryDescriptionBeforeGroupWindowEvolution(t, description)
	if strings.Count(description, ioUnionExample) != 1 || strings.Contains(description, oldIOExample) {
		t.Fatal("expected only the reviewed in-flight reader example")
	}
	prior := strings.Replace(description, ioUnionExample, oldIOExample, 1)
	if fmt.Sprintf("%x", sha256.Sum256([]byte(prior))) != "5555dd4546b7a301935bd6f0d2664bd7b131c7d71078356046d61c56b28fa26e" {
		t.Fatal("unreviewed change outside the IO example")
	}
	return prior
}

func TestHMC392TraceQueryInFlightExampleOnly(t *testing.T) {
	traceQueryDescriptionBeforeResidenceEvolution(t, (&TraceQuery{}).Description())
}
