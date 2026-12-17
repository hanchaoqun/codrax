package tool

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC394CanonicalDimensionTeaching(t *testing.T) {
	raw := (&EmitInvestigationComplete{}).Parameters()
	for _, field := range []string{"properties", "aggregate_facts", "items", "properties", "dimensions"} {
		var node map[string]json.RawMessage
		if json.Unmarshal(raw, &node) != nil || node[field] == nil {
			t.Fatalf("missing %s", field)
		}
		raw = node[field]
	}
	var dims struct {
		Description string
		MaxItems    *int
	}
	if json.Unmarshal(raw, &dims) != nil || dims.MaxItems != nil || !strings.Contains(dims.Description, fmt.Sprintf("%d distinct nonempty name/value pairs", types.MaxAnswerAggregateDimensions)) {
		t.Fatalf("canonical and raw limits confused: %s", raw)
	}
}
